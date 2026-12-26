package commands_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/confirm/confirmrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/dryrun/dryrunrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/paging/pagingrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/secret/secretrun"
	"github.com/ubgo/gqlkit/gqlkit-commands/contrib/table/tablerun"
	"github.com/ubgo/gqlkit/gqlkit/pkg/graphqlclient"
)

// How a command behaves for the person who types it, whatever the server is.

// program runs one command with flags against a server that is not there.
func program(flags func(cmd *cobra.Command), run func(app *commands.App, cmd *cobra.Command) error, args ...string) (code int, out, errOut string) {
	var o, e strings.Builder
	app := &commands.App{Stdout: &o, Stderr: &e, Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient("http://127.0.0.1:1"), nil
	}}
	root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "a"}
	flags(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error { return run(app, cmd) }
	commands.Add(root, "g a", cmd)
	code = app.Run(root, args)
	return code, o.String(), e.String()
}

func nothing(*cobra.Command) {}

func panics(f func()) (yes bool) {
	defer func() { yes = recover() != nil }()
	f()
	return false
}

// TestRootFlag: a flag that the root gives every command is never one
// of a command's own.
func TestRootFlag(t *testing.T) {
	program := func(before func(root *cobra.Command)) func() {
		return func() {
			root := &cobra.Command{Use: "x"}
			before(root)
			cmd := &cobra.Command{Use: "sink", RunE: func(*cobra.Command, []string) error { return nil }}
			cmd.Flags().String("user", "", "")
			commands.Add(root, "boats sink", cmd)
			app := &commands.App{}
			app.Run(root, []string{"boats", "sink"})
		}
	}
	if !panics(program(func(root *cobra.Command) { root.PersistentFlags().String("user", "", "") })) {
		t.Error("the two flags are confused")
	}
	if panics(program(func(root *cobra.Command) { root.PersistentFlags().String("host", "", "") })) {
		t.Error("a flag of another name is refused")
	}
}

// TestJSONFlagTwice: two packages with the table extension share one
// --json; the program's own is a mistake that is named.
func TestJSONFlagTwice(t *testing.T) {
	root := &cobra.Command{Use: "x"}
	if panics(func() { tablerun.JSONFlag(root); tablerun.JSONFlag(root) }) {
		t.Error("two packages")
	}
	own := &cobra.Command{Use: "x"}
	own.PersistentFlags().Bool("json", false, "mine")
	func() {
		defer func() {
			if r := fmt.Sprint(recover()); !strings.Contains(r, "table extension") {
				t.Error(r)
			}
		}()
		tablerun.JSONFlag(own)
	}()
}

// TestNumbers: a number is what JSON calls one, and the error says how to
// write it.
func TestNumbers(t *testing.T) {
	try := func(add func(cmd *cobra.Command) func() any, value string) (int, string, any) {
		root := &cobra.Command{Use: "x"}
		var got any
		cmd := &cobra.Command{Use: "a"}
		read := add(cmd)
		cmd.RunE = func(*cobra.Command, []string) error { got = read(); return nil }
		root.AddCommand(cmd)
		var errOut strings.Builder
		code := (&commands.App{Stderr: &errOut}).Run(root, []string{"a", "--n=" + value})
		return code, errOut.String(), got
	}
	float := func(cmd *cobra.Command) func() any {
		v := commands.Value[float64](cmd.Flags(), "n", "")
		return func() any { return *v }
	}
	whole := func(cmd *cobra.Command) func() any {
		v := commands.Value[int32](cmd.Flags(), "n", "")
		return func() any { return *v }
	}
	flags := func(cmd *cobra.Command) func() any {
		v := commands.Values[bool](cmd.Flags(), "n", "")
		return func() any { return fmt.Sprint(*v) }
	}
	for _, c := range []struct {
		add   func(cmd *cobra.Command) func() any
		value string
		want  any    // the value, or
		says  string // a part of the error
	}{
		{float, "0", 0.0, ""}, {float, "0e-400", 0.0, ""}, {float, "-0.5", -0.5, ""}, {float, "1e-300", 1e-300, ""},
		{float, "1e400", nil, "float64"}, {float, ".5", nil, "0.5"}, {float, "+5", nil, "0.5"}, {float, "x", nil, "0.5"}, {float, "NaN", nil, "0.5"}, {float, "null", nil, "0.5"},
		{whole, "-3", int32(-3), ""}, {whole, "1.5", nil, "whole"}, {whole, "3000000000", nil, "int32"}, {whole, "010", nil, "whole"}, {whole, " null ", nil, "whole"},
		{flags, "true,false", "[true false]", ""}, {flags, "T", nil, "true or false"}, {flags, "1", nil, "true or false"},
	} {
		code, says, got := try(c.add, c.value)
		if c.want != nil && (code != 0 || got != c.want) || c.want == nil && (code != 2 || !strings.Contains(says, c.says)) {
			t.Errorf("%s: exit %d, %v, %s", c.value, code, got, says)
		}
	}
}

