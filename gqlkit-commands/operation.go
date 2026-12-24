package commands

import "encoding/json"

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

// Result is an operation's answer.
type Result struct {
	// Raw is the root field's value as JSON, with real values.
	Raw json.RawMessage
	op  *Operation
	// partial is the error of an answer that came with data and errors.
	partial *Error
}

// Decode reads the answer into out.
func (r *Result) Decode(out any) error { return json.Unmarshal(r.Raw, out) }

// Partial is the exit-11 error of an answer that came with errors, or nil.
// Print returns it once the data is printed.
func (r *Result) Partial() error {
	if r.partial == nil {
		return nil
	}
	return r.partial
}
