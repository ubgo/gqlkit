package commands

import "github.com/spf13/cobra"

// SecretInput is a secret argument. Its value never stands in the command
// line: --<name>-stdin reads it from stdin, and a terminal is asked for it
// without showing what is typed. --<name> is refused.
type SecretInput struct{ entry *entry }

// SecretFlag adds the flag --<name>-stdin for a secret text.
func SecretFlag(cmd *cobra.Command, name, doc string) *SecretInput {
	return &SecretInput{entry: &entry{cmd: cmd, name: name}}
}

// Given is whether the person typed the flag. It does not read it.
func (f *SecretInput) Given() bool { return false }

// Read is the secret from stdin, or typed at a prompt when the flag was not
// given. given is false when there was neither. The value is a secret of the
// run from then on. An optional secret is read only when Given.
func (f *SecretInput) Read(c *Ctx) (v string, given bool, err error) { return "", false, errStub }

// Into reads the secret and puts it at path. Where path has a value already it
// asks for none, and is exit 2 when the flag was typed too.
func (f *SecretInput) Into(c *Ctx, to Target, path string) error { return errStub }

// Missing is the error for a secret nobody gave.
func (f *SecretInput) Missing() error { return errStub }