// TestExitCodeOf: the map holds for every code of the library but
// declined, and an exit code given in the program's Go wins.
func TestExitCodeOf(t *testing.T) {
	for _, code := range []string{commands.CodeError, commands.CodeUnavailable, commands.CodeUsage, "own"} {
		run := func(exits map[string]int, exit int) int {
			root := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return commands.Exit(exit, code, "m") }}
			return (&commands.App{Stderr: &strings.Builder{}, ExitCodes: exits}).Run(root, []string{})
		}
		if got := run(map[string]int{code: 7}, 0); got != 7 {
			t.Errorf("%s: %d", code, got)
		}
		if got := run(map[string]int{code: 7}, 4); got != 4 {
			t.Errorf("%s with an exit code of its own: %d", code, got)
		}
	}
}

// TestRedirects: the redirect is what the error names, whatever is at
// the new address.
func TestRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/down":
			http.Redirect(w, r, "http://127.0.0.1:1/login?token=SECRET", http.StatusFound)
		case "/self":
			http.Redirect(w, r, "/self", http.StatusSeeOther)
		case "/chain":
			http.Redirect(w, r, "/first", http.StatusMovedPermanently)
		case "/first":
			http.Redirect(w, r, "/second", http.StatusFound)
		case "/kept":
			http.Redirect(w, r, "/down", http.StatusTemporaryRedirect)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusPermanentRedirect)
		}
	}))
	defer srv.Close()
	for path, want := range map[string]string{"/down": "127.0.0.1:1/login", "/self": "/self", "/chain": "/first", "/kept": "127.0.0.1:1/login"} {
		for _, client := range []*http.Client{nil, {Timeout: time.Second}} {
			app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
				if client != nil {
					return graphqlclient.NewClient(srv.URL+path, graphqlclient.WithHTTPClient(client)), nil
				}
				return graphqlclient.NewClient(srv.URL + path), nil
			}}
			if _, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }"}); err == nil || !strings.Contains(err.Error(), "redirect") || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("%s: %v", path, err)
			}
		}
	}
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient(srv.URL + "/loop"), nil
	}}
	if _, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }"}); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Errorf("/loop: %v", err)
	}
}

