package harness

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

var update = flag.Bool("update", false, "rewrite the transcripts")

// Play replays the scenarios of one app's folder. Its test calls it once,
// with all of them: a transcript in the folder that belongs to none fails.
func Play(t *testing.T, scenarios ...*Scenario) {
	t.Helper()
	seen, lists := map[string]bool{}, map[string]bool{}
	for _, sc := range scenarios {
		file := sc.Name + ".golden"
		if seen[file] {
			t.Fatalf("two scenarios named %s", sc.Name)
		}
		seen[file] = true
		dir := sc.List.Filled().Output
		sc.swept, lists[dir] = lists[dir], true
		t.Run(sc.Name, func(t *testing.T) {
			t.Parallel()
			sc.play(t)
		})
	}
	t.Run("help", func(t *testing.T) { playHelp(t, scenarios) })
	files, err := filepath.Glob("*.golden")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f != helpFile && !seen[f] {
			t.Errorf("%s belongs to no scenario", f)
		}
	}
}

// player runs the steps of one scenario.
type player struct {
	t   *testing.T
	sc  *Scenario
	srv *server
	tx  *transcript
}

func (sc *Scenario) play(t *testing.T) {
	tmp := t.TempDir()
	res := sc.List.fresh(t)
	p := sc.player(t, res.Model.Schema)
	p.tx.f("# Scenario %s: rewritten by go test -update; review every change.\n\n", sc.Name)
	p.tx.f("## generator summary\n%s\n", indent(res.Summary.Text()))
	for _, x := range sc.Probes {
		p.probe(x, tmp)
	}
	p.steps(tmp)
	if sc.Complete {
		for _, name := range sc.untold(res.Model.Commands) {
			t.Errorf("no step says what `%s %s` must do", sc.App, name)
		}
	}
	compare(t, sc.Name+".golden", p.tx.String())
	if !sc.swept {
		t.Run("sweep", func(t *testing.T) { sc.sweep(t, res) })
	}
}

// untold are the commands no line with an expectation runs.
func (sc *Scenario) untold(all []*commandspec.Command) []string {
	var out []string
	for _, c := range all {
		runs := func(line string, expects int) bool { return expects > 0 && strings.HasPrefix(line+" ", c.Name+" ") }
		if !slices.ContainsFunc(sc.Steps, func(st Step) bool {
			return runs(st.line, len(st.expects)) || slices.ContainsFunc(st.over, func(v Step) bool {
				return runs(strings.TrimSpace(st.line+" "+v.line), len(st.expects)+len(v.expects))
			})
		}) {
			out = append(out, c.Name)
		}
	}
	return out
}

// sweep types every flag of the scenario's list (Sweep).
func (sc *Scenario) sweep(t *testing.T, res *commandgen.Result) {
	s := &Sweep{
		Schema: res.Model.Schema, Kinds: sc.List.Config.Scalars, RootFlags: res.Model.RootFlags, Unswept: sc.Unswept, Allowed: sc.Allowed,
		Resolvers: []func(c *Call) any{MadeUp(res.Model.Schema, sc.List.Config.Scalars), sc.Resolve},
	}
	for _, c := range res.Model.Commands {
		if c.Output != nil {
			for name, f := range c.Output.Define {
				if f.Kind == commandspec.FormatGo {
					s.GoFormats = append(s.GoFormats, name)
				}
			}
		}
	}
	s.Run = func(t *testing.T, resolve func(c *Call) any) func([]string, string) (Result, []Request) {
		one := *sc
		one.Resolve, one.Bend = resolve, nil
		p, work := one.player(t, s.Schema), t.TempDir()
		return func(args []string, stdin string) (Result, []Request) {
			return p.run(&one, 0, Step{args: args, stdin: stdin, tty: "out"}, "", work)
		}
	}
	s.Test(t)
}

func (sc *Scenario) player(t *testing.T, schema *ast.Schema) *player {
	srv := newServer(schema, sc.Resolve, sc.Bend)
	t.Cleanup(srv.srv.Close)
	return &player{t: t, sc: sc, srv: srv, tx: &transcript{sc: sc, url: srv.srv.URL}}
}

// probe runs the generator with one deliberate mistake.
func (p *player) probe(x Probe, tmp string) {
	cfg := p.sc.List.Filled()
	if x.Change != nil {
		x.Change(&cfg)
	}
	opts := x.Opts
	if !x.Alone {
		opts = append(slices.Clone(p.sc.List.Opts), x.Opts...)
	}
	res, err := commandgen.Build(cfg, opts...)
	if x.Builds && err != nil {
		p.t.Errorf("probe %s: %v", x.Note, err)
	}
	if x.Fails != "" && (err == nil || !strings.Contains(err.Error(), x.Fails)) {
		p.t.Errorf("probe %s: want a failure that says %q, got %v", x.Note, x.Fails, err)
	}
	got := "built"
	switch {
	case x.Report != nil:
		got = x.Report(res, err)
	case err != nil:
		got = "error: " + err.Error()
	}
	for _, want := range x.Reports {
		if !strings.Contains(got, want) {
			p.t.Errorf("probe %s: want %q in the outcome, got %s", x.Note, want, got)
		}
	}
	p.tx.f("## probe %s\n%s\n", x.Note, indent(strings.ReplaceAll(got, tmp, "«tmp»")))
}

