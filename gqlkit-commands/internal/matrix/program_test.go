package matrix

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// recipe is one command of a program.
type recipe struct {
	name string // one word
	from string // the root field
	hook func(*commandgen.Model, *commandspec.Command) error
}

// app is one generated package: a schema and what is made of it.
type app struct {
	name, sdl string
	flatten   int // InputObjects.Flatten; 0 is two levels, -1 none
	hook      func(*commandgen.Model) error
	recipes   []recipe
	// code is Go of the app beside the generated: the body of a function that
	// may set fields of the Code struct, before a run gives the rest.
	code string
}

// run is a command line for the player (testdata/player), which has the same
// fields.
type run struct {
	App, Command string
	Args         []string
	Stdin        string
	Values       map[string]json.RawMessage
	Ends         map[string]string
	Answers      []json.RawMessage
	Server       *server
	Mask         bool
}

// seen is what the player saw.
type seen struct {
	Exit     int
	Sent     []json.RawMessage
	Out, Err string
	Called   []string
	Panic    string
}

// fault is the message of the last line of stderr.
func (s seen) fault() string {
	lines := strings.Split(strings.TrimSpace(s.Err), "\n")
	var line struct{ Code, Message string }
	if json.Unmarshal([]byte(lines[len(lines)-1]), &line) != nil {
		return s.Err
	}
	return line.Message
}

func (r run) line() string {
	line := "acme " + r.Command
	for _, a := range r.Args {
		if a == "" || strings.ContainsAny(a, " {}[]\"|$*") {
			a = "'" + a + "'"
		}
		line += " " + a
	}
	if r.Stdin != "" {
		line = fmt.Sprintf("printf %%s %q | %s", r.Stdin, line)
	}
	return line
}

// program is some generated packages compiled into one binary.
type program struct{ dir, binary string }

const appPath = "internal/matrix/app"

