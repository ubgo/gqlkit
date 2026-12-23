package commands

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
)

// H23: the guide said "*Ctx is a context.Context", which does not compile:
// Ctx's Value(name) hides the context's. A sentence of the guides or of a
// go comment that calls a Ctx or a HookCtx a context must match what the
// types are, and the one to pass, c.Context, is one.
func TestDocsSayWhatACtxIs(t *testing.T) {
	t.Parallel()
	ctx := reflect.TypeFor[context.Context]()
	for name, typ := range map[string]reflect.Type{"Ctx": reflect.TypeFor[*Ctx](), "HookCtx": reflect.TypeFor[*HookCtx]()} {
		if typ.Implements(ctx) {
			t.Errorf("*%s is a context.Context now: say so in the docs and change this test", name)
		}
	}
	if f, ok := reflect.TypeFor[Ctx]().FieldByName("Context"); !ok || !f.Type.Implements(ctx) {
		t.Error("c.Context is no context.Context")
	}
	claim := regexp.MustCompile("(?i)\\b(a |\\*|\\*commands\\.)?(Hook)?Ctx`?\\*{0,2} (is|as|implements|works as|embeds) (itself )?an? `?context")
	var files []string
	for _, glob := range []string{"*.go", "*.md", "../docs/*.md", "../docs/*/*.md", "../examples/commands/*/*.md", "../examples/commands/*/*.go"} {
		found, err := filepath.Glob(glob)
		if err != nil || len(found) == 0 {
			t.Fatalf("%s: %v, %d files", glob, err, len(found))
		}
		files = append(files, found...)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := claim.Find(b); m != nil && filepath.Base(f) != "ctx_context_test.go" {
			t.Errorf("%s says %q: it is none; name c.Context", f, m)
		}
	}
}
