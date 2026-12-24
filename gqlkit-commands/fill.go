package commands

import "errors"

// Target takes the values of a request by path ("input.name" is the field name
// of the variable input): Vars or an Object.
type Target interface {
	put(path string, v any, from string) error
}

// ErrNotSet is what a Code function returns when it has no value. An optional
// argument is then not sent; a required one is exit 2 with the error's text,
// so wrap it: fmt.Errorf("pass --workspace: %w", commands.ErrNotSet). An empty
// text without an error means the same.
var ErrNotSet = errors.New("not set")

// Fill puts the app's value for a required argument at path. On a dry run a
// value that needs a lookup is the text "$lookup:<name>".
func Fill[T any](c *Ctx, to Target, path string, f func(*Ctx) (T, error)) error { return errStub }

// FillOptional is Fill for an argument that may be left out.
func FillOptional[T any](c *Ctx, to Target, path string, f func(*Ctx) (T, error)) error {
	return errStub
}

// Value is what Fill would put, for a word of a question and for a handler.
func Value[T any](c *Ctx, name string, f func(*Ctx) (T, error)) (string, error) {
	return "", errStub
}
