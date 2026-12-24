package commands

import (
	"encoding/json"
	"time"

	"github.com/spf13/cobra"
)

// The flags of a command. Each constructor registers one flag on cmd. name may
// carry a short form: "environment,e". With a nil cmd there is no flag: the
// value is given by its word alone and name is that word, "ID".
//
// Only Get, Word, Into and Read read a flag, and they mark it read. Nothing is
// sent while a flag the person typed is unread, so a mistake of the generator
// is a refusal and never a lost value.

// Flag is one flag of a command.
type Flag[T any] struct {
	entry *entry
	read  func(texts []string) (T, error)
}

// entry is what is typed for a flag; its type does not matter to cobra.
type entry struct {
	cmd  *cobra.Command
	name string
}

// Given is whether the person typed the flag. It does not read it.
func (f *Flag[T]) Given() bool { return false }

// Get is the flag's value; given is false when it was not typed.
func (f *Flag[T]) Get() (v T, given bool, err error) { return v, false, errStub }

// Word is the value of a positional argument: the word at place i, or the flag
// in its stead. Both are exit 2. A list takes every word from i on.
func (f *Flag[T]) Word(words []string, i int) (v T, given bool, err error) { return v, false, errStub }

// Into puts the value at path when the flag was typed.
func (f *Flag[T]) Into(to Target, path string) error { return errStub }

// StringFlag is a text, sent as it is.
func StringFlag(cmd *cobra.Command, name, doc string) *Flag[string] { return stubFlag[string]() }

// IDFlag is an ID: a text that is not blank.
func IDFlag(cmd *cobra.Command, name, doc string) *Flag[string] { return stubFlag[string]() }

// IntFlag is a GraphQL Int, a whole number of 32 bits.
func IntFlag(cmd *cobra.Command, name, doc string) *Flag[int] { return stubFlag[int]() }

// WholeFlag is a whole number of any size, for a custom scalar.
func WholeFlag(cmd *cobra.Command, name, doc string) *Flag[json.Number] {
	return stubFlag[json.Number]()
}

// FloatFlag is a number, sent with every digit typed.
func FloatFlag(cmd *cobra.Command, name, doc string) *Flag[json.Number] {
	return stubFlag[json.Number]()
}

// BoolFlag is a switch: --name is true, --name=false is false.
func BoolFlag(cmd *cobra.Command, name, doc string) *Flag[bool] { return stubFlag[bool]() }

// InvertFlag is a switch that sends the opposite.
func InvertFlag(cmd *cobra.Command, name, doc string) *Flag[bool] { return stubFlag[bool]() }

// SwitchFlag is a switch between two words: --name sends on, --name=false off.
func SwitchFlag(cmd *cobra.Command, name, doc, on, off string) *Flag[string] {
	return stubFlag[string]()
}

// EnumFlag takes one of choices, in any case, and sends it as written there.
func EnumFlag(cmd *cobra.Command, name, doc string, choices ...string) *Flag[string] {
	return stubFlag[string]()
}

// TimeFlag is a point in time: RFC 3339, a day, or an age ("7d" is a week ago,
// "+2h" in two hours).
func TimeFlag(cmd *cobra.Command, name, doc string) *Flag[string] { return stubFlag[string]() }

// DateFlag is TimeFlag for a day, sent as YYYY-MM-DD.
func DateFlag(cmd *cobra.Command, name, doc string) *Flag[string] { return stubFlag[string]() }

// FileFlag is the path of a file whose text is sent; "-" is stdin.
func FileFlag(cmd *cobra.Command, name, doc string) *Flag[string] { return stubFlag[string]() }

// DurationFlag is a length of time for a command written in Go: 90m, 7d, 2w.
func DurationFlag(cmd *cobra.Command, name, doc string) *Flag[time.Duration] {
	return stubFlag[time.Duration]()
}

// LimitFlag is the runner's --limit of a paged command.
func LimitFlag(cmd *cobra.Command, app *App, doc string) *Flag[int] { return stubFlag[int]() }

// AllFlag is the runner's --all of a paged command.
func AllFlag(cmd *cobra.Command, app *App) *Flag[bool] { return stubFlag[bool]() }

// Repeat makes a flag a list: it is given once per item, and "[]" alone is the
// empty list.
func Repeat[T any](f *Flag[T]) *Flag[[]T] { return stubFlag[[]T]() }

// RepeatOrCommas is Repeat for a flag that also takes its items in one word,
// split at commas.
func RepeatOrCommas[T any](f *Flag[T]) *Flag[[]T] { return stubFlag[[]T]() }

func stubFlag[T any]() *Flag[T] { return &Flag[T]{entry: &entry{}} }
