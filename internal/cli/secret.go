package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jamezrin/router-admin-cli/router"
)

// secretFlag lets a command take a secret from a prompt, with --name, or from a
// file, with --name-file. It is never a flag value, as those stay in the shell
// history and the process list.
type secretFlag struct {
	name string
	ask  bool
	file string
}

func (f *secretFlag) register(cmd *cobra.Command, name, usage string) {
	f.name = name
	cmd.Flags().BoolVar(&f.ask, name, false, "ask for "+usage)
	cmd.Flags().StringVar(&f.file, name+"-file", "", "read "+usage+" from this file")
	cmd.MarkFlagsMutuallyExclusive(name, name+"-file")
}

// read returns the secret, or false if its flags were not given. Call it before
// the session, so that typing does not keep one open.
func (f *secretFlag) read(cmd *cobra.Command) (s router.Secret, given bool, err error) {
	switch {
	case f.ask:
		s, err = askSecret(cmd.Context(), cmd.ErrOrStderr(), f.name)
		return s, true, err
	case f.file != "":
		text, err := readSecretFile(f.file)
		return router.NewSecret(text), true, err
	}
	return s, false, nil
}

// askSecret asks twice, as a typo could lock the user out.
func askSecret(ctx context.Context, w io.Writer, name string) (router.Secret, error) {
	if !interactive() {
		return router.Secret{}, fmt.Errorf("%s: there is no terminal to ask for it; read it from a file", name)
	}
	first, err := readHidden(ctx, w, "New "+name+": ")
	if err != nil {
		return router.Secret{}, err
	}
	second, err := readHidden(ctx, w, "Repeat it: ")
	if err != nil {
		return router.Secret{}, err
	}
	if first != second {
		return router.Secret{}, errors.New("they are not the same")
	}
	return router.NewSecret(first), nil
}

func readSecretFile(name string) (string, error) {
	b, err := os.ReadFile(name)
	return strings.TrimRight(string(b), "\r\n"), err
}

// reveal returns a copy of v whose secrets print their text, if the user asked
// for it. Only for output.
func reveal[T any](a *app, v T) T {
	if !a.showSecrets {
		return v
	}
	out := reflect.ValueOf(&v).Elem()
	out.Set(revealed(out))
	return v
}

func revealed(v reflect.Value) reflect.Value {
	if s, ok := v.Interface().(router.Secret); ok {
		return reflect.ValueOf(s.Shown())
	}
	out := reflect.New(v.Type()).Elem()
	out.Set(v)
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			break
		}
		if v.Kind() == reflect.Interface {
			out.Set(revealed(v.Elem()))
			break
		}
		p := reflect.New(v.Type().Elem())
		p.Elem().Set(revealed(v.Elem()))
		out.Set(p)
	case reflect.Slice:
		if v.IsNil() {
			break
		}
		out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
		for i := range v.Len() {
			out.Index(i).Set(revealed(v.Index(i)))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				out.Field(i).Set(revealed(v.Field(i)))
			}
		}
	}
	return out
}
