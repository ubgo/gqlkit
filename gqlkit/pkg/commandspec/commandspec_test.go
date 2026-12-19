package commandspec

import (
	"strings"
	"testing"
)

func TestParseConfigUnknownKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, in, want string
	}{
		{"top level", `{"app":{"name":"acme"},"colour":true}`, `unknown key "colour"`},
		{"nested", `{"app":{"name":"acme","nmae":"x"}}`, `unknown key "nmae"`},
		{"command", `{"app":{"name":"acme"},"commands":{"setX":{"nam":"x"}}}`, `unknown key "nam"`},
		{"column object", `{"app":{"name":"acme"},"commands":{"x":{"output":{"columns":[{"titel":"A","path":".a"}]}}}}`, `unknown key "titel"`},
		{"paging", `{"app":{"name":"acme"},"commands":{"x":{"paging":{"stile":"relay"}}}}`, `unknown key "stile"`},
		{"dollar key", `{"app":{"name":"acme"},"commands":{"$grups":{}}}`, `unknown key`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseConfig([]byte(tc.in))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestParseConfigJSONC(t *testing.T) {
	t.Parallel()
	cfg, err := ParseConfig([]byte(`{
		// a comment
		"app": { "name": "acme", },
		"commands": {
			"$groups": { "var": ["vars"] },
			"setVariable": { "name": "var set", "paging": false,
				"output": { "columns": ["updatedAt", { "title": "K", "path": ".key" }] } },
		},
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Commands.Groups["var"][0] != "vars" {
		t.Fatalf("groups = %v", cfg.Commands.Groups)
	}
	cc := cfg.Commands.Fields["setVariable"]
	if cc.Name != "var set" || !cc.Paging.Off {
		t.Fatalf("command = %+v", cc)
	}
	if got := cc.Output.Columns[0]; got.Title != "UPDATED" || got.Path != ".updatedAt" {
		t.Fatalf("column = %+v", got)
	}
}

func TestFillDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := ParseConfig([]byte(`{"app":{"name":"acme-shop"},"values":{"workspaceId":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	Fill(cfg)
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		got, want any
	}{
		{"value flag", *cfg.Values["workspaceId"].Flag, "workspace-id"},
		{"flatten", *cfg.Flags.InputObjects.Flatten, 1},
		{"prefix", cfg.Flags.InputObjects.Prefix, PrefixNone},
		{"fileRef", *cfg.Flags.FileRef, "@"},
		{"pipe", cfg.Output.Default.Pipe, FormatJSON},
		{"depth", *cfg.Output.Select.Depth, 2},
		{"mask", cfg.Secrets.Mask, DefaultMask},
		{"page size", cfg.Paging.PageSize, 100},
		{"max items", cfg.Paging.MaxItems, 10000},
		{"http 5xx", cfg.Errors.HTTP[HTTP5xx], ExitUnavailable},
		{"llms", *cfg.Agents.LlmsTxt, LlmsFile},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
}

func TestFillKeepsExplicitEmpty(t *testing.T) {
	t.Parallel()
	cfg, err := ParseConfig([]byte(`{"app":{"name":"acme"},"values":{"w":{"flag":""}},"agents":{"llmsTxt":""}}`))
	if err != nil {
		t.Fatal(err)
	}
	Fill(cfg)
	if *cfg.Values["w"].Flag != "" || *cfg.Agents.LlmsTxt != "" {
		t.Error("an explicit empty string was replaced by a default")
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, in, want string
	}{
		{"no name", `{}`, "app.name is required"},
		{"bad name", `{"app":{"name":"Acme"}}`, "must be lower case"},
		{"auth is the app's", `{"app":{"name":"a"},"auth":{"env":"A_TOKEN"}}`, "unknown key \"auth\""},
		{"server is the app's", `{"app":{"name":"a"},"server":{"host":"https://example.com"}}`, "unknown key \"server\""},
		{"profiles are the app's", `{"app":{"name":"a"},"profiles":{}}`, "unknown key \"profiles\""},
		{"env vars are the app's", `{"app":{"name":"a","envPrefix":"A"}}`, "unknown key \"envPrefix\""},
		{"unknown value", `{"app":{"name":"a"},"arguments":{"x":{"value":"nope"}}}`, `no value named "nope"`},
		{"bad exit", `{"app":{"name":"a"},"errors":{"exact":{"x.y":70}}}`, "exit 70"},
		{"app exit range", `{"app":{"name":"a"},"errors":{"exits":{"12":"x"}}}`, "64 to 113"},
		{"bad format", `{"app":{"name":"a"},"output":{"formats":{"x":{"kind":"csv"}}}}`, "kind"},
		{"wrap without target", `{"app":{"name":"a"},"custom":{"x":{"mode":"wrap"}}}`, "wraps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := ParseConfig([]byte(tc.in))
			if err == nil {
				Fill(cfg)
				err = Validate(cfg)
			}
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

func TestParseListVersion(t *testing.T) {
	t.Parallel()
	if _, err := ParseList([]byte(`{"format":2,"commands":[]}`)); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("err = %v", err)
	}
	if _, err := ParseList([]byte(`{"format":1,"commands":[]}`)); err != nil {
		t.Fatal(err)
	}
}
