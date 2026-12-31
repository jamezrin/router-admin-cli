package router

import (
	"cmp"
	"context"
	"reflect"
	"slices"
)

// Access is what can be done with a feature.
type Access string

const (
	AccessNone      Access = "none" // the router does not support it
	AccessRead      Access = "read"
	AccessReadWrite Access = "read-write"
	AccessRun       Access = "run"
	AccessDownload  Access = "download"
	AccessUpload    Access = "upload"
)

// Support tells how a router supports a feature.
type Support struct {
	// Name is the tag of the feature in Router, or "extra " and the name of the
	// extension. It is also the command that uses it.
	Name    string `json:"name"`
	Access  Access `json:"access"`
	Summary string `json:"summary,omitempty"` // only for extensions
	// Untested means that changing or running it was never tried on this model
	// and firmware.
	Untested bool `json:"untested,omitempty"`

	feature any
}

// Limits returns what the router accepts, or nil if the feature does not tell.
func (s Support) Limits(ctx context.Context) (any, error) {
	if l, ok := s.feature.(Limiter); ok {
		return l.Limits(ctx)
	}
	return nil, nil
}

// Features returns every feature that a router may have, sorted by name, and
// then the extensions of r. It is derived from the fields of Router.
func Features(r *Router) []Support {
	var out []Support
	for _, area := range reflect.ValueOf(r).Elem().Fields() {
		if area.Kind() != reflect.Struct {
			continue
		}
		for f, v := range area.Fields() {
			if name := f.Tag.Get("feature"); name != "" {
				out = append(out, supportOf(name, accessTo(f.Type, v.Interface()), v.Interface()))
			}
		}
	}
	slices.SortFunc(out, func(a, b Support) int { return cmp.Compare(a.Name, b.Name) })
	for _, x := range r.Extensions {
		access := AccessRead
		if x.run != nil {
			access = AccessRun
		} else if x.plan != nil {
			access = AccessReadWrite
		}
		s := supportOf("extra "+x.Name, access, x.feature)
		s.Summary = x.Summary
		out = append(out, s)
	}
	return out
}

func supportOf(name string, access Access, feature any) Support {
	changes := access == AccessReadWrite || access == AccessRun || access == AccessUpload
	return Support{Name: name, Access: access, Untested: changes && !tested(feature), feature: feature}
}

// accessTo returns the access to a feature in a field of a type.
func accessTo(field reflect.Type, feature any) Access {
	if feature == nil {
		return AccessNone
	}
	for method, access := range map[string]Access{"Run": AccessRun, "Download": AccessDownload, "Upload": AccessUpload} {
		if _, ok := field.MethodByName(method); ok {
			return access
		}
	}
	if _, ok := reflect.TypeOf(feature).MethodByName("Apply"); ok {
		return AccessReadWrite
	}
	return AccessRead
}
