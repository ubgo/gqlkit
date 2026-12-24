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

// ErrDryRun is what Ctx.Lookup returns on a dry run. Return it as it is: the
// request printed then says that the value is looked up.
var ErrDryRun = errors.New("a dry run looks nothing up")

// Fill puts the app's value for a required argument at path.
func Fill[T any](c *Ctx, to Target, path string, f func(*Ctx) (T, error)) error { return errStub }

// FillOptional is Fill for an argument that may be left out.
func FillOptional[T any](c *Ctx, to Target, path string, f func(*Ctx) (T, error)) error {
	return errStub
}

// Value is the app's value for a word of a question.
func Value[T any](c *Ctx, name string, f func(*Ctx) (T, error)) (any, error) { return nil, errStub }
