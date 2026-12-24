package commandgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		"command make: --days was input.days and would be days", `c.Arg("input.days").Flag = "days"`, `c.Arg("days").Flag`,
		"command drop: --owner-id was ownerID and would be ownerId",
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
