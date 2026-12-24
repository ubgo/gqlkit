package commands

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/spf13/cobra"
)

// Options is what the app gives the generated Mount.
type Options struct {
	// Send sends every request (required). HTTPSender is a small default.
	Send Sender
	// MaskSecrets, while it returns true, masks every secret answer field in
	// every format, over --show-secrets and over commands that print secrets
	// on purpose: an agent's mode. Nil is off.
	MaskSecrets func() bool
	// Version is shown by describe.
	Version string
	// Stdin, Stdout and Stderr default to the process's.
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// Terminal overrides terminal detection, for tests.
	Terminal *Terminal
	// Now is the clock, for tests.
	Now func() time.Time
}

// Terminal says which streams are terminals.
type Terminal struct{ In, Out, Err bool }

// Sender sends one GraphQL request and returns the answer. It is the app's:
// the address, the token, headers, retries and timeouts are its business. cmd
// is the running command, so it can read the app's own flags. A returned
// *Error keeps its exit code; any other error is exit 8 (unavailable). A
// GraphQL error belongs in Response.Errors. A sender that does not use
// HTTPSender gives its token to MarkSecret, so no error shows it.
type Sender func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error)

// Request is one GraphQL request.
type Request struct {
	// Command is the command's name: "widget get", "lookup" for Ctx.Lookup,
	// "api graphql" for a raw document.
	Command string
	// Operation is the root field, "" for a document of the app's own.
	Operation string
	// Kind is KindQuery or KindMutation. Never repeat a mutation.
	Kind     string
	Document string
	// Variables is a JSON object with real values, secrets too.
	Variables json.RawMessage
	// Sensitive says that the answer may hold a secret, whether the command
	// prints it, masks it or cuts it away with --jq: never log it.
	Sensitive bool
}

// Response is the answer to one Request.
type Response struct {
	// Data is the answer's "data", as the server sent it.
	Data       json.RawMessage
	Errors     []GraphQLError
	Extensions json.RawMessage
	// Status is the HTTP status, 0 when there is none.
	Status int
	// RequestID is shown in error lines.
	RequestID string
}

// FlagName renames, shortens or turns off one of the runner's flags.
type FlagName struct {
	Name, Short string
	Off         bool
	// Everywhere (FlagYes only) puts the flag on every command, the app's own
	// too, so a script can always pass it.
	Everywhere bool
}

// FlagNames are the runner's flags as the app named them, by their default
// names (FlagOutput, ...). One left out keeps its default.
type FlagNames map[string]FlagName

// Settings are the constants of one generated list.
type Settings struct {
	// Name is the program's name.
	Name string
	// ExitFor maps an error's code ("" when the server gave none) and HTTP
	// status (0 when there is none) to an exit code. It is asked first; where
	// it answers 0 the rules every app shares decide.
	ExitFor func(code string, status int) int
	// ExitNames name the app's own exit codes.
	ExitNames map[int]string
	// Mask is the text a masked value prints as.
	Mask  string
	Flags FlagNames
	// Secrets are the secret answer fields by their name in the schema, for
	// --select and api graphql. The value is the Boolean field beside it that
	// says whether it is secret, "" when it always is. A type whose field goes by
	// another condition than the name's has its own: "Var.value".
	Secrets map[string]string
	// Public are the fields that are named as a secret one and are none,
	// "Badge.token". Leads says which type a field gives, for the types on the
	// way to those and to a type with its own condition: {"query": {"badges": "Badge"}}. A field of a type they do
	// not know is masked by its name.
	Public []string
	Leads  map[string]map[string]string
	// SecretInputs are the names of the secret arguments and input fields,
	// which api graphql takes from stdin or a file only.
	SecretInputs []string
	// Enums are the values of the schema's enums, for the variables of api
	// graphql.
	Enums map[string][]string
	// Inputs are the schema's input objects: a variable of one is JSON.
	Inputs []string
	// RootFlags are the flags of the app's root that its Go reads with
	// Ctx.RootFlag. One typed for a command that does not read it is exit 2.
	RootFlags []string
	// RawAPI adds the command `api graphql`.
	RawAPI bool
	// Describe is what `describe` prints and Llms what `describe --llms`
	// prints. Without them there is no such command.
	Describe, Llms []byte
}
