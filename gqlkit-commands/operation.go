package commands

import (
	"bytes"
	"encoding/json"
)

// Operation is the request of one generated command.
type Operation struct {
	// Command is the command's name, "widget get".
	Command string
	// Field is the root field and Kind is KindQuery or KindMutation.
	Field, Kind string
	Document    string
	// Selection is the part of Document --select replaces, without its outer
	// braces; "" for an answer without fields. SelectAt is the path below the
	// root field where it stands: "rows" for a page's items, "" for the root
	// field's own.
	Selection, SelectAt string
	// Nullable says that null means there is no such thing: exit 5.
	Nullable bool
	// SecretVars are the variables, or fields of them, that are secrets:
	// "input.token", through lists.
	SecretVars []string
	// Secrets are the secret fields Document asks for.
	Secrets []SecretField
	// ShowSecrets prints them unmasked (but in a table): the command is made
	// to show them. Options.MaskSecrets still wins.
	ShowSecrets bool
	// Sensitive is given to the Sender as Request.Sensitive.
	Sensitive bool
}

// SecretField is one secret field of an answer.
type SecretField struct {
	// Path leads from the root field's value to the field, through lists,
	// by the names in the answer: "rows.value". "" is the whole answer.
	Path string
	// When is the Boolean field beside it that says whether it is secret; it
	// is one too where that is missing. "" is always.
	When string
}

// Result is an operation's answer: the root field's value.
type Result struct {
	raw json.RawMessage
	op  *Operation
	// secrets are the secret fields of raw: the operation's, or --select's.
	secrets []SecretField
	// shown is raw as the command may show it.
	shown json.RawMessage
}

// Decode reads the answer into out as the command may show it: a secret field
// is the mask unless Print would show it. A number read into an any is a
// json.Number, with every digit.
func (r *Result) Decode(out any) error { return decodeInto(r.shown, out) }

// DecodeSecrets is Decode with the real values, for a command that hands them
// to a program instead of printing them.
func (r *Result) DecodeSecrets(out any) error { return decodeInto(r.raw, out) }

func decodeInto(raw json.RawMessage, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return internal("the answer does not fit the Go value it is read into: %v", err)
	}
	return nil
}
