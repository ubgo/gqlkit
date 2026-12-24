package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The flags of a command. Each constructor registers one flag on cmd. name may
// carry a short form: "environment,e". With a nil cmd there is no flag: the
// value is given by its word alone and name is that word, "ID".
//
// Only Get, Word, Into and Read read a flag, and they mark it read. Nothing is
// sent while a flag the person typed is unread, so a mistake of the generator
// is a refusal and never a lost value.

// entry is what is typed for a flag of a command. It takes any text: a value is
// judged when it is read, by an error that never repeats a secret.
type entry struct {
	cmd *cobra.Command
	// name is the flag's name, or the word where there is no flag.
	name, kind string
	texts      []string
	typed      bool
	// word says that there is no flag, though cmd is known.
	word bool
	read bool
	// list may be given more than once; plain takes any text as an item, "[]"
	// and "" too.
	list, plain bool
	// toggle needs no value; words are what it sends for true and false.
	toggle bool
	words  []string
	// stdin says that the flag, with the text it was given, reads stdin.
	stdin func(text string) bool
	// early judges the value before the command starts, for a flag that is
	// read only when it sends.
	early func() error
	// choices are the values the shell offers.
	choices []string
	// refused is why the flag may not be typed at all.
	refused string
}

func newEntry(cmd *cobra.Command, name, doc, kind string) *entry {
	name, short, _ := strings.Cut(name, ",")
	e := &entry{cmd: cmd, name: name, kind: kind}
	if cmd != nil {
		// pflag would take a text in backquotes for the name of the value.
		cmd.Flags().VarP(e, name, short, strings.ReplaceAll(doc, "`", "'"))
	}
	return e
}

func (e *entry) String() string { return "" }
func (e *entry) Type() string   { return e.kind }

func (e *entry) Set(text string) error {
	e.texts, e.typed = append(e.texts, text), true
	return nil
}

// label is how a message names the flag.
func (e *entry) label() string {
	if e.cmd == nil || e.word {
		return e.name
	}
	return "--" + e.name
}

// asToggle makes the flag a switch.
func (e *entry) asToggle(words ...string) *entry {
	e.toggle, e.words = true, words
	e.cmd.Flags().Lookup(e.name).NoOptDefVal = "true"
	return e
}

// fault is what is wrong with how often, or that, the flag was typed.
func (e *entry) fault() error {
	if e.refused != "" {
		return usage("%s", e.refused)
	}
	if e.list {
		return nil
	}
	for _, text := range e.texts[1:] {
		if !e.toggle || !strings.EqualFold(text, e.texts[0]) {
			return usage("%s is given twice", e.label())
		}
	}
	return nil
}

// run is the run the flag was typed in.
func (e *entry) run() *run {
	if e.cmd == nil || e.cmd.Context() == nil {
		return nil
	}
	r, _ := e.cmd.Context().Value(runKey{}).(*run)
	return r
}

// eachEntry calls do for every flag typed for cmd that is one of its own.
func eachEntry(cmd *cobra.Command, do func(e *entry)) {
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if e, ok := f.Value.(*entry); ok {
			do(e)
		}
	})
}

// Flag is one flag of a command.
type Flag[T any] struct {
	entry *entry
	// one reads one text, all what was typed for the flag.
	one func(text string) (T, error)
	all func(texts []string) (T, error)
}

func newFlag[T any](e *entry, one func(text string) (T, error)) *Flag[T] {
	return &Flag[T]{
		entry: e, one: one,
		all: func(texts []string) (T, error) { return one(texts[0]) },
	}
}

func (f *Flag[T]) word() *entry { return f.entry }

// Given is whether the person typed the flag. It does not read it.
func (f *Flag[T]) Given() bool { return f.entry.typed }

// Get is the flag's value; given is false when it was not typed.
func (f *Flag[T]) Get() (v T, given bool, err error) {
	f.entry.read = true
	if !f.entry.typed {
		return v, false, nil
	}
	v, err = f.value(f.entry.texts, f.entry.label())
	return v, true, err
}

// Word is the value of a positional argument: the word at place i, or the flag
// in its stead. Both are exit 2. A list takes every word from i on.
func (f *Flag[T]) Word(words []string, i int) (v T, given bool, err error) {
	if i >= len(words) {
		return f.Get()
	}
	f.entry.read = true
	place := strings.ToUpper(strings.ReplaceAll(f.entry.name, "-", "_"))
	if f.entry.typed {
		return v, false, usage("%s and the word %s both give one value; keep one", f.entry.label(), place)
	}
	words = words[i:]
	if !f.entry.list {
		words = words[:1]
	}
	v, err = f.value(words, place)
	return v, true, err
}

