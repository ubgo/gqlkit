package commandspec

import (
	"strings"
	"testing"
	"time"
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
		{"envPrefix", cfg.App.EnvPrefix, "ACME_SHOP"},
		{"version", cfg.App.Version, "dev"},
		{"builtins", len(cfg.App.Builtins), len(BuiltinValues)},
		{"path", cfg.Server.Path, "/graphql"},
		{"timeout", cfg.Server.Timeout.Duration, 30 * time.Second},
		{"retries", *cfg.Server.Retries.Max, 2},
		{"mutations", cfg.Server.Retries.Mutations, MutationRetryUnsent},
		{"auth env", cfg.Auth.Env, "ACME_SHOP_TOKEN"},
		{"auth scheme", *cfg.Auth.Scheme, "Bearer"},
		{"auth sources", len(cfg.Auth.Sources), 4},
		{"store", cfg.Auth.Store, StoreAuto},
		{"host prompt", *cfg.Auth.Login.HostPrompt, true},
		{"profile env", cfg.Profiles.Env, "ACME_SHOP_PROFILE"},
		{"value flag", *cfg.Values["workspaceId"].Flag, "workspace-id"},
		{"value env", *cfg.Values["workspaceId"].Env, "ACME_SHOP_WORKSPACE_ID"},
		{"short o", cfg.Flags.Short[FlagOutput], "o"},
		{"flatten", *cfg.Flags.InputObjects.Flatten, 1},
		{"fileRef", *cfg.Flags.FileRef, "@"},
		{"global jq", cfg.Flags.Global[FlagJQ], true},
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
	cfg, err := ParseConfig([]byte(`{"app":{"name":"acme"},"auth":{"sources":[],"scheme":""},"values":{"w":{"flag":"","env":""}},"agents":{"llmsTxt":""}}`))
	if err != nil {
		t.Fatal(err)
	}
	Fill(cfg)
	if cfg.Auth.Sources == nil || len(cfg.Auth.Sources) != 0 {
		t.Errorf("sources = %v, want empty", cfg.Auth.Sources)
	}
	if *cfg.Auth.Scheme != "" || *cfg.Values["w"].Flag != "" || *cfg.Values["w"].Env != "" || *cfg.Agents.LlmsTxt != "" {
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
		{"bad builtin", `{"app":{"name":"a","builtins":["nope"]}}`, "app.builtins"},
		{"auth header in headers", `{"app":{"name":"a"},"server":{"headers":{"authorization":"x"}}}`, "auth header"},
		{"device without urls", `{"app":{"name":"a"},"auth":{"login":{"mode":"device"}}}`, "auth.device.start"},
		{"unknown value", `{"app":{"name":"a"},"arguments":{"x":{"value":"nope"}}}`, `no value named "nope"`},
		{"bad exit", `{"app":{"name":"a"},"errors":{"exact":{"x.y":70}}}`, "exit 70"},
		{"app exit range", `{"app":{"name":"a"},"errors":{"exits":{"12":"x"}}}`, "64 to 113"},
		{"bad format", `{"app":{"name":"a"},"output":{"formats":{"x":{"kind":"csv"}}}}`, "kind"},
		{"wrap without target", `{"app":{"name":"a"},"custom":{"x":{"mode":"wrap"}}}`, "wraps"},
		{"bad duration", `{"app":{"name":"a"},"server":{"timeout":"soon"}}`, "duration"},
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
