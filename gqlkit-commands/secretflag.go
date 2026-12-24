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
	// plain is --<name>, which is refused.
	plain *entry
}

// SecretFlag adds the flag --<name>-stdin for a secret text.
func SecretFlag(cmd *cobra.Command, name, doc string) *SecretInput {
	name, short, _ := strings.Cut(name, ",")
	e := newEntry(cmd, name+"-stdin,"+short, strings.TrimSpace(doc+" (secret: read from stdin)"), "bool").asToggle()
	e.stdin = func(text string) bool { return strings.EqualFold(text, "true") }
	if cmd.Flags().Lookup(name) == nil {
		no := newEntry(cmd, name, "", "string")
		no.refused = "--" + name + " is secret and cannot be given on the command line; use --" + name + "-stdin" + orAsked
		cmd.Flags().Lookup(name).Hidden = true
		return &SecretInput{entry: e, name: name, plain: no}
	}
	return &SecretInput{entry: e, name: name}
}

// orAsked ends the refusal of --<name> where a terminal is asked for the value.
const orAsked = " or run on a terminal to be asked"

// NotAsked says that the secret may be left out: it is read only with its flag,
// and no terminal is asked for it.
func (f *SecretInput) NotAsked() *SecretInput {
	if f.plain != nil {
		f.plain.refused = strings.TrimSuffix(f.plain.refused, orAsked)
	}
	return f
}

// Given is whether the person typed the flag. It does not read it.
func (f *SecretInput) Given() bool { return f.entry.typed && f.entry.stdin(f.entry.texts[0]) }

// Read is the secret from stdin, or typed at a prompt when the flag was not
// given. given is false when there was neither. An optional secret is read only
// when Given.
func (f *SecretInput) Read(c *Ctx) (s Secret, given bool, err error) {
	f.entry.read = true
	if f.entry.typed {
		if _, err := readBool(f.entry.texts[0]); err != nil {
			return s, false, usage("%s takes no value: the secret is read from stdin", f.entry.label())
		}
	}
	switch {
	case f.Given():
		s, err = c.run.stdinSecret(f.entry.label())
	case c.prompts():
		s, err = c.promptSecret(f.name + ":")
	default:
		return s, false, nil
	}
	return s, err == nil, err
}

// Optional is Read for an optional argument: nil unless the flag was typed.
func (f *SecretInput) Optional(c *Ctx) (*Secret, error) {
	f.entry.read = true
	if !f.Given() {
		return nil, nil
	}
	s, _, err := f.Read(c)
	return &s, err
}

// Into reads a required secret and puts it at path of o. Where the JSON gave it
// nobody is asked, and it is exit 2 when the flag was typed too.
func (f *SecretInput) Into(c *Ctx, o *Object, path string) error {
	f.entry.read = true
	if o.Has(path) {
		if f.Given() {
			return usage("%s and %s both give %s.%s; keep one", o.giver(path), f.entry.label(), o.name, path)
		}
		return nil
	}
	s, given, err := f.Read(c)
	switch {
	case err != nil:
		return err
	case !given:
		return f.Missing()
	}
	return o.put(path, s.sent(), f.entry.label())
}

// Missing is the error for a secret nobody gave.
func (f *SecretInput) Missing() error {
	return usage("there is no terminal to ask for %s; pass it with %s", f.name, f.entry.label())
}
