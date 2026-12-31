package router

import "reflect"

// matches reports whether what the router has, got, is what it should have. It
// is reflect.DeepEqual, except that a secret that is hidden matches any other,
// as nothing else can be said about it, and that nil and empty slices match.
func matches(want, got any) bool {
	return matchValues(reflect.ValueOf(want), reflect.ValueOf(got))
}

func matchValues(want, got reflect.Value) bool {
	if want.IsValid() != got.IsValid() {
		return false
	}
	if !want.IsValid() {
		return true
	}
	if want.Type() != got.Type() {
		return false
	}
	if w, ok := want.Interface().(Secret); ok {
		g := got.Interface().(Secret)
		return w.hidden || g.hidden || w == g
	}
	switch want.Kind() {
	case reflect.Slice:
		if want.Len() != got.Len() {
			return false
		}
		for i := range want.Len() {
			if !matchValues(want.Index(i), got.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Pointer:
		if want.IsNil() || got.IsNil() {
			return want.IsNil() == got.IsNil()
		}
		return matchValues(want.Elem(), got.Elem())
	case reflect.Struct:
		if exported(want.Type()) {
			for i := range want.NumField() {
				if !matchValues(want.Field(i), got.Field(i)) {
					return false
				}
			}
			return true
		}
	}
	return reflect.DeepEqual(want.Interface(), got.Interface())
}

// exported reports whether all fields of a struct are, as in data types.
func exported(t reflect.Type) bool {
	for f := range t.Fields() {
		if !f.IsExported() {
			return false
		}
	}
	return true
}

// changedSecrets returns the names of the secrets of a struct that differ
// between two of its values, which would otherwise print the same.
func changedSecrets(before, after any) []string {
	b, a := reflect.ValueOf(before), reflect.ValueOf(after)
	if before == nil || after == nil || b.Kind() != reflect.Struct || a.Type() != b.Type() {
		return nil
	}
	var names []string
	for i := range b.NumField() {
		f := b.Type().Field(i)
		if f.IsExported() && f.Type == reflect.TypeFor[Secret]() && b.Field(i).Interface() != a.Field(i).Interface() {
			names = append(names, fieldName(f))
		}
	}
	return names
}
