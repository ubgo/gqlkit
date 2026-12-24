package commandgen

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// P9: a flag, or a word, that would mean another argument than in the package it
// replaces.
func TestAFlagKeepsItsMeaning(t *testing.T) {
	t.Parallel()
	const (
		before = `type Mutation { make(input: In!): Boolean! drop(id: ID!, ownerID: ID): Boolean! move(a: ID!, b: ID!): Boolean! } input In { title: String days: Int } type Query { a: Int }`
		after  = `type Mutation { make(input: In!, days: Int): Boolean! drop(id: ID!, ownerId: ID, ownerID: ID): Boolean! move(a: ID!, b: ID!): Boolean! } input In { title: String days: Int } type Query { a: Int }`
	)
	dir := module(t)
	out, schema := filepath.Join(dir, "list"), filepath.Join(dir, "schema.graphql")
	generate := func(sdl string, hook func(*Model) error) error {
		if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Generate(Config{Schema: []string{schema}, Output: out}, Hook(named), Hook(hook))
		return err
	}
	words := func(names ...string) func(*Model) error {
		return func(m *Model) error {
			return steps(m.Positional(m.Field("drop"), "id", "ownerID"), m.Positional(m.Field("move"), names...))
		}
	}
	if err := generate(before, words("a", "b")); err != nil {
		t.Fatal(err)
	}
	if err := generate(before, words("a", "b")); err != nil {
		t.Errorf("the same again: %v", err)
	}
	err := generate(after, words("a", "b"))
	for _, want := range []string{
		"command make: --days was argument input.days and would be argument days", `c.Arg("input.days").Flag = "days"`, `c.Arg("days").Flag`,
		"command drop: --owner-id was argument ownerID and would be argument ownerId",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not say %q", err, want)
		}
	}
	keep := func(m *Model) error {
		m.Field("make").Arg("input.days").Flag, m.Field("make").Arg("days").Flag = "days", "all-days"
		m.Field("drop").Arg("ownerID").Flag, m.Field("drop").Arg("ownerId").Flag = "owner-id", "owner"
		return words("a", "b")(m)
	}
	if err := generate(after, keep); err != nil {
		t.Errorf("the old meaning kept: %v", err)
	}
	if err := generate(after, both(newFlags, words("a", "b"))); err != nil {
		t.Errorf("the new meaning taken: %v", err)
	}
	if err := generate(after, both(newFlags, words("b", "a"))); err == nil || !strings.Contains(err.Error(), "command move: the word 1 was a and would be b") || !strings.Contains(err.Error(), "describe.json") {
		t.Errorf("words that changed places: %v", err)
	}
	if err := os.Remove(filepath.Join(out, "describe.json")); err != nil {
		t.Fatal(err)
	}
	if err := generate(after, both(newFlags, words("b", "a"))); err != nil {
		t.Errorf("without the old description: %v", err)
	}
}

// newFlags name the old arguments anew, and leave their flags to the new ones.
func newFlags(m *Model) error {
	m.Field("make").Arg("input.days").Flag, m.Field("drop").Arg("ownerID").Flag = "in-days", "old-owner"
	return nil
}