func (p *player) steps(tmp string) {
	for i, st := range p.sc.Steps {
		work := filepath.Join(tmp, "run"+strconv.Itoa(i+1))
		if err := p.sc.prepare(st, work); err != nil {
			p.t.Fatal(err)
		}
		if len(st.over) == 0 {
			r, log := p.checked(i, st, work)
			p.tx.step(st, r, log, work)
			continue
		}
		p.tx.head(st)
		for _, v := range st.over {
			r, log := p.checked(i, st.variant(v), work)
			p.tx.variant(v, r, log, work)
		}
		p.tx.f("\n")
	}
}

// prepare writes a step's files into its folder.
func (sc *Scenario) prepare(st Step, work string) error {
	if err := os.MkdirAll(work, 0o700); err != nil {
		return err
	}
	for name, content := range st.files {
		if err := os.WriteFile(filepath.Join(work, name), []byte(sc.fill(content, work)), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// checked runs a step and checks it: the secrets, what the report expects,
// its dry run, and every other shape of the secrets.
func (p *player) checked(i int, st Step, work string) (Result, []Request) {
	p.t.Helper()
	where := fmt.Sprintf("step %d (%s) `%s %s`%s", i+1, st.note, p.sc.App, shorten(st.line), modeNote(st.mode))
	r, log := p.run(p.sc, i, st, "", work)
	for _, x := range p.sc.problems(st, r, log, work) {
		p.t.Errorf("%s: %s", where, x)
	}
	if st.likeDry && len(log) > 0 {
		dry := st
		dry.line += " --dry-run"
		dr, dlog := p.run(p.sc, i, dry, "", work)
		if !dryAsSent(dr, dlog, log[0]) {
			p.t.Errorf("%s: the dry run shows %s, the server got %s", where, dr.Stdout, log[0].Vars)
		}
	}
	if !st.shaped {
		return r, log
	}
	for _, name := range slices.Sorted(maps.Keys(p.sc.Shapes)) {
		shape := p.sc.Shapes[name]
		other := p.sc.shaped(shape)
		or, olog := p.run(other, i, st, shape, work)
		for _, x := range other.leaks(st, or, olog) {
			p.t.Errorf("%s, secrets of the shape %s: %s", where, name, x)
		}
		if or.Code != r.Code {
			p.t.Errorf("%s: exit %d with secrets of the shape %s, %d otherwise: %s", where, or.Code, name, r.Code, or.Stderr)
		}
	}
	return r, log
}

// problems are what is wrong with a run, apart from its transcript.
func (sc *Scenario) problems(st Step, r Result, log []Request, work string) []string {
	out := sc.leaks(st, r, log)
	if finding.MatchString(st.note) && len(st.expects) == 0 {
		out = append(out, "a finding's line needs an expectation beside its transcript")
	}
	for _, e := range st.expects {
		if err := e(r, log, func(s string) string { return sc.fill(s, work) }); err != nil {
			out = append(out, "expected by the report: "+err.Error())
		}
	}
	return out
}

// dryAsSent tells whether a dry run sent nothing and shows the variables the
// server got.
func dryAsSent(dry Result, log []Request, sent Request) bool {
	var plan struct{ Variables json.RawMessage }
	_ = json.Unmarshal([]byte(dry.Stdout), &plan)
	want := sent.Vars
	if want == "null" {
		// A request without variables leaves them out; its dry run shows {}.
		want = "{}"
	}
	return len(log) == 0 && sameJSON(string(plan.Variables), want)
}

// compare compares a transcript with the kept one, or keeps it.
func compare(t *testing.T, file, got string) {
	t.Helper()
	got = sameOnEveryGo(got)
	if *update {
		if err := os.WriteFile(file, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if diff := firstDiff(sameOnEveryGo(string(want)), got); diff != "" {
		t.Errorf("%s is not what the run did (go test -update, then review):\n%s", file, diff)
	}
}

// firstDiff shows the first line two texts differ in, under the step it
// belongs to.
func firstDiff(want, got string) string {
	if want == got {
		return ""
	}
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	at := func(lines []string, i int) string {
		if i < len(lines) {
			return lines[i]
		}
		return "(end)"
	}
	head := ""
	for i := 0; ; i++ {
		if at(w, i) != at(g, i) {
			return fmt.Sprintf("line %d, in %s\n- %s\n+ %s", i+1, head, at(w, i), at(g, i))
		}
		if strings.HasPrefix(at(w, i), "## ") {
			head = at(w, i)
		}
	}
}