// WordInto puts the value of a positional argument at path of o, when the
// person gave it.
func (f *Flag[T]) WordInto(words []string, i int, o *Object, path string) error {
	v, given, err := f.Word(words, i)
	if err != nil || !given {
		return err
	}
	from := f.entry.label()
	if i < len(words) {
		from = "the word " + strings.ToUpper(strings.ReplaceAll(f.entry.name, "-", "_"))
	}
	return o.put(path, v, from)
}

func (f *Flag[T]) value(texts []string, label string) (v T, err error) {
	for _, text := range texts {
		if !utf8.ValidString(text) {
			return v, usage("%s is not UTF-8 text; convert it first", label)
		}
	}
	if v, err = f.all(texts); err == nil {
		return v, nil
	}
	if r := f.entry.run(); r != nil {
		return v, r.inputError(label, err)
	}
	return v, usage("%s %v", label, err)
}

// Optional is the flag's value for an optional argument: nil when it was not
// typed.
func (f *Flag[T]) Optional() (*T, error) {
	v, given, err := f.Get()
	if err != nil || !given {
		return nil, err
	}
	return &v, nil
}

// Into puts the value at path of o when the flag was typed.
func (f *Flag[T]) Into(o *Object, path string) error {
	v, given, err := f.Get()
	if err != nil || !given {
		return err
	}
	return o.put(path, v, f.entry.label())
}

// StringFlag is a text, sent as it is.
func StringFlag(cmd *cobra.Command, name, doc string) *Flag[string] {
	e := newEntry(cmd, name, doc, "string")
	e.plain = true
	return newFlag(e, func(text string) (string, error) { return text, nil })
}

// As is a flag of a text as a Go type of its own, a custom scalar's.
func As[T ~string](f *Flag[string]) *Flag[T] {
	return &Flag[T]{
		entry: f.entry,
		one:   func(text string) (T, error) { return T(text), nil },
		all: func(texts []string) (T, error) {
			v, err := f.all(texts)
			return T(v), err
		},
	}
}

// IDFlag is an ID: a text that is not blank.
func IDFlag(cmd *cobra.Command, name, doc string) *Flag[ID] {
	return newFlag(newEntry(cmd, name, doc, "string"), readID)
}

// IntFlag is a GraphQL Int, a whole number of 32 bits.
func IntFlag(cmd *cobra.Command, name, doc string) *Flag[int] {
	return newFlag(newEntry(cmd, name, doc, "int"), readInt)
}

// WholeFlag is a whole number of any size, for a custom scalar.
func WholeFlag(cmd *cobra.Command, name, doc string) *Flag[json.Number] {
	return newFlag(newEntry(cmd, name, doc, "int"), readWhole)
}

// FloatFlag is a number, sent with every digit typed.
func FloatFlag(cmd *cobra.Command, name, doc string) *Flag[json.Number] {
	return newFlag(newEntry(cmd, name, doc, "number"), readFloat)
}

// BoolFlag is a switch: --name is true, --name=false is false.
func BoolFlag(cmd *cobra.Command, name, doc string) *Flag[bool] {
	return newFlag(newEntry(cmd, name, doc, "bool").asToggle(), readBool)
}

// InvertFlag is a switch that sends the opposite.
func InvertFlag(cmd *cobra.Command, name, doc string) *Flag[bool] {
	return newFlag(newEntry(cmd, name, doc, "bool").asToggle(), func(text string) (bool, error) {
		on, err := readBool(text)
		return !on, err
	})
}

// SwitchFlag is a switch between two values: --name sends on, --name=false off.
func SwitchFlag[E ~string](cmd *cobra.Command, name, doc string, on, off E) *Flag[E] {
	return newFlag(newEntry(cmd, name, doc, "bool").asToggle(string(on), string(off)), func(text string) (E, error) {
		is, err := readBool(text)
		switch {
		case err != nil:
			return readEnum(text, []E{on, off})
		case is:
			return on, nil
		}
		return off, nil
	})
}

// EnumFlag takes one of choices, in any case, and sends it as written there.
func EnumFlag[E ~string](cmd *cobra.Command, name, doc string, choices ...E) *Flag[E] {
	e := newEntry(cmd, name, doc, "string")
	for _, c := range choices {
		e.choices = append(e.choices, string(c))
	}
	return newFlag(e, func(text string) (E, error) { return readEnum(text, choices) })
}

// Without refuses values of the enum that are no choice but differ from one in
// case alone: written so, one of them is not a misspelt choice.
func (f *Flag[T]) Without(values ...T) *Flag[T] {
	read := f.one
	f.one = func(text string) (v T, err error) {
		for _, out := range values {
			if fmt.Sprint(out) == text {
				return v, errors.New("is a value this command does not take")
			}
		}
		return read(text)
	}
	f.all = func(texts []string) (T, error) { return f.one(texts[0]) }
	return f
}

