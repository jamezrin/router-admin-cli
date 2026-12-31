package router

import (
	"encoding"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Duration is a time.Duration that reads and prints as "10m0s", also in JSON.
type Duration time.Duration

func (d Duration) String() string { return time.Duration(d).String() }

func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	*d = Duration(v)
	return err
}

// Field describes a field of a data type, for code that does not know the type,
// such as that of extensions. It comes from the struct:
//
//	Mode Mode `json:"mode" help:"who may log in" enum:"one,many"`
//
// Supported types are strings, booleans, numbers, Secret, those that read and
// print as text (Duration, netip.Addr, netip.Prefix) and lists of all but
// secrets.
type Field struct {
	Name string `json:"name"`
	// Type is for people, such as "number" or "address list".
	Type string `json:"type"`
	Help string `json:"help,omitempty"`
	// Values are the accepted ones, if they are few.
	Values []string `json:"values,omitempty"`
	Secret bool     `json:"secret,omitempty"`
	// Assigned means that the router chooses the value, as in an "id" field.
	Assigned bool `json:"assigned,omitempty"`

	index int
}

// Fields returns the fields of a struct or a pointer to one.
func Fields(v any) ([]Field, error) {
	t := reflect.TypeOf(v)
	if t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return fieldsOf(t)
}

func fieldsOf(t reflect.Type) ([]Field, error) {
	if t == nil || t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("%v is not a struct", t)
	}
	var out []Field
	for i := range t.NumField() {
		sf := t.Field(i)
		f := Field{Name: fieldName(sf), Type: typeName(sf.Type), Help: sf.Tag.Get("help"), index: i}
		if !sf.IsExported() || f.Type == "" {
			return nil, fmt.Errorf("%v.%s cannot be handled generically", t, sf.Name)
		}
		f.Secret = sf.Type == reflect.TypeFor[Secret]()
		f.Assigned = f.Name == "id"
		if e := sf.Tag.Get("enum"); e != "" {
			f.Values = strings.Split(e, ",")
		}
		out = append(out, f)
	}
	return out, nil
}

func fieldName(f reflect.StructField) string {
	if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" {
		return name
	}
	return strings.ToLower(f.Name)
}

func isText(t reflect.Type) bool {
	return reflect.PointerTo(t).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) &&
		t.Implements(reflect.TypeFor[encoding.TextMarshaler]())
}

func typeName(t reflect.Type) string {
	switch t {
	case reflect.TypeFor[Secret]():
		return "secret"
	case reflect.TypeFor[Duration]():
		return "duration"
	case reflect.TypeFor[netip.Addr]():
		return "address"
	case reflect.TypeFor[netip.Prefix]():
		return "network"
	case reflect.TypeFor[time.Duration](): // JSON would have nanoseconds
		return ""
	}
	switch {
	case isText(t), t.Kind() == reflect.String:
		return "text"
	case t.Kind() == reflect.Bool:
		return "yes or no"
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64:
		return "number"
	case t.Kind() == reflect.Float32, t.Kind() == reflect.Float64:
		return "decimal number"
	case t.Kind() == reflect.Slice:
		if e := typeName(t.Elem()); e != "" && e != "secret" && !strings.HasSuffix(e, " list") {
			return e + " list"
		}
	}
	return ""
}

// Text returns the value of the field in v, a struct or a pointer to one.
func (f Field) Text(v any) string {
	return textOf(reflect.Indirect(reflect.ValueOf(v)).Field(f.index))
}

func textOf(v reflect.Value) string {
	if v.Kind() == reflect.Slice {
		parts := make([]string, v.Len())
		for i := range parts {
			parts[i] = textOf(v.Index(i))
		}
		return strings.Join(parts, ",")
	}
	if m, ok := v.Interface().(encoding.TextMarshaler); ok {
		b, _ := m.MarshalText()
		return string(b)
	}
	if v.Kind() == reflect.Bool {
		if v.Bool() {
			return "yes"
		}
		return "no"
	}
	return fmt.Sprint(v.Interface())
}

// Set parses text into the field of the struct that ptr points to. The items
// of a list are separated by commas.
func (f Field) Set(ptr any, text string) error {
	if f.Assigned {
		return fmt.Errorf("%s: chosen by the router", f.Name)
	}
	v := reflect.ValueOf(ptr).Elem().Field(f.index)
	if f.Secret {
		v.Set(reflect.ValueOf(NewSecret(text)))
		return nil
	}
	if v.Kind() != reflect.Slice {
		parsed := reflect.New(v.Type()).Elem()
		if err := f.parse(parsed, text); err != nil {
			return err
		}
		v.Set(parsed)
		return nil
	}
	list := reflect.Zero(v.Type())
	if text != "" {
		for part := range strings.SplitSeq(text, ",") {
			item := reflect.New(v.Type().Elem()).Elem()
			if err := f.parse(item, strings.TrimSpace(part)); err != nil {
				return err
			}
			list = reflect.Append(list, item)
		}
	}
	v.Set(list)
	return nil
}

func (f Field) parse(v reflect.Value, text string) (err error) {
	if len(f.Values) > 0 && !slices.Contains(f.Values, text) {
		return fmt.Errorf("%s: %q is not one of: %s", f.Name, text, strings.Join(f.Values, ", "))
	}
	if isText(v.Type()) {
		err = v.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(text))
	} else if v.Kind() == reflect.String {
		v.SetString(text)
	} else if v.Kind() == reflect.Bool {
		var on bool
		on, err = parseBool(text)
		v.SetBool(on)
	} else if v.CanInt() {
		var n int64
		n, err = strconv.ParseInt(text, 10, v.Type().Bits())
		v.SetInt(n)
	} else if v.CanUint() {
		var n uint64
		n, err = strconv.ParseUint(text, 10, v.Type().Bits())
		v.SetUint(n)
	} else {
		var n float64
		n, err = strconv.ParseFloat(text, v.Type().Bits())
		v.SetFloat(n)
	}
	if err != nil {
		return fmt.Errorf("%s: %q is not a valid %s", f.Name, text, strings.TrimSuffix(f.Type, " list"))
	}
	return nil
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "yes", "on", "true", "1":
		return true, nil
	case "no", "off", "false", "0":
		return false, nil
	}
	return false, strconv.ErrSyntax
}
