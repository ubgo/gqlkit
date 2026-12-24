package commands

import "github.com/spf13/cobra"

// JSONInput is a flag that takes JSON: in the command line, from a file
// ("@path") or from stdin ("-"). Numbers keep every digit.
type JSONInput struct {
	entry   *entry
	secrets []string
	notNull bool
}

// JSONFlag is a flag for one JSON value.
func JSONFlag(cmd *cobra.Command, name, doc string) *JSONInput {
	return &JSONInput{entry: &entry{cmd: cmd, name: name}}
}

// JSONListFlag is a flag for a list of JSON values: given once per item, or
// with a JSON list whose items are added.
func JSONListFlag(cmd *cobra.Command, name, doc string) *JSONInput { return JSONFlag(cmd, name, doc) }

// Secrets says which fields of the JSON are secret, by path ("auth.token",
// through lists). The JSON is then taken from a file or stdin only, and their
// values are secrets of the run.
func (f *JSONInput) Secrets(paths ...string) *JSONInput { f.secrets = paths; return f }

// NotNull refuses the JSON null.
func (f *JSONInput) NotNull() *JSONInput { f.notNull = true; return f }

// Given is whether the person typed the flag. It does not read it.
func (f *JSONInput) Given() bool { return false }

// Object reads the flag as a whole input object, empty when it was not typed
// and null when that was given.
// path is the object's in the request.
func (f *JSONInput) Object(path string) (*Object, error) { return NewObject(path), errStub }

// Into puts the JSON at path when the flag was typed.
func (f *JSONInput) Into(to Target, path string) error { return errStub }
