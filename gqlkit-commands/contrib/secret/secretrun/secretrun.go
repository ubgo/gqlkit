// Package secretrun reads and masks the secrets of a command with
// contrib/secret.
package secretrun

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"golang.org/x/term"
)

// Read reads the secret of a flag: hidden from the person's terminal, else
// all of stdin, which needs --<flag>-stdin (given), so that no command waits
// on a pipe nobody meant. One line end at the end is not part of it.
func Read(app *commands.App, flag string, given bool) (string, error) {
	if app.Terminal(app.In()) {
		_, _ = fmt.Fprintf(app.Err(), "%s (hidden): ", flag)
		f, ok := app.In().(*os.File)
		if !ok {
			return "", commands.Usage("no terminal to read --%s-stdin from", flag)
		}
		b, err := term.ReadPassword(int(f.Fd()))
		_, _ = fmt.Fprintln(app.Err())
		return notEmpty(flag, string(b), err)
	}
	if !given {
		return "", commands.Usage("give the %s on stdin with --%s-stdin", flag, flag)
	}
	b, err := app.ReadStdin(flag + "-stdin")
	return notEmpty(flag, strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), err)
}

// notEmpty refuses an empty secret: the program before the pipe failed, and
// nobody means to replace a secret with nothing.
func notEmpty(flag, secret string, err error) (string, error) {
	if err == nil && secret == "" {
		err = commands.Usage("the %s given is empty: nothing was sent", flag)
	}
	return secret, err
}

// Mask replaces the values at the paths of a JSON answer with ****; null
// stays null. The order of the fields becomes alphabetical.
func Mask(data json.RawMessage, paths ...string) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	for _, path := range paths {
		mask(v, strings.Split(path, "."))
	}
	return json.Marshal(v)
}

func mask(v any, path []string) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			mask(e, path)
		}
	case map[string]any:
		if len(path) > 1 {
			mask(v[path[0]], path[1:])
		} else if v[path[0]] != nil {
			v[path[0]] = commands.Mask
		}
	}
}