// TestSpaceBesideNumber: JSON allows a space beside a number, so every kind of
// number does, alone and in a list.
func TestSpaceBesideNumber(t *testing.T) {
	for _, line := range []string{"1.5, 2.5", " 1.5,2.5 ", "1.5,\t2.5"} {
		var list *[]float64
		var small *[]float32
		code, _, errOut := program(func(cmd *cobra.Command) {
			list, small = commands.Values[float64](cmd.Flags(), "n", ""), commands.Values[float32](cmd.Flags(), "m", "")
		}, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+line, "--m="+line)
		if want := "[1.5 2.5]"; code != 0 || fmt.Sprint(*list) != want || fmt.Sprint(*small) != want {
			t.Errorf("%q: exit %d %v %v %s", line, code, *list, *small, errOut)
		}
	}
	for _, one := range []string{" 5", "5 ", "\t5", "5\n"} {
		var v *float64
		if code, _, errOut := program(func(cmd *cobra.Command) { v = commands.Value[float64](cmd.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+one); code != 0 || *v != 5 {
			t.Errorf("%q: exit %d %v %s", one, code, *v, errOut)
		}
	}
}

// TestShortFlagTwice: a short flag of the root's and one of a command's end
// the program when it starts, and both are named.
func TestShortFlagTwice(t *testing.T) {
	for _, short := range []string{"o", "y"} {
		func() {
			defer func() {
				if r := fmt.Sprint(recover()); !strings.Contains(r, "--org") || !strings.Contains(r, "-"+short) || !strings.Contains(r, "--mine") || !strings.Contains(r, "boats sink") {
					t.Errorf("-%s: %s", short, r)
				}
			}()
			root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "sink"}
			root.PersistentFlags().StringP("org", short, "", "")
			cmd.Flags().BoolP("mine", short, false, "")
			commands.Add(root, "boats sink", cmd)
		}()
	}
}

// TestAskedUnseen: a question and a hidden prompt are written to stderr; when
// that goes to a file nobody sees them, so nobody is asked.
func TestAskedUnseen(t *testing.T) {
	var errOut strings.Builder
	in := strings.NewReader("y\n")
	app := &commands.App{Stdin: in, Stderr: &errOut, IsTerminal: func(stream any) bool { return stream == any(in) }}
	var e *commands.Error
	if err := confirmrun.Ask(app, &cobra.Command{Use: "x"}, "Sink it?", nil); !errors.As(err, &e) || e.Code != confirmrun.CodeRequired {
		t.Error(err)
	}
	{
		if _, err := secretrun.Read(app, "key"); !errors.As(err, &e) || e.Code != commands.CodeUsage || !strings.Contains(e.Message, "stderr") || !strings.Contains(e.Message, "pipe") {
			t.Error(err)
		}
	}
	if errOut.Len() > 0 || in.Len() != 2 {
		t.Errorf("asked: %q", errOut.String())
	}
}

// TestQuestionValues: the question shows a value as it is sent.
func TestQuestionValues(t *testing.T) {
	for _, c := range []struct {
		v    any
		want string
	}{
		{"p1", "p1"}, {"two words", "two words"}, {"", `""`}, {" ", `" "`}, {"p1 ", `"p1 "`}, {7, "7"}, {true, "true"}, {nil, "null"},
		{[]string{"b1 b2"}, `["b1 b2"]`}, {[]string{"b1", "b2"}, `["b1","b2"]`}, {[]string{""}, `[""]`}, {[]int{1, 2}, "[1,2]"},
		{json.RawMessage("{\"limit\": 1}\n"), `{"limit":1}`}, {json.RawMessage("[\"a\u202eb\"]"), `["a\u202eb"]`}, {map[string]any{"a": "<\r>"}, `{"a":"<\r>"}`},
	} {
		if got := confirmrun.Fill("{v}", map[string]any{"v": c.v}); got != c.want {
			t.Errorf("%#v: %s, want %s", c.v, got, c.want)
		}
	}
}

// TestTableWidth: columns line up on the screen: a wide letter takes two
// places, an accent of its own none.
func TestTableWidth(t *testing.T) {
	var out strings.Builder
	rows := `[{"a":"한글","b":"1"},{"a":"abcd","b":"2"},{"a":"e\u0301e\u0301","b":"3"},{"a":"\ud83d\udc68\u200d\ud83d\udcbb","b":"4"},{"a":null,"b":"5"}]`
	if err := tablerun.Table(&commands.App{Stdout: &out}, []byte(rows), "A=a", "B=b"); err != nil {
		t.Fatal(err)
	}
	if want := "A     B\n한글  1\nabcd  2\néé    3\n👨‍💻    4\n      5\n"; out.String() != want {
		t.Errorf("%s\nwant\n%s", out.String(), want)
	}
}

// TestRootFlagAdvice: what the panic advises can be done for an extension's
// flag too.
func TestRootFlagAdvice(t *testing.T) {
	defer func() {
		if r := fmt.Sprint(recover()); !strings.Contains(r, "the root's") || !strings.Contains(r, "--yes") {
			t.Error(r)
		}
	}()
	root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "sink"}
	root.PersistentFlags().Bool("yes", false, "")
	cmd.Flags().Bool("yes", false, "")
	commands.Add(root, "boats sink", cmd)
}

// TestNotUTF8First: text of other bytes is wrong use, refused as the flag is
// read, before a question or a prompt, and by the flag's name.
func TestNotUTF8First(t *testing.T) {
	for _, add := range []func(c *cobra.Command){func(c *cobra.Command) { commands.Value[string](c.Flags(), "bed", "") }, func(c *cobra.Command) { commands.Values[string](c.Flags(), "bed", "") }} {
		code, _, errOut := program(add, func(*commands.App, *cobra.Command) error { t.Error("it ran"); return nil }, "g", "a", "--bed=a\xff")
		if code != 2 || !strings.Contains(errOut, "--bed") || !strings.Contains(errOut, "UTF-8") {
			t.Errorf("exit %d %s", code, errOut)
		}
	}
	in := strings.NewReader("p\xe4ss")
	if _, err := secretrun.Read(&commands.App{Stdin: in, IsTerminal: func(any) bool { return false }}, "pin"); err == nil || !strings.Contains(err.Error(), "UTF-8") || strings.Contains(err.Error(), "ss ") {
		t.Error(err)
	}
}

