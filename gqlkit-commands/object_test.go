package commands

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The three ways the generator uses an Object that a command line can break.
func TestObjectsTheGeneratorNeeds(t *testing.T) {
	t.Parallel()
	check := func(o *Object) error {
		return CheckFields(o, Fields{"style": CheckObject(func(o *Object) error { return CheckFields(o, Fields{"border": CheckString}) })})
	}
	t.Run("a null where the command fills a field", func(t *testing.T) {
		t.Parallel()
		cmd := &cobra.Command{}
		f := JSONFlag(cmd, "input-json", "")
		if err := cmd.ParseFlags([]string{"--input-json", `{"style":null}`}); err != nil {
			t.Fatal(err)
		}
		o, err := f.Object("input")
		if err != nil {
			t.Fatal(err)
		}
		if err := o.Check(check, "style.border"); err == nil || !strings.Contains(err.Error(), "input.style") {
			t.Errorf("%v, want input.style named", err)
		}
	})
	t.Run("a whole list that is none", func(t *testing.T) {
		t.Parallel()
		for _, text := range []string{"5", "null", `{"a":1}`} {
			cmd := &cobra.Command{}
			f := JSONFlag(cmd, "grid", "")
			if err := cmd.ParseFlags([]string{"--grid", text}); err != nil {
				t.Fatal(err)
			}
			if _, err := f.List("grid"); err == nil || !strings.Contains(err.Error(), "--grid must be a JSON list") {
				t.Errorf("--grid %s: %v", text, err)
			}
		}
	})
	t.Run("a word for a field", func(t *testing.T) {
		t.Parallel()
		cmd := &cobra.Command{}
		f, whole := StringFlag(cmd, "title", ""), JSONFlag(cmd, "input-json", "")
		if err := cmd.ParseFlags([]string{"--input-json", `{"title":"a"}`}); err != nil {
			t.Fatal(err)
		}
		o := NewObject("input")
		if err := f.WordInto([]string{"b"}, 0, o, "title"); err != nil || !o.Given() || !o.Has("title") {
			t.Errorf("the word is not in the object: %v", err)
		}
		if err := f.WordInto(nil, 0, o, "other"); err != nil || o.Has("other") {
			t.Errorf("no word and no flag gave a field: %v", err)
		}
		o, err := whole.Object("input")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.WordInto([]string{"b"}, 0, o, "title"); err == nil || !strings.Contains(err.Error(), "the word TITLE both give input.title") {
			t.Errorf("a field given twice: %v", err)
		}
	})
}

// I72: input from a stream that never ends took all the memory there is.
func TestReadTextStopsAtItsLimit(t *testing.T) {
	t.Parallel()
	const size, limit = 5000, 1000
	from := strings.NewReader(strings.Repeat("x", size))
	if _, err := readText(from, limit); err == nil || from.Len() != size-limit-1 {
		t.Errorf("%v, and %d bytes are left of %d", err, from.Len(), size)
	}
	if maxInput > 256<<20 {
		t.Errorf("an input may take %d bytes", maxInput)
	}
}
