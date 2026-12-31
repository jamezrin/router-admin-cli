package router

import (
	"context"
	"errors"
	"fmt"
	"reflect"
)

// Extension is a feature that only some family of routers has. The driver
// writes an ordinary Setting, Editor or Action and wraps it with one of the
// Extend functions, and others can use it without knowing its types: they come
// back as any, and Fields tells what is in them.
type Extension struct {
	// Name is unique within the driver, such as "gpon-password".
	Name    string
	Summary string
	Shape   Shape

	feature any          // what was wrapped
	item    reflect.Type // the setting, list item or action input
	read    func(context.Context) ([]any, error)
	plan    func(context.Context, Edit[any]) (Change, error)
	run     func(context.Context, any, func(any)) (Change, error)
}

// Shape is how an extension is used.
type Shape string

const (
	ShapeSetting Shape = "setting"
	ShapeList    Shape = "list"
	ShapeAction  Shape = "action"
)

// ExtendReader wraps a value that cannot be changed.
func ExtendReader[T any](name, summary string, r Reader[T]) Extension {
	x := extend[T](name, summary, ShapeSetting, r)
	x.read = func(ctx context.Context) ([]any, error) {
		v, err := r.Get(ctx)
		return []any{v}, err
	}
	return x
}

// ExtendLister wraps a list that cannot be changed.
func ExtendLister[T any](name, summary string, l Lister[T]) Extension {
	x := extend[T](name, summary, ShapeList, l)
	x.read = func(ctx context.Context) ([]any, error) {
		items, err := l.List(ctx)
		out := make([]any, len(items))
		for i, v := range items {
			out[i] = v
		}
		return out, err
	}
	return x
}

// ExtendSetting wraps a value that can be changed.
func ExtendSetting[T any](name, summary string, s Setting[T]) Extension {
	x := ExtendReader[T](name, summary, s)
	x.plan = func(ctx context.Context, e Edit[any]) (Change, error) {
		if e.Before == nil || e.After == nil {
			return Change{}, errors.New("a setting can only be replaced")
		}
		return planTyped(e, func(e Edit[T]) (Change, error) { return PlanSetting(ctx, s, e) })
	}
	return x
}

// ExtendEditor wraps a list that can be changed.
func ExtendEditor[T Item[T]](name, summary string, ed Editor[T]) Extension {
	x := ExtendLister[T](name, summary, ed)
	x.plan = func(ctx context.Context, e Edit[any]) (Change, error) {
		return planTyped(e, func(e Edit[T]) (Change, error) { return Plan(ctx, ed, e) })
	}
	return x
}

// ExtendAction wraps an action. Its input must be a struct, such as None.
func ExtendAction[In, Out any](name, summary string, a Action[In, Out]) Extension {
	x := extend[In](name, summary, ShapeAction, a)
	x.run = func(ctx context.Context, in any, emit func(any)) (Change, error) {
		v, err := typed[In](&in)
		if err != nil {
			return Change{}, err
		}
		return PlanRun(ctx, a, *v, func(out Out) { emit(out) })
	}
	return x
}

func extend[T any](name, summary string, shape Shape, feature any) Extension {
	t := reflect.TypeFor[T]()
	if _, err := fieldsOf(t); err != nil {
		panic(fmt.Sprintf("extension %s: %v", name, err)) // any test of the driver finds it
	}
	return Extension{Name: name, Summary: summary, Shape: shape, feature: feature, item: t}
}

// Unwrap returns the Setting, Editor or Action that was wrapped.
func (x Extension) Unwrap() any { return x.feature }

// New returns a pointer to a zero setting, item or action input.
func (x Extension) New() any { return reflect.New(x.item).Interface() }

// Copy returns a pointer to a copy of a setting or item that was read.
func (x Extension) Copy(v any) any {
	p := reflect.New(x.item)
	p.Elem().Set(reflect.ValueOf(v))
	return p.Interface()
}

// Fields describes the setting, item or action input.
func (x Extension) Fields() []Field {
	f, _ := fieldsOf(x.item) // extend checked it
	return f
}

// Read returns the items of a list, or the only value of a setting.
func (x Extension) Read(ctx context.Context) ([]any, error) {
	if x.read == nil {
		return nil, fmt.Errorf("%s is an action: it has nothing to read", x.Name)
	}
	return x.read(ctx)
}

// Changeable returns nil, ErrReadOnly or ErrUntested. With the last one the
// extension still works, for users who accept the risk.
func (x Extension) Changeable() error {
	switch {
	case x.plan == nil && x.run == nil:
		return ErrReadOnly
	case !tested(x.feature):
		return ErrUntested
	}
	return nil
}

// Plan checks an edit, whose values may be of the item type or pointers to it.
func (x Extension) Plan(ctx context.Context, e Edit[any]) (Change, error) {
	if x.plan == nil {
		return Change{}, fmt.Errorf("%s: %w", x.Name, ErrReadOnly)
	}
	return x.plan(ctx, e)
}

// PlanRun checks the input of an action, a value or a pointer to it.
func (x Extension) PlanRun(ctx context.Context, in any, emit func(any)) (Change, error) {
	if x.run == nil {
		return Change{}, fmt.Errorf("%s is not an action", x.Name)
	}
	return x.run(ctx, in, emit)
}

func planTyped[T any](e Edit[any], plan func(Edit[T]) (Change, error)) (Change, error) {
	before, err := typed[T](e.Before)
	if err != nil {
		return Change{}, err
	}
	after, err := typed[T](e.After)
	if err != nil {
		return Change{}, err
	}
	return plan(Edit[T]{Before: before, After: after, At: e.At})
}

// typed returns the T or *T that v points to.
func typed[T any](v *any) (*T, error) {
	if v == nil {
		return nil, nil
	}
	switch x := (*v).(type) {
	case T:
		return &x, nil
	case *T:
		return x, nil
	}
	return nil, fmt.Errorf("got a %T instead of a %v", *v, reflect.TypeFor[T]())
}
