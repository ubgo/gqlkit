package commandspec

import (
	"strings"
	"testing"
)

func TestFillDefaults(t *testing.T) {
	t.Parallel()
	l := &List{App: App{Name: "acme-shop"}, Values: map[string]*Value{"workspaceId": {}}, Commands: []*Command{{Name: "ping", Kind: KindQuery}}}
	FillList(l)
	if err := ValidateList(l); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		got, want any
	}{
		{"value flag", *l.Values["workspaceId"].Flag, "workspace-id"},
		{"flatten", *l.Flags.InputObjects.Flatten, 1},
		{"prefix", l.Flags.InputObjects.Prefix, PrefixNone},
		{"fileRef", *l.Flags.FileRef, "@"},
		{"pipe", l.Output.Default.Pipe, FormatJSON},
		{"mask", l.Secrets.Mask, DefaultMask},
		{"page size", l.Paging.PageSize, 100},
		{"max items", l.Paging.MaxItems, 10000},
		{"http 5xx", l.Errors.HTTP[HTTP5xx], ExitUnavailable},
		{"llms", *l.Agents.LlmsTxt, LlmsFile},
		{"command secrets", l.Commands[0].Secrets, SecretsMask},
		{"command aliases", len(l.Commands[0].Aliases), 0},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
	if l.Commands[0].Aliases == nil || l.Commands[0].Args == nil {
		t.Error("nil aliases or args after FillList")
	}
}

func TestFillKeepsExplicitEmpty(t *testing.T) {
	t.Parallel()
	l := &List{App: App{Name: "acme"}, Values: map[string]*Value{"w": {Flag: Ptr("")}}, Agents: Agents{LlmsTxt: Ptr("")}}
	FillList(l)
	if *l.Values["w"].Flag != "" || *l.Agents.LlmsTxt != "" {
		t.Error("an explicit empty string was replaced by a default")
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	cmd := func(c *Command) []*Command {
		if c.Kind == "" {
			c.Kind = KindQuery
		}
		if c.Name == "" {
			c.Name = "x"
		}
		return []*Command{c}
	}
	for _, tc := range []struct {
		name string
		in   *List
		want string
	}{
		{"bad name", &List{App: App{Name: "Acme"}}, "must be lower case"},
		{"unknown value", &List{App: App{Name: "a"}, Commands: cmd(&Command{Args: []*Arg{{Name: "w", Kind: ArgString, Source: &ArgSource{Value: "nope"}}}})}, `no value named "nope"`},
		{"unknown resolver", &List{App: App{Name: "a"}, Commands: cmd(&Command{Args: []*Arg{{Name: "w", Kind: ArgString, Source: &ArgSource{Resolve: "nope"}}}})}, `"nope" is not in Arguments`},
		{"bad exit", &List{App: App{Name: "a"}, Errors: Errors{Exact: map[string]int{"x.y": 70}}}, "exit 70"},
		{"app exit range", &List{App: App{Name: "a"}, Errors: Errors{Exits: map[string]string{"12": "x"}}}, "64 to 113"},
		{"bad format", &List{App: App{Name: "a"}, Output: Output{Formats: map[string]*Format{"x": {Kind: "csv"}}}}, "Kind"},
		{"wrap without target", &List{App: App{Name: "a"}, Commands: cmd(&Command{Kind: KindCustom, Custom: &CustomSpec{Mode: ModeWrap}})}, "Wraps"},
		{"secret positional", &List{App: App{Name: "a"}, Commands: cmd(&Command{Args: []*Arg{{Name: "v", Kind: ArgString, Secret: true, Positional: 1}}})}, "cannot be positional"},
		{"secret int", &List{App: App{Name: "a"}, Commands: cmd(&Command{Args: []*Arg{{Name: "v", Kind: ArgInt, Secret: true}}})}, "single string"},
		{"long short", &List{App: App{Name: "a"}, Commands: cmd(&Command{Args: []*Arg{{Name: "v", Kind: ArgString, Short: "vv"}}})}, "one letter"},
		{"bad paging style", &List{App: App{Name: "a"}, Commands: cmd(&Command{Paging: &PagingSpec{Style: "pages", Items: "."}})}, "Paging.Style"},
		{"bad secrets mode", &List{App: App{Name: "a"}, Commands: cmd(&Command{Secrets: "hide"})}, "Secrets"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			FillList(tc.in)
			err := ValidateList(tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCamelWords(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"setVariable":      "set variable",
		"userID":           "user id",
		"HTTPCode":         "http code",
		"completeAllTodos": "complete all todos",
		"acme-shop":        "acme shop",
		"priceCents":       "price cents",
	} {
		if got := strings.Join(CamelWords(in), " "); got != want {
			t.Errorf("CamelWords(%q) = %q, want %q", in, got, want)
		}
	}
}

// Columns takes field names, jq paths (an "=" in one included) and
// "TITLE=path" pairs.
func TestColumns(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Column{
		"key":                     {Title: "KEY", Path: ".key"},
		"updatedAt":               {Title: "UPDATED", Path: ".updatedAt"},
		".user.name":              {Title: "NAME", Path: ".user.name"},
		"USER=.user.name":         {Title: "USER", Path: ".user.name"},
		"USER=name":               {Title: "USER", Path: ".name"},
		`PAID=.status == "PAID"`:  {Title: "PAID", Path: `.status == "PAID"`},
		`TAGS=[.tags[].name]|add`: {Title: "TAGS", Path: "[.tags[].name]|add"},
	} {
		got := Columns(in)
		if len(got) != 1 || got[0].Title != want.Title || got[0].Path != want.Path {
			t.Errorf("Columns(%q) = %+v, want %+v", in, got, want)
		}
	}
	if c := Columns(".a=.b")[0]; c.Path != ".a=.b" {
		t.Errorf("a spec that starts with a dot is a path, got %+v", c)
	}
}
