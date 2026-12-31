package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// extraCmd uses the extensions of a driver, knowing only their fields.
func (a *app) extraCmd() *cobra.Command {
	cmd := a.featureCmd("extra", "Use the features that only some routers have", func(_ context.Context, r *router.Router, _ io.Writer) (any, [][]string, error) {
		type extension struct {
			Name    string         `json:"name"`
			Summary string         `json:"summary"`
			Shape   router.Shape   `json:"shape"`
			Fields  []router.Field `json:"fields"`
		}
		out, rows := []extension{}, [][]string{{"NAME", "TYPE", "SUMMARY"}}
		for _, x := range r.Extensions {
			out = append(out, extension{x.Name, x.Summary, x.Shape, x.Fields()})
			rows = append(rows, []string{x.Name, string(x.Shape), x.Summary})
		}
		return out, rows, nil
	})
	cmd.Long = `Use the features that only some routers have.

Without a subcommand, it lists them. Fields are given as name=value, and the
items of a list value are separated by commas. A secret is never a value: write
only its name to be asked for it, or name=@file to read it from a file.`
	cmd.Example = `  router-admin extra fields pools
  router-admin extra add pools start=192.168.1.200 count=10
  router-admin extra set login user=me password`
	cmd.AddCommand(a.extraFieldsCmd(), a.extraShowCmd(), a.extraSetCmd(), a.extraAddCmd(), a.extraEditCmd(), a.extraRemoveCmd(), a.extraRunCmd())
	return cmd
}

func findExtension(r *router.Router, name string, shapes ...router.Shape) (router.Extension, error) {
	i := slices.IndexFunc(r.Extensions, func(x router.Extension) bool { return x.Name == name })
	if i < 0 {
		return router.Extension{}, fmt.Errorf("this router has no extension %q; see router-admin extra", name)
	}
	x := r.Extensions[i]
	if !slices.Contains(shapes, x.Shape) {
		return x, fmt.Errorf("%s is a different type of extension: %s", name, x.Shape)
	}
	return x, nil
}

func (a *app) extraFieldsCmd() *cobra.Command {
	return &cobra.Command{
		Use: "fields <name>", Short: "Describe the fields of an extension", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.session(cmd, func(_ context.Context, r *router.Router) error {
				x, err := findExtension(r, args[0], router.ShapeSetting, router.ShapeList, router.ShapeAction)
				if err != nil {
					return err
				}
				rows := [][]string{{"FIELD", "TYPE", "DESCRIPTION"}}
				for _, f := range x.Fields() {
					kind := f.Type
					if len(f.Values) > 0 {
						kind += ": " + strings.Join(f.Values, ", ")
					}
					rows = append(rows, []string{f.Name, kind, f.Help})
				}
				return a.print(cmd.OutOrStdout(), x.Fields(), rows)
			})
		},
	}
}

func (a *app) extraShowCmd() *cobra.Command {
	return &cobra.Command{
		Use: "show <name>", Short: "Show a setting or list", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.session(cmd, func(ctx context.Context, r *router.Router) error {
				x, err := findExtension(r, args[0], router.ShapeSetting, router.ShapeList)
				if err != nil {
					return err
				}
				values, err := x.Read(ctx)
				if err != nil {
					return err
				}
				values = reveal(a, values)
				fields := x.Fields()
				var rows [][]string
				if x.Shape == router.ShapeSetting {
					for _, f := range fields {
						rows = append(rows, []string{f.Name, dash(f.Text(values[0]))})
					}
					return a.print(cmd.OutOrStdout(), values[0], rows)
				}
				header := []string{}
				for _, f := range fields {
					header = append(header, strings.ToUpper(f.Name))
				}
				rows = append(rows, header)
				for _, v := range values {
					row := []string{}
					for _, f := range fields {
						row = append(row, dash(f.Text(v)))
					}
					rows = append(rows, row)
				}
				return a.print(cmd.OutOrStdout(), values, rows)
			})
		},
	}
}

func (a *app) extraSetCmd() *cobra.Command {
	return a.extraEdit("set <name> <field=value>...", "Change the given fields of a setting", 1, router.ShapeSetting,
		func(x router.Extension, now []any, _ []string, set func(any) error) (e router.Edit[any], err error) {
			return replace(x, now[0], set)
		})
}

func (a *app) extraAddCmd() *cobra.Command {
	return a.extraEdit("add <name> <field=value>...", "Add an item to a list", 1, router.ShapeList,
		func(x router.Extension, _ []any, _ []string, set func(any) error) (e router.Edit[any], err error) {
			after := x.New()
			return router.Edit[any]{After: &after}, set(after)
		})
}

func (a *app) extraEditCmd() *cobra.Command {
	return a.extraEdit("edit <name> <item> <field=value>...", "Change the given fields of an item, found by its id or any other field", 2, router.ShapeList,
		func(x router.Extension, now []any, args []string, set func(any) error) (e router.Edit[any], err error) {
			before, err := findItem(x, now, args[1])
			if err != nil {
				return e, err
			}
			return replace(x, before, set)
		})
}

