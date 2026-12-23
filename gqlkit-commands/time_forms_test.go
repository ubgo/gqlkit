package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// snoozeSDL has a time an argument needs in the future (until), one in
// the past (since) and a calendar day (on).
const snoozeSDL = `
scalar DateTime
scalar Day
type Note { id: ID! }
type Query { notes(since: DateTime, on: Day): [Note!]! }
type Mutation { snooze(id: ID!, until: DateTime!): Note! }
`

func snoozeEnv(t *testing.T) *env {
	t.Helper()
	list := genListWith(t, snoozeSDL, commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Day": commandspec.ArgDate}},
		commandgen.Hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil }))
	return newEnv(t, list)
}

// dryVar is one variable of a dry run.
func dryVar(t *testing.T, r result, name string) any {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("dry run: exit %d: %s", r.code, r.stderr)
	}
	var req struct{ Variables map[string]any }
	if err := json.Unmarshal([]byte(r.stdout), &req); err != nil {
		t.Fatalf("dry run output: %v: %q", err, r.stdout)
	}
	return req.Variables[name]
}

// An age is back from now, "+age" ahead of it: v0.1.2 had no way to give
// a future time by age, so `snooze --until 7d` sent a past date, and
// "-7d" meant the future. The clock of the harness is 2026-12-19 12:00 UTC.
func TestTimeAgeDirection(t *testing.T) {
	t.Parallel()
	e := snoozeEnv(t)
	for _, tc := range []struct{ in, want string }{
		{"7d", "2026-12-12T12:00:00Z"},
		{"-7d", "2026-12-12T12:00:00Z"},
		{"+7d", "2026-12-26T12:00:00Z"},
		{"+36h", "2026-12-21T00:00:00Z"},
		{"2026-12-31", "2026-12-31T00:00:00Z"},
	} {
		if got := dryVar(t, e.run("", "snooze", "--id", "1", "--until", tc.in, "--dry-run"), "until"); got != tc.want {
			t.Errorf("--until %s sent %v, want %s", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"--7d", "+-7d", "-+7d", "+", "soon"} {
		if r := e.run("", "snooze", "--id", "1", "--until="+bad, "--dry-run"); r.code != commandspec.ExitUsage {
			t.Errorf("--until %s: exit %d, want %d", bad, r.code, commandspec.ExitUsage)
		}
	}
}

// A date kind sends the day: from a day, the day of a time, or an age.
// v0.1.2 had none, so a date scalar was a string and "nonsense" was sent.
func TestDateKind(t *testing.T) {
	t.Parallel()
	e := snoozeEnv(t)
	for _, tc := range []struct{ in, want string }{
		{"2026-01-02", "2026-01-02"},
		{"2026-01-02T23:00:00Z", "2026-01-02"},
		{"7d", "2026-12-12"},
		{"+1w", "2026-12-26"},
	} {
		if got := dryVar(t, e.run("", "notes", "--on", tc.in, "--dry-run"), "on"); got != tc.want {
			t.Errorf("--on %s sent %v, want %s", tc.in, got, tc.want)
		}
	}
	if r := e.run("", "notes", "--on", "nonsense", "--dry-run"); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "takes a date") {
		t.Errorf("--on nonsense: exit %d %s", r.code, r.stderr)
	}
}

// Help, describe and llms.txt name the forms a time or date flag takes.
// v0.1.2 showed "--until string (required)".
func TestTimeFormsAreDescribed(t *testing.T) {
	t.Parallel()
	e := snoozeEnv(t)
	const forms = "RFC 3339 or YYYY-MM-DD, or an age: 7d ago, +7d ahead"
	if r := e.run("", "snooze", "--help"); !strings.Contains(r.stdout, forms) {
		t.Errorf("help of a time flag does not name its forms:\n%s", r.stdout)
	}
	if r := e.run("", "describe", "--llms"); !strings.Contains(r.stdout, forms) || !strings.Contains(r.stdout, "YYYY-MM-DD, or an age") {
		t.Errorf("llms.txt does not name the forms:\n%s", r.stdout)
	}
	if r := e.run("", "describe", "snooze", "--json"); !strings.Contains(r.stdout, forms) {
		t.Errorf("describe --json does not name the forms:\n%s", r.stdout)
	}
}
