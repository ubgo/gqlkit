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

// Help, describe and llms.txt name the forms a time or date flag takes:
// that a bare day on a time flag is UTC midnight, that a date flag takes
// a full time too (its day), and the age units (B18). v0.1.2 showed
// "--until string (required)".
func TestTimeFormsAreDescribed(t *testing.T) {
	t.Parallel()
	e := snoozeEnv(t)
	const forms = "RFC 3339, or YYYY-MM-DD (UTC midnight), or an age: 7d (a week ago), +7d (a week ahead), units s, m, h, d, w"
	const dateForms = "YYYY-MM-DD, or RFC 3339 (its day), or an age: 7d (a week ago), +7d (a week ahead), units s, m, h, d, w"
	if r := e.run("", "snooze", "--help"); !strings.Contains(r.stdout, forms) {
		t.Errorf("help of a time flag does not name its forms:\n%s", r.stdout)
	}
	if r := e.run("", "notes", "--help"); !strings.Contains(r.stdout, dateForms) {
		t.Errorf("help of a date flag does not name its forms:\n%s", r.stdout)
	}
	if r := e.run("", "describe", "--llms"); !strings.Contains(r.stdout, forms) || !strings.Contains(r.stdout, dateForms) {
		t.Errorf("llms.txt does not name the forms:\n%s", r.stdout)
	}
	if r := e.run("", "describe", "snooze", "--json"); !strings.Contains(r.stdout, forms) {
		t.Errorf("describe --json does not name the forms:\n%s", r.stdout)
	}
}

// TestTimeFormsAsDocumented (B18): every form the guide and help name is
// taken and sent as they say, and the forms they rule out are refused
// with exit 2 naming the forms. The clock is 2026-12-19 12:00 UTC.
func TestTimeFormsAsDocumented(t *testing.T) {
	t.Parallel()
	e := snoozeEnv(t)
	for _, tc := range []struct{ flag, in, want string }{
		{"until", "24h", "2026-12-18T12:00:00Z"},
		{"until", "30m", "2026-12-19T11:30:00Z"},
		{"until", "90s", "2026-12-19T11:58:30Z"},
		{"until", "1h30m", "2026-12-19T10:30:00Z"},
		{"until", "2w", "2026-12-05T12:00:00Z"},
		{"until", "1.5d", "2026-12-18T00:00:00Z"},
		{"until", "0d", "2026-12-19T12:00:00Z"},
		{"until", "+1h30m", "2026-12-19T13:30:00Z"},
		{"until", "2026-12-01", "2026-12-01T00:00:00Z"},
		{"until", "2026-12-01T23:30:00-05:00", "2026-12-01T23:30:00-05:00"},
		{"on", "2026-12-01T23:30:00-05:00", "2026-12-01"},
		{"on", "2026-12-02T01:00:00+09:00", "2026-12-02"},
		{"on", "+36h", "2026-12-21"},
	} {
		args := []string{"notes", "--on", tc.in, "--dry-run"}
		if tc.flag == "until" {
			args = []string{"snooze", "--id", "1", "--until", tc.in, "--dry-run"}
		}
		if got := dryVar(t, e.run("", args...), tc.flag); got != tc.want {
			t.Errorf("--%s %s sent %v, want %s", tc.flag, tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"1y", "7D", " 7d", "1w2d", "7", "2026-12-01T10:00:00", "2026-12-01 10:00"} {
		r := e.run("", "snooze", "--id", "1", "--until", bad, "--dry-run")
		if r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "units s, m, h, d, w") {
			t.Errorf("--until %q: exit %d, want %d naming the forms: %s", bad, r.code, commandspec.ExitUsage, r.stderr)
		}
	}
}