func (a *app) extraRemoveCmd() *cobra.Command {
	cmd := a.extraEdit("rm <name> <item>", "Remove an item, found by its id or any other field", 2, router.ShapeList,
		func(x router.Extension, now []any, args []string, _ func(any) error) (e router.Edit[any], err error) {
			before, err := findItem(x, now, args[1])
			return router.Edit[any]{Before: &before}, err
		})
	cmd.Args = cobra.ExactArgs(2)
	return cmd
}

// replace edits a copy of before.
func replace(x router.Extension, before any, set func(any) error) (router.Edit[any], error) {
	after := x.Copy(before)
	return router.Edit[any]{Before: &before, After: &after}, set(after)
}

// extraEdit builds a command whose first n arguments are followed by fields.
func (a *app) extraEdit(use, short string, n int, shape router.Shape, plan func(x router.Extension, now []any, args []string, set func(any) error) (router.Edit[any], error)) *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: use, Short: short, Args: cobra.MinimumNArgs(n + 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			values, err := parseAssignments(cmd, args[n:])
			if err != nil {
				return err
			}
			return a.writeSession(cmd, w, func(ctx context.Context, r *router.Router) error {
				x, err := findExtension(r, args[0], shape)
				if err != nil {
					return err
				}
				if err := w.accept(cmd, x.Changeable()); err != nil {
					return err
				}
				now, err := x.Read(ctx)
				if err != nil {
					return err
				}
				e, err := plan(x, now, args, func(v any) error { return values.set(x.Fields(), v) })
				if err != nil {
					return err
				}
				c, err := x.Plan(ctx, e)
				if err != nil {
					return err
				}
				return a.make(ctx, cmd, w, c, describeFields)
			})
		},
	})
}

func (a *app) extraRunCmd() *cobra.Command {
	var w writeFlags
	return w.register(&cobra.Command{
		Use: "run <name> [field=value]...", Short: "Run an action", Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			values, err := parseAssignments(cmd, args[1:])
			if err != nil {
				return err
			}
			return a.session(cmd, func(ctx context.Context, r *router.Router) error {
				x, err := findExtension(r, args[0], router.ShapeAction)
				if err != nil {
					return err
				}
				if err := w.accept(cmd, x.Changeable()); err != nil {
					return err
				}
				in := x.New()
				if err := values.set(x.Fields(), in); err != nil {
					return err
				}
				emit, printErr := emitter(a, cmd, describeFields)
				c, err := x.PlanRun(ctx, in, emit)
				if err != nil {
					return err
				}
				if err := a.do(ctx, cmd, w, c, func(v any) string { return strings.TrimSpace(x.Name + " " + describeFields(v)) }); err != nil {
					return err
				}
				return *printErr
			})
		},
	})
}

// assignment is a field given on the command line, as name=value or, for a
// secret, only its name.
type assignment struct {
	name, value string
	asked       bool
}

type assignments []assignment

// parseAssignments also asks for the secrets, so that no session is open while
// the user types.
func parseAssignments(cmd *cobra.Command, args []string) (assignments, error) {
	var out assignments
	for _, arg := range args {
		name, value, ok := strings.Cut(arg, "=")
		if slices.ContainsFunc(out, func(x assignment) bool { return x.name == name }) {
			return nil, fmt.Errorf("%s is given twice", name)
		}
		if !ok {
			s, err := askSecret(cmd.Context(), cmd.ErrOrStderr(), name)
			if err != nil {
				return nil, err
			}
			value, _ = s.Reveal()
		}
		out = append(out, assignment{name, value, !ok})
	}
	return out, nil
}

func (as assignments) set(fields []router.Field, v any) error {
	for _, x := range as {
		i := slices.IndexFunc(fields, func(f router.Field) bool { return f.Name == x.name })
		if i < 0 {
			return fmt.Errorf("there is no field %q", x.name)
		}
		f, value := fields[i], x.value
		switch file, isFile := strings.CutPrefix(value, "@"); {
		case x.asked && !f.Secret:
			return fmt.Errorf("%s needs a value: %s=...", x.name, x.name)
		case f.Secret && !x.asked && !isFile:
			return fmt.Errorf("%s is a secret: write only %s to be asked for it, or %s=@file", x.name, x.name, x.name)
		case f.Secret && !x.asked:
			var err error
			if value, err = readSecretFile(file); err != nil {
				return err
			}
		}
		if err := f.Set(v, value); err != nil {
			return err
		}
	}
	return nil
}

// findItem returns the item whose id is key or, if there is none, the only one
// with key in some field.
func findItem(x router.Extension, items []any, key string) (any, error) {
	for _, byID := range []bool{true, false} {
		var found []any
		for _, v := range items {
			if slices.ContainsFunc(x.Fields(), func(f router.Field) bool {
				return f.Assigned == byID && !f.Secret && strings.EqualFold(f.Text(v), key)
			}) {
				found = append(found, v)
			}
		}
		if len(found) == 1 {
			return found[0], nil
		}
		if len(found) > 1 {
			return nil, fmt.Errorf("%q matches several items", key)
		}
	}
	return nil, fmt.Errorf("no item matches %q", key)
}

// describeFields shows any value on one line.
func describeFields(v any) string {
	fields, err := router.Fields(v)
	if err == nil {
		parts := make([]string, len(fields))
		for i, f := range fields {
			parts[i] = f.Name + "=" + f.Text(v)
		}
		return strings.Join(parts, " ")
	}
	return fmt.Sprint(v)
}
