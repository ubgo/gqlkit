package commands

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// A raw document's kind reaches the app's Send as Request.Kind (a Sender
// may route mutations differently). Ctx.Query compared the first bytes
// without trimming, so a document that began with a newline or a comment
// was sent as a query.
func TestDocumentKind(t *testing.T) {
	t.Parallel()
	for doc, want := range map[string]string{
		"mutation { a }":                commandspec.KindMutation,
		"\n  mutation M($x: Int) { a }": commandspec.KindMutation,
		"# note\nmutation { a }":        commandspec.KindMutation,
		"\ufeffmutation{a}":             commandspec.KindMutation,
		"query { a }":                   commandspec.KindQuery,
		"{ mutation }":                  commandspec.KindQuery,
		"":                              commandspec.KindQuery,
		"# only a comment":              commandspec.KindQuery,
		"query mutation { a }":          commandspec.KindQuery,
		"mutationish":                   commandspec.KindQuery,
	} {
		if got := commandspec.DocumentKind(doc); got != want {
			t.Errorf("commandspec.DocumentKind(%q) = %s, want %s", doc, got, want)
		}
	}
	replace := &commandspec.Command{Kind: commandspec.KindCustom, Document: "mutation { cancelOrder }"}
	if got := commandspec.CommandKind(replace); got != commandspec.KindMutation {
		t.Errorf("a replace entry keeps its document's kind, got %s", got)
	}
}

// TestEveryKindIsParsed: every argument kind but a plain string checks the
// text it is given. The "duration" kind was listed and documented but had
// no parser, so a scalar mapped to it took any text.
func TestEveryKindIsParsed(t *testing.T) {
	t.Parallel()
	inv := inputInv(context.Background(), strings.NewReader(""))
	commandspec.FillList(inv.list)
	for _, kind := range commandspec.ArgKindValues {
		if kind == commandspec.ArgString {
			continue
		}
		a := &commandspec.Arg{Name: "x", Flag: "x", Kind: kind}
		if kind == commandspec.ArgEnum {
			a.Choices = []string{"A"}
		}
		if _, err := inv.admit(a, inValue{way: inText, words: []string{"not a value"}}); err == nil {
			t.Errorf("kind %s took %q", kind, "not a value")
		}
	}
}

// TestAgesAreFinite: an age's number of days or weeks must be a finite
// time.Duration; "NaNd" or "1e300d" were converted to an arbitrary time.
// The first number of days past a time.Duration was read as 292 years the
// other way (blind test 7, I83).
func TestAgesAreFinite(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"NaNd", "Infw", "-Infd", "1e300d", "nand", "106751.99116730064d", "-106751.99116730064d", "15250.284452471520w"} {
		if d, ok := commandspec.ReadAge(s); ok {
			t.Errorf("commandspec.ReadAge(%q) = %v, want refused", s, d)
		}
	}
	for s, want := range map[string]time.Duration{"7d": 7 * 24 * time.Hour, "2w": 14 * 24 * time.Hour, "1.5d": 36 * time.Hour, "90m": 90 * time.Minute} {
		if d, ok := commandspec.ReadAge(s); !ok || d != want {
			t.Errorf("commandspec.ReadAge(%q) = %v, %v; want %v", s, d, ok, want)
		}
	}
}
