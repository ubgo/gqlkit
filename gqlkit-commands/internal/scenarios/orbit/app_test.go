package orbit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orbit"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orbit/cmdlist"
)

const login = "account login --email a@x.c --pin-stdin"

// oddForms are written forms of the secret «odd» no error may hold.
var oddForms = map[string][]string{
	"b64":   {"YSJiJ2M8ZD4mU2VjcmV0MQ"},
	"hex":   {"61226227633c643e2653656372657431"},
	"html":  {"a&#34;b", "c&lt;d", "&lt;d&gt;&amp;"},
	"upper": {`C<D>&`, "SECRET1"},
	"lower": {`c<d>&`, "secret1"},
	"trunc": {`c<d>&`, `a"b'c`},
	"sq":    {`''c<d>`, `a"b''c`},
	"jj":    {`b'c`, "u003cd", "c<d>"},
}

func TestMain(m *testing.M) {
	h.Main(scenarios()...)
	os.Exit(m.Run())
}

func TestScenario(t *testing.T) { h.Play(t, scenarios()...) }

func scenarios() []*h.Scenario {
	// The sweeps over every shape of the secrets, and the runs on a real
	// terminal, are scenarios of their own, so they run beside the rest.
	part := func(name string, given map[string]string, steps []h.Step) *h.Scenario {
		return &h.Scenario{
			Allowed: sweepAllows, Name: "round5-orbit" + name, App: "orbit", List: orbit.Lists()[0], Mount: mount, Resolve: Resolve, Bend: Bend,
			InSecrets: given, OutSecrets: Secrets(), Shapes: Shapes, Token: "tok-APPAUTH-77", Steps: steps,
		}
	}
	sweep := map[string]string{"IN": h.Sentinel("", "IN")}
	return append([]*h.Scenario{
		part("", map[string]string{
			"pin": "pw-IN-1", "ask": "ask-pw-IN-1", "odd": `a"b'c<d>&Secret1`, "tabbed": "tab\there Secret9", "newsecret": "new-secret-1",
			"hostpw": "hostPW99", "qskey": "QSKEY77", "pathkey": "PATHKEY55", "badtoken": "token-XYZ", "privkey": "PK-IN-77",
		}, append(orbitFindings(), orbitChecked()...)),
		part("-echo-answers", sweep, echoAnswers()),
		part("-echo-given", sweep, echoGiven()),
		part("-masks", sweep, masks()),
		part("-terminal", map[string]string{"typed": "pw-IN-1"}, typed()),
	}, valued()...)
}

func mount(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	send := o.Send
	o.Send = func(ctx context.Context, cmd *cobra.Command, req commands.Request) (*commands.Response, error) {
		if r.Env("PANIC") == "send" {
			panic(string(req.Variables))
		}
		return send(ctx, cmd, req)
	}
	if r.Env("BADTOKEN") != "" {
		o.Send = commands.HTTPSender(r.URL, func(q *http.Request) error {
			q.Header.Set("Authorization", "Bearer bad\ntoken-XYZ")
			return nil
		})
	}
	return cmdlist.Mount(root, cmdlist.Code{
		AsksForKey:              func(a cmdlist.VariableSetArgs) bool { return a.Input.Key == "ASK" },
		CredentialRotateCommand: rotate,
		ProbeCommand:            probe,
		ProjectDump:             func(w io.Writer, rows []cmdlist.ProjectGetResult) error { return dump(w, rows, r) },
		VariableDelete:          func(_ *commands.Ctx, _ cmdlist.VariableDeleteArgs, next func() error) error { return next() },
		VariableDump:            func(w io.Writer, rows []cmdlist.VariableListRow) error { return dump(w, rows, r) },
		VariableRaw:             func(v cmdlist.VariableListRow) string { return fmt.Sprintf("%s=%s", v.Key, v.Value) },
		WeakPin:                 func(a cmdlist.AccountLoginArgs) bool { return strings.HasPrefix(a.Pin.Reveal(), "ask") },
	}, o)
}

// dump is a Go format that prints JSON, or fails with all it was given.
func dump(w io.Writer, rows any, r *h.Run) error {
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	switch r.Env("PANIC") {
	case "fmt":
		panic(string(b))
	case "fmterr":
		return errors.New(string(b))
	}
	_, err = fmt.Fprintf(w, "GO %s\n", b)
	return err
}

type rotated struct {
	Email string          `json:"email"`
	Token commands.Secret `json:"token"`
}

// rotate does one thing with a secret a person gave.
func rotate(c *commands.Ctx, in cmdlist.CredentialRotateInput) error {
	pin, err := c.ReadSecret("New pin:", in.PinStdin)
	if err != nil {
		return err
	}
	switch in.How {
	case "exit":
		return commands.Exit(commands.ExitConflict, "conflict", "pin "+pin.Reveal()+" was used before")
	case "code":
		return commands.Exit(commands.ExitConflict, pin.Reveal(), "used before")
	case "err":
		return fmt.Errorf("bad pin %q", pin.Reveal())
	case "panic":
		panic(pin.Reveal())
	case "print":
		return commands.Print(c, rotated{in.Email, pin})
	case "query":
		_, err := commands.Do(c, cmdlist.AccountCheckPinOp, cmdlist.AccountCheckPinVars{Pin: pin})
		return err
	}
	if err := c.Confirm("Change the pin?"); err != nil {
		return err
	}
	s, err := commands.Do(c, cmdlist.AccountLoginOp, cmdlist.AccountLoginVars{Email: in.Email, Pin: pin})
	if err != nil {
		return err
	}
	return commands.Print(c, s)
}

// probe does one thing with the secrets of an answer.
func probe(c *commands.Ctx, in cmdlist.ProbeInput) error {
	p, err := commands.Do(c, cmdlist.ProjectGetOp, cmdlist.ProjectGetVars{Slug: "atlas"})
	if err != nil {
		return err
	}
	key := p.DeployKey.Reveal()
	switch in.How {
	case "exit":
		return commands.Exit(commands.ExitConflict, "conflict", fmt.Sprintf("key %s pin %s codes %v", key, p.Pin.Reveal(), p.Codes[0].Reveal()))
	case "code":
		return commands.Exit(commands.ExitConflict, key, "bad")
	case "err":
		return fmt.Errorf("key %s pin %s", key, p.Pin.Reveal())
	case "panic":
		panic(key)
	}
	return commands.Print(c, p)
}