// TestUpgrade: a 101 is no answer, and nobody waits for more of it.
func TestUpgrade(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		if conn, err := l.Accept(); err == nil {
			_, _ = conn.Read(make([]byte, 4096))
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n")
			time.Sleep(3 * time.Second)
			_ = conn.Close()
		}
	}()
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
		return graphqlclient.NewClient("http://"+l.Addr().String(), graphqlclient.WithHTTPClient(&http.Client{Timeout: 200 * time.Millisecond})), nil
	}}
	start := time.Now()
	_, err = app.Send(&cobra.Command{}, commands.Request{Document: "{ a }"})
	var e *commands.Error
	if !errors.As(err, &e) || e.Code != "http_101" || time.Since(start) > 2*time.Second {
		t.Errorf("%v after %s", err, time.Since(start))
	}
}

// TestKindsInHelp: the help says that a flag takes several values, and calls
// every whole number by one word.
func TestKindsInHelp(t *testing.T) {
	_, out, _ := program(func(c *cobra.Command) {
		commands.Values[string](c.Flags(), "texts", "")
		commands.Values[int](c.Flags(), "counts", "")
		commands.Values[float64](c.Flags(), "depths", "")
		commands.Values[bool](c.Flags(), "marks", "")
		commands.Value[uint8](c.Flags(), "small", "")
		commands.Value[int64](c.Flags(), "large", "")
	}, nil, "g", "a", "--help")
	for _, want := range []string{"--texts string,...", "--counts int,...", "--depths float,...", "--marks bool,...", "--small int ", "--large int "} {
		if !strings.Contains(out, want) {
			t.Errorf("%s in\n%s", want, out)
		}
	}
}