// generate writes the package of an app, but for the commands in skip.
func (a app) generate(dir string, skip map[string]bool) error {
	schema := filepath.Join(dir, a.name+".graphql")
	if err := os.WriteFile(schema, []byte(a.sdl), 0o600); err != nil {
		return err
	}
	var names []string
	cfg := config(schema)
	if !strings.Contains(a.sdl, "scalar DateTime") {
		cfg.Scalars = nil
	}
	if a.flatten != 0 {
		cfg.InputObjects.Flatten = commandspec.Ptr(max(0, a.flatten))
	}
	res, err := commandgen.Build(cfg, commandgen.Hook(func(m *commandgen.Model) error {
		off := false
		m.Agents = commandspec.Agents{Describe: &off, RawAPI: &off, LlmsTxt: &off}
		first := append([]*commandspec.Command{}, m.Commands...)
		if a.hook != nil {
			if err := a.hook(m); err != nil {
				return err
			}
		}
		for _, r := range a.recipes {
			if skip[r.name] {
				continue
			}
			c, err := m.Copy(m.Field(r.from), r.name)
			if err != nil {
				return err
			}
			if err := r.hook(m, c); err != nil {
				return fmt.Errorf("%s: %w", r.name, err)
			}
			names = append(names, r.name)
		}
		for _, c := range first {
			m.Remove(c)
		}
		return nil
	}))
	if err != nil {
		return err
	}
	list := "package cmdlist\n\nimport (\n\t\"encoding/json\"\n\n\t\"github.com/spf13/cobra\"\n\tcommands \"github.com/ubgo/gqlkit/gqlkit-commands\"\n)\n\n" +
		"// List are the commands, by name.\nvar List = map[string]func(*commands.App, Code) *cobra.Command{\n"
	for _, n := range names {
		list += fmt.Sprintf("\t%q: %sCommand,\n", n, n)
	}
	res.Files["matrix_list.go"] = []byte(list + "}\n\n// Settings are the package's.\nvar Settings = settings\n\n// Wire is the app's own part of code.\nfunc Wire(code *Code) {\n" + a.code + "\n}\n\nvar _ json.RawMessage // for code\n")
	if err := os.MkdirAll(filepath.Join(dir, a.name), 0o700); err != nil {
		return err
	}
	for name, body := range res.Files {
		if err := os.WriteFile(filepath.Join(dir, a.name, name), body, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// compile generates and builds the apps. The files stand in this module by an
// overlay, so nothing is written into the source tree. A command that does not
// compile is reported to broken, and left out.
func compile(t *testing.T, apps []app, broken func(name, why string)) program {
	t.Helper()
	p := program{dir: t.TempDir()}
	p.binary = filepath.Join(p.dir, "player.exe")
	if err := os.WriteFile(filepath.Join(p.dir, fileName), []byte(fileText), 0o600); err != nil {
		t.Fatal(err)
	}
	skip := map[string]bool{}
	const attempts = 3
	for range attempts {
		for _, a := range apps {
			if err := a.generate(p.dir, skip); err != nil {
				t.Fatalf("%s: commands that generate alone do not together: %v", a.name, err)
			}
		}
		out, err := p.build(apps)
		if err == nil {
			return p
		}
		faults := p.faults(out)
		if len(faults) == 0 {
			t.Fatalf("go build: %v\n%s", err, out)
		}
		for name, why := range faults {
			skip[name] = true
			broken(name, why)
		}
	}
	t.Fatal("the generated packages still do not compile")
	return p
}

func (p program) build(apps []app) (string, error) {
	root, err := filepath.Abs("../..")
	if err != nil {
		return "", err
	}
	const module = "github.com/ubgo/gqlkit/gqlkit-commands/"
	main := "package main\n\nimport (\n\t\"" + module + appPath + "/player\"\n"
	table := ""
	replace := map[string]string{}
	for _, name := range []string{"player.go", "server.go"} {
		replace[filepath.Join(root, appPath, "player", name)] = filepath.Join(root, "internal/matrix/testdata/player", name)
	}
	for _, a := range apps {
		main += fmt.Sprintf("\t%s %q\n", a.name, module+appPath+"/"+a.name)
		table += fmt.Sprintf("\t\t%q: player.Of(%s.Settings, %s.List, %s.Wire),\n", a.name, a.name, a.name, a.name)
		files, err := os.ReadDir(filepath.Join(p.dir, a.name))
		if err != nil {
			return "", err
		}
		for _, f := range files {
			replace[filepath.Join(root, appPath, a.name, f.Name())] = filepath.Join(p.dir, a.name, f.Name())
		}
	}
	mainFile, overlay := filepath.Join(p.dir, "main.go"), filepath.Join(p.dir, "overlay.json")
	replace[filepath.Join(root, appPath, "main.go")] = mainFile
	body, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", err
	}
	if err := errors.Join(
		os.WriteFile(mainFile, []byte(main+")\n\nfunc main() {\n\tplayer.Main(map[string]player.App{\n"+table+"\t})\n}\n"), 0o600),
		os.WriteFile(overlay, body, 0o600),
	); err != nil {
		return "", err
	}
	// Two compilers at a time keep the memory down; -e shows every fault, and
	// nothing here needs optimised code.
	cmd := exec.Command("go", "build", "-p", "2", "-overlay", overlay, "-ldflags=-s -w", "-gcflags=./"+appPath+"/...=-e -N -l", "-o", p.binary, "./"+appPath)
	cmd.Dir, cmd.Env = root, append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

var compileFault = regexp.MustCompile(`(?m)(\w+)/(\w+_gen\.go):(\d+):\d+: (.*)$`)

// faults are the commands whose function holds an error of the compiler.
func (p program) faults(out string) map[string]string {
	found := map[string]string{}
	parsed := map[string]*ast.File{}
	files := token.NewFileSet()
	for _, m := range compileFault.FindAllStringSubmatch(out, -1) {
		file := filepath.Join(p.dir, m[1], m[2])
		if parsed[file] == nil {
			f, err := parser.ParseFile(files, file, nil, 0)
			if err != nil {
				continue
			}
			parsed[file] = f
		}
		line, _ := strconv.Atoi(m[3])
		for _, d := range parsed[file].Decls {
			f, ok := d.(*ast.FuncDecl)
			if ok && files.Position(f.Pos()).Line <= line && line <= files.Position(f.End()).Line {
				if name := strings.TrimSuffix(f.Name.Name, "Command"); found[name] == "" {
					found[name] = m[4]
				}
			}
		}
	}
	return found
}

// job is a command line and who looks at what it did.
type job struct {
	run  run
	look func(seen)
}

// play runs the jobs in order. The player is started anew now and then:
// cobra keeps every flag with a completion for as long as a program lives,
// and one process for all would need gigabytes.
func (p program) play(t *testing.T, jobs iter.Seq[job]) (played int) {
	t.Helper()
	const most = 8000
	next, stop := iter.Pull(jobs)
	defer stop()
	for more := true; more; {
		var some []job
		for len(some) < most {
			var j job
			if j, more = next(); !more {
				break
			}
			some = append(some, j)
		}
		p.start(t, some)
		played += len(some)
	}
	return played
}

func (p program) start(t *testing.T, jobs []job) {
	t.Helper()
	var in, out, errs bytes.Buffer
	e := json.NewEncoder(&in)
	for _, j := range jobs {
		if err := e.Encode(j.run); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(p.binary)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = p.dir, &in, &out, &errs
	if err := cmd.Run(); err != nil {
		t.Fatalf("the player: %v\n%s", err, errs.String())
	}
	d := json.NewDecoder(&out)
	for _, j := range jobs {
		var s seen
		if err := d.Decode(&s); err != nil {
			t.Fatalf("%s: the player says nothing: %v", j.run.line(), err)
		}
		j.look(s)
	}
}