// Whatever an API adds, a flag of the last package means what it meant, is gone,
// or fails the generation.
func TestNoAdditionTakesAFlagInSilence(t *testing.T) {
	t.Parallel()
	const before = `make(input: In!, plan: Plan, userId: ID): Boolean!`
	in, plan := "title: String days: Int", "size: Int"
	refused := 0
	for _, add := range []struct{ arg, in, plan string }{
		{arg: "days: Int"}, {arg: "size: Int"}, {arg: "inputDays: Int"}, {arg: "userID: ID"}, {arg: "input_json: String"}, {arg: "planJson: String"},
		{plan: "days: Int"}, {plan: "title: String"}, {in: "size: Int"}, {in: "userId: ID"}, {in: "plan: String"}, {arg: "days: Int", plan: "days: Int"}, {arg: "other: In"},
	} {
		dir := t.TempDir()
		build := func(args, in, plan string) *Result {
			schema := filepath.Join(dir, "schema.graphql")
			sdl := "type Query { a: Int } input In { " + in + " } input Plan { " + plan + " } type Mutation { " + args + " }"
			if err := os.WriteFile(schema, []byte(sdl), 0o600); err != nil {
				t.Fatal(err)
			}
			res, err := Build(Config{Schema: []string{schema}, Package: "list"}, Hook(named))
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		old := build(before, in, plan)
		if err := old.write(dir); err != nil {
			t.Fatal(err)
		}
		// Each addition stands first, where it takes what it can.
		now := build(strings.Replace(before, "(", "("+add.arg+" ", 1), add.in+" "+in, add.plan+" "+plan)
		moved := false
		for _, was := range old.Model.Field("make").Args {
			for _, a := range now.Model.Field("make").Args {
				moved = moved || typedFlag(a) == typedFlag(was) && a.Name != was.Name
			}
		}
		if err := now.checkMeanings(dir); (err != nil) != moved {
			t.Errorf("%+v: a flag moved %t, and the generation says %v", add, moved, err)
		}
		if moved {
			refused++
		}
	}
	if refused == 0 {
		t.Error("no addition took a flag: the test looks at nothing")
	}
}

// The same between an argument and a flag of ours, in both directions: whichever
// has the flag now, one that had another meaning is gone or fails.
func TestAFlagOfOursKeepsItsMeaning(t *testing.T) {
	t.Parallel()
	const (
		bare  = `list(offset: Int, size: Int, in: Box): Rows! drop(id: ID!): Boolean`
		types = ` type Rows { rows: [Row!]! } type Row { id: ID! token: String } input Box { a: Int } input Other { %s: Int }`
	)
	page := func(m *Model) error {
		m.Field("list").Confirm = &commandspec.Confirm{Message: "Sure?"}
		m.Secrets.Fields = []string{"Row.token"}
		return m.Page(m.Field("list"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "size", Offset: "offset", Items: "rows"})
	}
	graph := map[string]string{
		"dry-run": "dryRun", "show-secrets": "showSecrets", "no-headers": "noHeaders",
	}
	for _, key := range commandspec.GlobalFlagValues {
		name := cmp.Or(graph[key], key)
		dir := t.TempDir()
		build := func(fields string, flags map[string]commandspec.FlagSetting, hooks ...func(*Model) error) *Result {
			schema := filepath.Join(dir, "schema.graphql")
			if err := os.WriteFile(schema, []byte("type Query { "+fields+" }"+fmt.Sprintf(types, name)), 0o600); err != nil {
				t.Fatal(err)
			}
			res, err := Build(Config{Schema: []string{schema}, Package: "list", Flags: flags}, Hook(both(append([]func(*Model) error{named, page}, hooks...)...)))
			if err != nil {
				t.Fatalf("%s: %v", key, err)
			}
			return res
		}
		with := strings.Replace(bare, "(", "("+name+": Int ", 1)
		nested := strings.Replace(bare, "(", "(other: Other ", 1)
		twice := strings.Replace(nested, "(", "(more: Other ", 1)
		flag := func(arg, flag string) func(*Model) error {
			return func(m *Model) error { m.Field("list").Arg(arg).Flag = flag; return nil }
		}
		renamed := map[string]commandspec.FlagSetting{key: {Name: "our-" + key}}
		ours, its := "the runner's "+key+" flag", "argument "+name
		for _, tc := range []struct {
			note     string
			old, now *Result
			want     []string // nil where it generates
		}{
			{"nothing new", build(bare, nil), build(bare, nil), nil},
			{"a new argument takes ours", build(bare, nil), build(with, nil), []string{"--" + key + " was " + ours + " and would be " + its, fmt.Sprintf("c.Arg(%q).Flag", name), "Config.Flags"}},
			{"a field takes ours", build(bare, nil), build(nested, nil), []string{ours + " and would be argument other." + name}},
			{"settled by the argument's flag", build(bare, nil), build(with, nil, flag(name, "its")), nil},
			{"settled by our name", build(bare, nil), build(with, renamed), nil},
			{"the argument keeps it", build(with, nil), build(with, nil), nil},
			{"the argument goes, and ours is back", build(with, nil), build(bare, nil), []string{"--" + key + " was " + its + " and would be " + ours, "Config.Flags"}},
			{"two fields have one name, and ours is back", build(nested, nil), build(twice, nil), []string{"--" + key + " was argument other." + name + " and would be " + ours, fmt.Sprintf("c.Arg(%q).Flag", "other."+name)}},
			{"that settled", build(nested, nil), build(twice, nil, flag("other."+name, "its")), nil},
		} {
			if err := tc.old.write(dir); err != nil {
				t.Fatal(err)
			}
			err := tc.now.checkMeanings(dir)
			if (err != nil) != (tc.want != nil) {
				t.Errorf("%s, %s: %v", key, tc.note, err)
				continue
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s, %s: %v does not say %q", key, tc.note, err, want)
				}
			}
		}
	}
}

// The runner's --limit writes the page size, so paging a command by its argument
// limit changes no line; a page taken away does.
func TestPagingAndTheFlagLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.graphql")
	if err := os.WriteFile(schema, []byte("type Query { list(limit: Int, offset: Int): [Int!]! }"), 0o600); err != nil {
		t.Fatal(err)
	}
	build := func(paged bool) *Result {
		res, err := Build(Config{Schema: []string{schema}, Package: "list"}, Hook(named), Hook(func(m *Model) error {
			if !paged {
				return nil
			}
			return m.Page(m.Field("list"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
		}))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	plain, paged := build(false), build(true)
	if err := errors.Join(plain.write(dir), paged.checkMeanings(dir)); err != nil {
		t.Errorf("paged now: %v", err)
	}
	if err := errors.Join(paged.write(dir), paged.checkMeanings(dir)); err != nil {
		t.Errorf("still paged: %v", err)
	}
	if err := plain.checkMeanings(dir); err == nil || !strings.Contains(err.Error(), "--limit was the runner's limit flag and would be argument limit") {
		t.Errorf("no longer paged: %v", err)
	}
}