// TimeFlag is a point in time: RFC 3339, a day, or an age ("7d" is a week ago,
// "+2h" in two hours).
func TimeFlag(cmd *cobra.Command, name, doc string) *Flag[Time] {
	return timeFlag[Time](cmd, name, doc, time.RFC3339)
}

// DateFlag is TimeFlag for a day.
func DateFlag(cmd *cobra.Command, name, doc string) *Flag[Date] {
	return timeFlag[Date](cmd, name, doc, time.DateOnly)
}

func timeFlag[T ~string](cmd *cobra.Command, name, doc, layout string) *Flag[T] {
	e := newEntry(cmd, name, doc, "time")
	return newFlag(e, func(text string) (T, error) {
		now := time.Now
		if r := e.run(); r != nil {
			now = r.app.opts.Now
		}
		out, err := readTime(text, layout, now())
		return T(out), err
	})
}

// FileFlag is the path of a file whose text is sent; "-" is stdin. "@path" is
// the path too, as for a flag that takes JSON; a file whose name starts with @
// is "./@name".
func FileFlag(cmd *cobra.Command, name, doc string) *Flag[string] {
	return fileFlag(newEntry(cmd, name, doc, "file"))
}

// FileWord is FileFlag for a value given by its word alone.
func FileWord(cmd *cobra.Command, name string) *Flag[string] {
	return fileFlag(&entry{cmd: cmd, name: name, kind: "file", word: true})
}

func fileFlag(e *entry) *Flag[string] {
	e.stdin = func(text string) bool { return text == "-" }
	f := newFlag[string](e, nil)
	f.all = func(texts []string) (string, error) { return e.run().readFile(strings.TrimPrefix(texts[0], "@")) }
	return f
}

// DurationFlag is a length of time for a command written in Go: 90m, 7d, 2w.
func DurationFlag(cmd *cobra.Command, name, doc string) *Flag[time.Duration] {
	return newFlag(newEntry(cmd, name, doc, "duration"), readDuration)
}

// LimitFlag is the runner's --limit of a paged command.
func LimitFlag(cmd *cobra.Command, app *App, doc string) *Flag[int] {
	e := pagingEntry(cmd, app, FlagLimit, doc, "int")
	f := newFlag(e, func(text string) (int, error) {
		n, err := readInt(text)
		if err == nil && n < 1 {
			err = errBelowOne
		}
		return n, err
	})
	e.early = func() error { _, err := f.value(e.texts, e.label()); return err }
	return f
}

// AllFlag is the runner's --all of a paged command.
func AllFlag(cmd *cobra.Command, app *App) *Flag[bool] {
	e := pagingEntry(cmd, app, FlagAll, "follow every page", "bool")
	if e.cmd != nil {
		e.asToggle()
	}
	f := newFlag(e, readBool)
	e.early = func() error { _, err := f.value(e.texts, e.label()); return err }
	return f
}

// pagingEntry is a runner flag under the name the app gave it; without a flag
// when the app turned it off.
func pagingEntry(cmd *cobra.Command, app *App, key, doc, kind string) *entry {
	name, short := app.nameOn(cmd, key)
	if name == "" {
		return newEntry(nil, key, doc, kind)
	}
	return newEntry(cmd, name+","+short, doc, kind)
}

// Repeat makes a flag a list: it is given once per item. "[]" alone is the
// empty list, but for texts, where it is one like any other.
func Repeat[T any](f *Flag[T]) *Flag[[]T] {
	return listOf(f, func(text string) ([]string, error) { return []string{text}, nil })
}

// RepeatOrCommas is Repeat for a flag that also takes its items in one word,
// split at commas. "[]" alone is always the empty list.
func RepeatOrCommas[T any](f *Flag[T]) *Flag[[]T] {
	f.entry.plain = false
	return listOf(f, func(text string) ([]string, error) {
		items := strings.Split(text, ",")
		for _, item := range items {
			if strings.TrimSpace(item) == "" {
				return nil, errEmptyItem
			}
		}
		return items, nil
	})
}

// isJSONList is whether a text is a list as JSON, which would be read as one
// item: "[\"a\",\"b\"]" as one ID.
func isJSONList(text string) bool {
	var list []json.RawMessage
	return strings.HasPrefix(strings.TrimSpace(text), "[") && json.Unmarshal([]byte(text), &list) == nil
}

func listOf[T any](f *Flag[T], split func(text string) ([]string, error)) *Flag[[]T] {
	e := f.entry
	e.list = true
	return &Flag[[]T]{entry: e, all: func(texts []string) ([]T, error) {
		out := []T{}
		if !e.plain && len(texts) == 1 && texts[0] == "[]" {
			return out, nil
		}
		for _, text := range texts {
			if !e.plain && isJSONList(text) {
				return nil, errJSONList
			}
			items, err := split(text)
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				v, err := f.one(item)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			}
		}
		return out, nil
	}}
}
