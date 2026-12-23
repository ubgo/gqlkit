package commands

import (
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// vaultSDL: an export whose values say which are secret.
const vaultSDL = `
type Entry { key: String! value: String! secret: Boolean! }
type Export { project: String! values: [Entry!]! }
type Query { export(project: String!): Export! }
`

const vaultAnswer = `{"project":"demo-app","values":[{"key":"API_URL","value":"https://api.example.com","secret":false},{"key":"DB_PASSWORD","value":"hunter2","secret":true}]}`

// vaultHooks: export hands values over (secrets show, env format by
// default); Entry.value is secret where Entry.secret is true; a custom
// get prints one value, masked in mask mode when secret.
func vaultHooks(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Acme"}
	m.Secrets.Fields = []string{"Entry.value"}
	m.Secrets.When = map[string]string{"Entry.value": "secret"}
	m.Secrets.Mask = "****"
	exp := m.Field("export")
	exp.Name = "export"
	exp.Secrets, exp.Sensitive = commandspec.SecretsShow, true
	exp.Output = &commandspec.CommandOutput{Default: "env", From: ".values", Formats: []string{"env", "json", "table"},
		Define: map[string]*commandspec.Format{"env": {Kind: commandspec.FormatKeyValue, From: ".values", Key: "key", Value: "value", Style: commandspec.KVDotenv}}}
	m.Add(&commandspec.Command{Name: "get", Kind: commandspec.KindCustom, Summary: "Print one value",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"KEY"}}})
	return nil
}

// vaultGet is the custom get: it reads export and prints one value, the
// mask when the run masks and the value is secret.
func vaultGet(c *Ctx) error {
	res, err := c.Call("export", map[string]any{"project": "demo-app"})
	if err != nil || res == nil {
		return err
	}
	var e struct {
		Values []struct {
			Key, Value string
			Secret     bool
		}
	}
	if err := res.Decode(&e); err != nil {
		return err
	}
	for _, v := range e.Values {
		if v.Key == c.Args[0] {
			if v.Secret && c.MaskSecrets() {
				v.Value = c.Mask()
			}
			_, err := c.Stdout.Write([]byte(v.Value + "\n"))
			return err
		}
	}
	return Exit(5, "not_found", c.Args[0]+" is not set")
}

// TestMaskSecretsMode: an app's mask mode (Options.MaskSecrets: an agent
// at the keyboard) masks the secret values of a command that prints values
// on purpose, in every format and over --show-secrets, and leaves the
// plain ones; off, the command prints every value as before. The custom
// command sees the mode through Ctx.MaskSecrets; api graphql masks fields
// named like a secret field.
func TestMaskSecretsMode(t *testing.T) {
	t.Parallel()
	list := genList(t, vaultSDL, commandgen.Hook(vaultHooks))
	on := false
	e := newEnv(t, list)
	e.fake.on("export", vaultAnswer)
	e.maskSecrets = func() bool { return on }
	e.setup = func(a *App) { a.Handle("get", vaultGet) }

	type check struct {
		args       []string
		show, hide []string
	}
	run := func(c check) {
		t.Helper()
		r := e.run("", c.args...)
		if r.code != 0 {
			t.Fatalf("mask=%v %v: exit %d %s", on, c.args, r.code, r.stderr)
		}
		for _, s := range c.show {
			if !strings.Contains(r.stdout, s) {
				t.Errorf("mask=%v %v: %q missing from\n%s", on, c.args, s, r.stdout)
			}
		}
		for _, s := range c.hide {
			if strings.Contains(r.stdout, s) {
				t.Errorf("mask=%v %v: %q printed:\n%s", on, c.args, s, r.stdout)
			}
		}
	}

	// Off: people get the values export exists to print.
	run(check{[]string{"export", "--project", "demo-app"}, []string{"API_URL=https://api.example.com", "DB_PASSWORD=hunter2"}, nil})
	run(check{[]string{"export", "--project", "demo-app", "-o", "json"}, []string{"hunter2"}, nil})
	run(check{[]string{"get", "DB_PASSWORD"}, []string{"hunter2"}, nil})

	on = true
	for _, args := range [][]string{
		{"export", "--project", "demo-app"},
		{"export", "--project", "demo-app", "-o", "json"},
		{"export", "--project", "demo-app", "-o", "table"},
		{"export", "--project", "demo-app", "--show-secrets"},
		{"export", "--project", "demo-app", "-o", "json", "--select", "values { key value secret }"},
	} {
		run(check{args, []string{"https://api.example.com", "****"}, []string{"hunter2"}})
	}
	run(check{[]string{"get", "DB_PASSWORD"}, []string{"****"}, []string{"hunter2"}})
	run(check{[]string{"get", "API_URL"}, []string{"https://api.example.com"}, nil})
	run(check{[]string{"api", "graphql", "--query", `{ export(project: "demo-app") { values { key value secret } } }`},
		[]string{"https://api.example.com", "****"}, []string{"hunter2"}})

}

// What llms.txt says about masking is what a run does: with the app's
// mask mode on for the run, --show-secrets unmasks nothing and the page
// says so; a command whose Secrets is SecretsShow prints secret values
// and its section says so. v0.1.2 said "masked unless --show-secrets is
// given" in both cases.
func TestLlmsMaskClaimsMatchRuns(t *testing.T) {
	t.Parallel()
	list := genList(t, vaultSDL, commandgen.Hook(vaultHooks))
	on := false
	e := newEnv(t, list)
	e.fake.on("export", vaultAnswer)
	e.maskSecrets = func() bool { return on }
	e.setup = func(a *App) { a.Handle("get", vaultGet) }

	if r := e.run("", "export", "--project", "demo-app"); !strings.Contains(r.stdout, "hunter2") {
		t.Fatalf("export does not print the secret value with mask mode off: %q", r.stdout)
	}
	page := e.run("", "describe", "--llms").stdout
	if s := llmsSection(page, "acme", "export"); !strings.Contains(s, "Prints secret fields unmasked") {
		t.Errorf("llms.txt section of export does not say it prints secret values:\n%s", s)
	}
	if !strings.Contains(page, "masked (****) unless --show-secrets is given") {
		t.Errorf("llms.txt with mask mode off lost the --show-secrets line:\n%s", page)
	}

	on = true
	if r := e.run("", "export", "--project", "demo-app", "--show-secrets"); strings.Contains(r.stdout, "hunter2") {
		t.Fatalf("mask mode on: --show-secrets printed the secret value")
	}
	page = e.run("", "describe", "--llms").stdout
	if strings.Contains(page, "unless --show-secrets is given") || !strings.Contains(page, "mask mode is on for this run, so they stay masked even with --show-secrets") {
		t.Errorf("llms.txt with mask mode on claims --show-secrets unmasks:\n%s", page)
	}
	if s := llmsSection(page, "acme", "export"); strings.Contains(s, "Prints secret fields unmasked") {
		t.Errorf("mask mode on: llms.txt says export prints secret values:\n%s", s)
	}
}