// TestOddErrors: whatever the errors are, the exit code is that of the first
// one's code, and the body is there whole.
func TestOddErrors(t *testing.T) {
	for errs, code := range map[string]string{
		`{"message":"m1","extensions":{"code":"not_found"}},7`: "not_found", `"boom"`: "error", `7`: "error", `{"message":7}`: "error",
		`{"message":{"en":"m"}}`: "error", `null`: "error", `{}`: "error", `{"extensions":{"code":7}}`: "error",
		`{"message":"m","extensions":[]}`: "error", `{"message":"m","extensions":"x"}`: "error", `{"message":"m","locations":"x","path":7,"extensions":{"code":"own"}}`: "own",
	} {
		body := `{"errors":[` + errs + `]}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }"})
		srv.Close()
		var e *commands.Error
		if !errors.As(err, &e) || e.Code != code || string(e.Body) != body {
			t.Errorf("%s: %+v", errs, err)
		}
	}
}

// TestCobraErrors: what cobra refuses is exit 2, in cobra's own words, and
// nothing runs.
func TestCobraErrors(t *testing.T) {
	for line, want := range map[string]string{
		"nope": `unknown command "nope" for "x"`, "g a nope": `unknown command "nope" for "x g a"`, "g a --nope": "unknown flag: --nope", "g a --n": "flag needs an argument: --n",
		"g a --n=x": `invalid argument "x" for "--n" flag: write a whole number`,
	} {
		code, out, errOut := program(func(c *cobra.Command) { c.Args = cobra.NoArgs; commands.Value[int](c.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { t.Error("it ran"); return nil }, strings.Fields(line)...)
		var e commands.Error
		if err := json.Unmarshal([]byte(errOut), &e); err != nil || code != 2 || out != "" || e.Code != commands.CodeUsage || !strings.HasPrefix(e.Message, want) {
			t.Errorf("%s: exit %d %s", line, code, errOut)
		}
	}
	if code, out, _ := program(nothing, nil, "g"); code != 0 || !strings.Contains(out, "Available Commands") {
		t.Errorf("a group alone: exit %d %s", code, out)
	}
	ran := false
	(&commands.App{Stdout: io.Discard, Stderr: io.Discard}).Run(&cobra.Command{Use: "x", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error { ran = true; return nil }}, nil)
	if !ran {
		t.Error("Run(root, nil) read the arguments of the test")
	}
	// An error of the project's own before a command starts keeps its code.
	root := &cobra.Command{Use: "x", PersistentPreRunE: func(*cobra.Command, []string) error { return commands.Exit(4, "own", "m") }, RunE: func(*cobra.Command, []string) error { return nil }}
	if code := (&commands.App{Stderr: io.Discard}).Run(root, nil); code != 4 {
		t.Errorf("PersistentPreRunE: exit %d", code)
	}
}

// TestLists: every value of a list arrives as it was typed, or the list is
// refused.
func TestLists(t *testing.T) {
	for given, want := range map[string]string{
		"a,b": `["a","b"]`, "": `[]`, ",": `["",""]`, "a,,b": `["a","","b"]`, "a,": `["a",""]`, `""`: `[""]`, `"",""`: `["",""]`, "a, b ": `["a"," b "]`,
		`"a,b",c`: `["a,b","c"]`, `"say ""hi""",c`: `["say \"hi\"","c"]`, `a"b,c`: `["a\"b","c"]`, `""""`: `["\""]`,
		"a\nb,c": `["a\nb","c"]`, "\"a\r\nb\",c\r": `["a\r\nb","c\r"]`, "a\n": `["a\n"]`,
		`"a`: "", `"a"b`: "", `"a" ,b`: "", `a,"b`: "",
	} {
		var v *[]string
		code, _, errOut := program(func(c *cobra.Command) { v = commands.Values[string](c.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n="+given)
		if got, _ := commands.JSON(*v); want != "" && (code != 0 || string(got) != want) || want == "" && (code != 2 || !strings.Contains(errOut, `\"say \"\"hi\"\"\"`) && !strings.Contains(errOut, `say \"\"hi`)) {
			t.Errorf("%q: exit %d %s %s", given, code, got, errOut)
		}
	}
	var v *[]int
	if code, _, _ := program(func(c *cobra.Command) { v = commands.Values[int](c.Flags(), "n", "") }, func(*commands.App, *cobra.Command) error { return nil }, "g", "a", "--n=1,2", "--n", "3"); code != 0 || fmt.Sprint(*v) != "[1 2 3]" {
		t.Errorf("given twice: exit %d %v", code, *v)
	}
}

// TestJSONFlags: JSON is sent as it was typed, and what is none is refused.
func TestJSONFlags(t *testing.T) {
	file := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(file, []byte("{\"a\": 1.50}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &commands.App{Stdin: strings.NewReader("[1]")}
	for value, want := range map[string]string{`{"a":1e400}`: `{"a":1e400}`, "null": "null", "@" + file: "{\"a\": 1.50}\n", "@/dev/stdin": "[1]"} {
		if got, err := app.ReadJSON("in-json", value); err != nil || string(got) != want {
			t.Errorf("%q: %q %v", value, got, err)
		}
	}
	latin := filepath.Join(t.TempDir(), "latin.json")
	if err := os.WriteFile(latin, []byte("{\"a\":\"caf\xe9\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"@" + latin, "", " ", `{"a":`, "{a}", "[1] [2]", "@", "@/no/file", "@/dev/stdin"} { // read above
		if _, err := app.ReadJSON("in-json", value); err == nil || !strings.HasPrefix(err.Error(), "--in-json") {
			t.Errorf("%q: %v", value, err)
		}
	}
}

// TestNoAnswer: what the network says, with the host and nothing else of the
// address, which may hold a password or a token.
func TestNoAnswer(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			_, _ = io.Copy(io.Discard, r.Body)
			<-stop
		}
		c, _, _ := w.(http.Hijacker).Hijack()
		_ = c.Close()
	}))
	defer srv.Close()
	defer close(stop)
	host := strings.TrimPrefix(srv.URL, "http://")
	for address, want := range map[string]string{
		srv.URL + "/slow?token=SECRET": host + ": ", srv.URL + "/SECRET": host + ": ", "http://ann:SECRET@127.0.0.1:1/SECRET?a=SECRET#SECRET": "127.0.0.1:1: ", "http://nowhere.invalid": "nowhere.invalid: ",
		"": "unsupported protocol scheme", "ftp://SECRET@h/SECRET": "h: unsupported protocol scheme", "http://ann:SECRET/x@h": "the server's address is no URL", "http://h\x7f/SECRET": "the server's address is no URL",
	} {
		app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) {
			return graphqlclient.NewClient(address, graphqlclient.WithHTTPClient(&http.Client{Timeout: 200 * time.Millisecond})), nil
		}}
		_, err := app.Send(&cobra.Command{}, commands.Request{Document: "{ a }"})
		var e *commands.Error
		if !errors.As(err, &e) || e.Code != commands.CodeUnavailable || !strings.HasPrefix(e.Message, want) || strings.Contains(e.Message, "SECRET") {
			t.Errorf("%q: %v", address, err)
		}
	}
	app := &commands.App{Client: func(*cobra.Command) (*graphqlclient.Client, error) { return graphqlclient.NewClient(srv.URL), nil }}
	var e *commands.Error
	if _, err := app.Send(&cobra.Command{}, commands.Request{Variables: map[string]any{"f": func() {}}}); !errors.As(err, &e) || e.Code != commands.CodeUsage {
		t.Errorf("variables that are no JSON: %v", err)
	}
	for _, value := range []any{math.NaN(), []float64{math.Inf(1)}, json.RawMessage("{"), json.Number("x"), func() {}} {
		r := commands.Request{Variables: map[string]any{"f": value}}
		_, sent := app.Send(&cobra.Command{}, r)
		for way, err := range map[string]error{"sent": sent, "--dry-run": dryrunrun.Print(app, r), "--all": pagingrun.First(r, "f", 9)} {
			if !errors.As(err, &e) || e.Code != commands.CodeUsage {
				t.Errorf("a value that cannot be sent, %s: %v", way, err)
			}
		}
	}
}

// TestFirstPage: --all sets the page, and only that, of what was given.
func TestFirstPage(t *testing.T) {
	for _, c := range []struct {
		given any
		want  string
	}{
		{nil, `{"offset":0,"limit":9}`}, {json.RawMessage(`{ "n":1.50,"l":[] , "a":{"b":1,"b":2}, "n":1e400 }`), `{"n":1.50,"l":[],"a":{"b":1,"b":2},"n":1e400,"offset":0,"limit":9}`},
		{json.RawMessage(` {  } `), `{"offset":0,"limit":9}`}, {map[string]any{"q": "}"}, `{"q":"}","offset":0,"limit":9}`}, {json.RawMessage(`{"\u006fffset":3}`), ""}, {json.RawMessage(`{"limit":null}`), ""},
		{json.RawMessage(`null`), `{"offset":0,"limit":9}`}, {json.RawMessage(`[1]`), ""}, {"text", ""}, {json.RawMessage(`{"limit":3}`), ""},
	} {
		r := commands.Request{Variables: map[string]any{}}
		if c.given != nil {
			r.Variables["list"] = c.given
		}
		err := pagingrun.First(r, "list", 9)
		if err != nil && strings.Contains(err.Error(), "list") {
			t.Errorf("the message calls the argument by a name that nobody may be able to type: %v", err)
		}
		if got, _ := commands.JSON(r.Variables["list"]); (err != nil) != (c.want == "") || err == nil && string(got) != c.want {
			t.Errorf("%v: %s %v", c.given, got, err)
		}
	}
}

// TestSameCommandTwice: the second command of a name would never be reached,
// so it is a mistake that is named. One in another place is none.
func TestSameCommandTwice(t *testing.T) {
	leaf := func(use string) *cobra.Command {
		return &cobra.Command{Use: use, RunE: func(*cobra.Command, []string) error { return nil }}
	}
	root := &cobra.Command{Use: "x"}
	commands.Add(root, "boats list", leaf("list"))
	if panics(func() {
		commands.Add(root, "ports list", leaf("list"))
		commands.Add(root, "boats sink", leaf("sink ID"))
	}) {
		t.Error("other names")
	}
	for path, use := range map[string]string{"boats list": "list ID", "boats": "boats", "boats list all": "all"} {
		if !panics(func() { commands.Add(root, path, leaf(use)) }) {
			t.Errorf("%s twice", path)
		}
	}
}

// TestErrorsBeforeTheCommand: an error of the project's own hooks is an error,
// not wrong use; what cobra refuses after them is still wrong use.
func TestErrorsBeforeTheCommand(t *testing.T) {
	fails := func(*cobra.Command, []string) error { return errors.New("no config") }
	works := func(*cobra.Command, []string) error { return nil }
	for name, c := range map[string]struct {
		change func(root, cmd *cobra.Command)
		exit   int
	}{
		"the root's hook":   {func(root, _ *cobra.Command) { root.PersistentPreRunE = fails }, 1},
		"the command's":     {func(_, cmd *cobra.Command) { cmd.PreRunE = fails }, 1},
		"after the command": {func(root, _ *cobra.Command) { root.PersistentPostRunE = fails }, 1},
		"a flag that is missing": {func(root, cmd *cobra.Command) {
			root.PersistentPreRunE, cmd.PreRunE = works, works
			_ = cmd.MarkFlagRequired("n")
		}, 2},
	} {
		root, cmd := &cobra.Command{Use: "x"}, &cobra.Command{Use: "a", RunE: works}
		cmd.Flags().String("n", "", "")
		root.AddCommand(cmd)
		c.change(root, cmd)
		var errOut strings.Builder
		if exit := (&commands.App{Stdout: io.Discard, Stderr: &errOut}).Run(root, []string{"a"}); exit != c.exit || strings.Contains(errOut.String(), commands.CodeUsage) != (c.exit == 2) {
			t.Errorf("%s: exit %d %s", name, exit, errOut.String())
		}
	}
	root := &cobra.Command{Use: "x"}
	root.AddCommand(&cobra.Command{Use: "a", RunE: works})
	if exit := (&commands.App{Stdout: broken{}, Stderr: io.Discard}).Run(root, []string{"completion", "bash"}); exit != 1 {
		t.Errorf("completion to a full disk: exit %d", exit)
	}
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("no space left") }

// TestAddedWords: what a project says around an error is printed, and its code,
// exit code and body stay. An Exit without words stays silent.
func TestAddedWords(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("while reading: %w", &commands.Error{Code: "gone", Message: "m", Exit: 5, Body: []byte("body")}), `{"code":"gone","message":"while reading: m","exit":5}` + "\n"},
		{fmt.Errorf("while reading: %w", commands.Exit(5, "gone", "")), ""},
	} {
		var errOut strings.Builder
		exit := (&commands.App{Stdout: io.Discard, Stderr: &errOut}).Run(&cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return c.err }}, nil)
		if exit != 5 || errOut.String() != c.want {
			t.Errorf("exit %d %q", exit, errOut.String())
		}
	}
}

// TestTableTitles: a column without a title has the one that table.Columns
// gives it.
func TestTableTitles(t *testing.T) {
	var out strings.Builder
	err := tablerun.Table(&commands.App{Stdout: &out}, []byte(`[{"id":1,"name":"x","owner":{"lastSeenAt":"y","user_id":2,"HTMLUrl":"z"}}]`), "N=id", "name", "owner.lastSeenAt", "owner.user_id", "owner.HTMLUrl")
	if want := "N  NAME  LAST SEEN AT  USER ID  HTML URL\n1  x     y             2        z\n"; err != nil || out.String() != want {
		t.Errorf("%v\n%s", err, out.String())
	}
}

// TestTooLongPath: a column that goes on below a plain value is empty, as one
// that is not there; a row that is a plain value fills any column.
func TestTooLongPath(t *testing.T) {
	for rows, want := range map[string]string{
		`[{"id":"p1","owner":{"name":"Ann"},"tags":["a","b"],"n":0,"ok":false}]`: "p1",
		`["x",3]`: "x x x x x x 3 3 3 3 3 3",
	} {
		var out strings.Builder
		err := tablerun.Table(&commands.App{Stdout: &out}, []byte(rows), "id", "id.name", "owner.name.first", "tags.name", "n.x", "ok.x")
		_, body, _ := strings.Cut(out.String(), "\n")
		if got := strings.Join(strings.Fields(body), " "); err != nil || got != want {
			t.Errorf("%v %q", err, got)
		}
	}
}

// TestQuestionJSON: what a question shows of a list or JSON is JSON of that
// value, with nothing in it that a terminal obeys.
func TestQuestionJSON(t *testing.T) {
	for _, text := range []string{"\x7f", "\u009b", "\u202e", "\U000e0001", "\x1b", "\u00a0", "é"} {
		shown := confirmrun.Fill("{v}", map[string]any{"v": []string{text}})
		var back []string
		if err := json.Unmarshal([]byte(shown), &back); err != nil || back[0] != text || strings.ContainsFunc(shown, func(r rune) bool { return !strconv.IsPrint(r) }) {
			t.Errorf("%q: %q %v", text, shown, err)
		}
	}
}

// TestTooLarge: a number that is written right and does not fit is told so.
func TestTooLarge(t *testing.T) {
	flags := pflag.NewFlagSet("x", pflag.ContinueOnError)
	commands.Value[int](flags, "int", "")
	commands.Value[int8](flags, "int8", "")
	commands.Value[uint64](flags, "uint64", "")
	commands.Value[float64](flags, "float", "")
	commands.Values[int](flags, "ints", "")
	commands.Values[float32](flags, "floats", "")
	for flag, texts := range map[string][2][]string{ // too large, and written wrongly
		"int": {{"99999999999999999999", "-99999999999999999999"}, {"1.5", "1e3", "x", "", "010", "null", "true", `"1"`}}, "int8": {{"128", "-129"}, {"1.0"}},
		"uint64": {{"-1", "18446744073709551616"}, {"-1.5", "-"}}, "float": {{"1e999", "-1e999"}, {"NaN", ".5", "1,5"}}, "ints": {{"1,99999999999999999999"}, {"1,x"}}, "floats": {{"1e39"}, {"1.0.0"}},
	} {
		for i, list := range texts {
			for _, text := range list {
				if err := flags.Set(flag, text); err == nil || strings.Contains(err.Error(), "does not fit") != (i == 0) || strings.Contains(err.Error(), "write a") != (i == 1) || !strings.Contains(err.Error(), "(sent as ") {
					t.Errorf("--%s %s: %v", flag, text, err)
				}
			}
		}
	}
}

// TestNoStdin: a stdin that cannot be read is wrong use wherever it is read:
// nothing was sent.
func TestNoStdin(t *testing.T) {
	folder, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = folder.Close() }()
	for _, terminal := range []bool{false, true} {
		app := &commands.App{Stdin: folder, Stderr: io.Discard, IsTerminal: func(any) bool { return terminal }}
		_, secret := secretrun.Read(app, "pin")
		_, flag := app.ReadJSON("j-json", "@/dev/stdin")
		errs := []error{secret, flag}
		if terminal {
			errs = append(errs, confirmrun.Ask(app, &cobra.Command{}, "Sure?", nil))
		}
		for i, err := range errs {
			var e *commands.Error
			if !errors.As(err, &e) || e.Code != commands.CodeUsage {
				t.Errorf("%v %d: %v", terminal, i, err)
			}
		}
	}
}

// TestDeepOnTerminal: a small answer stays small on a terminal, however deep
// it is nested. One of a usual depth is indented.
func TestDeepOnTerminal(t *testing.T) {
	deep := func(n int) string {
		return strings.Repeat("[", n) + strings.Repeat("1,", 1000) + "1" + strings.Repeat("]", n)
	}
	hidden := strings.Repeat(`["]]",`, 5000) + "1" + strings.Repeat("]", 5000)
	brackets := `{"a":"` + strings.Repeat("[", 500) + `","n":1e400}`
	for body, indented := range map[string]bool{deep(9000): false, deep(3) + deep(9000): false, `{"a":` + deep(9000) + `}`: false, hidden: false, deep(20): true, brackets: true, deep(2) + deep(2): true} {
		var out bytes.Buffer
		app := &commands.App{Stdout: &out, IsTerminal: func(any) bool { return true }}
		if err := app.PrintBody([]byte(body)); err != nil || (out.String() == body) == indented || out.Len() > 200*len(body) {
			t.Errorf("%.20s: %v, %d bytes for %d", body, err, out.Len(), len(body))
		}
	}
	var out bytes.Buffer
	app := &commands.App{Stdout: &out, IsTerminal: func(any) bool { return true }}
	request := commands.Request{Variables: map[string]any{"f": json.RawMessage(deep(5000))}}
	if err := dryrunrun.Print(app, request); err != nil || out.Len() > 20_000 {
		t.Errorf("--dry-run: %v, %d bytes", err, out.Len())
	}
}

// TestWideCell: one very wide cell does not widen every row.
func TestWideCell(t *testing.T) {
	var out strings.Builder
	rows := `[{"a":"` + strings.Repeat("x", 100_000) + `","b":"wide"}` + strings.Repeat(`,{"a":"y","b":"z"}`, 1000) + `]`
	if err := tablerun.Table(&commands.App{Stdout: &out}, []byte(rows), "a", "b"); err != nil || out.Len() > 500_000 {
		t.Errorf("%v, %d bytes", err, out.Len())
	}
	if !strings.Contains(out.String(), "x  wide\n") {
		t.Error("the wide cell is not whole")
	}
}
