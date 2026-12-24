package commands

import (
	"strings"

	"github.com/spf13/cobra"
)

// SecretInput is a secret argument. Its value never stands in the command
// line: --<name>-stdin reads it from stdin, and a terminal is asked for it
// without showing what is typed. --<name> is refused.
type SecretInput struct {
	entry *entry
	name  string
}

// SecretFlag adds the flag --<name>-stdin for a secret text.
func SecretFlag(cmd *cobra.Command, name, doc string) *SecretInput {
	name, short, _ := strings.Cut(name, ",")
	e := newEntry(cmd, name+"-stdin,"+short, strings.TrimSpace(doc+" (secret: read from stdin)"), "bool").asToggle()
	e.stdin = func(text string) bool { return strings.EqualFold(text, "true") }
	if cmd.Flags().Lookup(name) == nil {
		no := newEntry(cmd, name, "", "string")
		no.refused = "--" + name + " is secret and cannot be given on the command line; use --" + name + "-stdin or run on a terminal to be asked"
		cmd.Flags().Lookup(name).Hidden = true
	}
	return &SecretInput{entry: e, name: name}
}

// Given is whether the person typed the flag. It does not read it.
func (f *SecretInput) Given() bool { return f.entry.typed && f.entry.stdin(f.entry.texts[0]) }

// Read is the secret from stdin, or typed at a prompt when the flag was not
// given. given is false when there was neither. The value is a secret of the
// run from then on. An optional secret is read only when Given.
func (f *SecretInput) Read(c *Ctx) (v string, given bool, err error) {
	f.entry.read = true
	if f.entry.typed {
		if _, err := readBool(f.entry.texts[0]); err != nil {
			return "", false, usage("%s takes no value: the secret is read from stdin", f.entry.label())
		}
	}
	switch {
	case f.Given():
		v, err = c.run.stdinSecret(f.entry.label())
	case c.prompts():
		v, err = c.promptSecret(f.name + ":")
	default:
		return "", false, nil
	}
	return v, err == nil, err
}

// Into reads the secret and puts it at path. Where path has a value already it
// asks for none, and is exit 2 when the flag was typed too.
func (f *SecretInput) Into(c *Ctx, to Target, path string) error {
	f.entry.read = true
	if to.Has(path) {
		if f.Given() {
			return usage("%s and the JSON both give %s; keep one", f.entry.label(), path)
		}
		return nil
	}
	v, given, err := f.Read(c)
	switch {
	case err != nil:
		return err
	case !given:
		return f.Missing()
	}
	return to.put(path, v, f.entry.label())
}

// Missing is the error for a secret nobody gave.
func (f *SecretInput) Missing() error {
	return usage("there is no terminal to ask for %s; pass it with %s", f.name, f.entry.label())
}
