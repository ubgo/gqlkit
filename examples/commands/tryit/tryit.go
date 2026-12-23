// Package tryit reads the transcripts of a guide, so the example's tests
// run every command the page shows and compare the page's output with the
// real one. A page that drifts from the program fails the test, not a
// reader.
//
// A transcript is a fenced block whose info string is "console". Each line
// that starts with "$ " is a command; the lines up to the next command are
// its output, stdout and stderr in the order written. A command is
// NAME=value words, then the program and its arguments, quoted as in a
// POSIX shell, with four bits of shell a guide needs:
//
//   - `echo WORDS | cmd` gives cmd the words and a newline on stdin;
//   - `cmd < /dev/null` gives it an empty stdin that is not a terminal;
//   - `cmd | cat` makes its stdout a pipe;
//   - `cmd | head -n N` makes it a pipe and keeps the first N lines;
//   - `cmd; echo "exit $?"` shows the exit code after the output.
//
// Without them, stdin and stdout are a terminal. A block right after the
// comment <!-- tryit: TAG --> belongs to TAG, the others to "", so a test
// can run a block in a setting of its own. A block right after
// <!-- tryit: unchecked: REASON --> is run by no test; the reason says why
// (it runs the test suite itself, it waits for Ctrl-C).
//
// A page shows what a reader sees, stdout and stderr in the order written:
// a failing `go run` ends with Go's own "exit status N" line (GoRunTail).
// An output that only a test clock or a live value can give shows a
// placeholder instead (Placeholders), which Match accepts.
//
// Shell runs a command through sh in a copy of an example module
// (Sandbox), for the pages whose transcripts use more shell than the
// above (go run, go build, grep, sed, wc, a redirect to a file).
package tryit

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Run is one command of a transcript and the output the page shows.
type Run struct {
	Line int      // line of the command in the page
	Env  []string // NAME=value words before the program
	Args []string // the program and its arguments
	// Stdin is what the command reads: nil for a terminal.
	Stdin *string
	// Pipe is true when stdout is piped (`| cat`, `| head`).
	Pipe bool
	// Head is N of `| head -n N`: only the first N lines are shown; 0
	// shows all.
	Head int
	// ShowExit is true when the command ends with `; echo "exit $?"`: the
	// page shows "exit N" after the output.
	ShowExit bool
	// Raw is the command line as the page shows it, after "$ ".
	Raw  string
	Want string // the output, each line ending with a newline
}

// String is the command as the page shows it.
func (r Run) String() string { return fmt.Sprintf("line %d: %s", r.Line, strings.Join(r.Args, " ")) }

const (
	fenceConsole = "```console"
	fence        = "```"
	prompt       = "$ "
	pipeCat      = "| cat"
	devNull      = "< /dev/null"
	echoWord     = "echo"
	pipeWord     = "|"
	showExit     = `; echo "exit $?"`
)

// Unchecked is the tag of a block marked <!-- tryit: unchecked: REASON -->.
const Unchecked = "unchecked"

// headPipe matches a `| head -n N` at the end of a command.
var headPipe = regexp.MustCompile(` \| head -n ([1-9][0-9]*)$`)

// tagComment matches the comment that tags the next transcript.
var tagComment = regexp.MustCompile(`^<!-- tryit: ([a-z0-9-]+) -->$`)

// uncheckedComment matches the comment that marks the next transcript as
// run by no test, with the reason.
var uncheckedComment = regexp.MustCompile(`^<!-- tryit: unchecked: (\S.*\S) -->$`)

// envWord matches a NAME=value word before the command.
var envWord = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*=`)

// Runs returns the commands of every transcript tagged tag, in page order.
func Runs(page, tag string) ([]Run, error) {
	var out []Run
	blockTag, pending := "", ""
	var cur *Run
	in := false
	flush := func() {
		if cur != nil && blockTag == tag {
			out = append(out, *cur)
		}
		cur = nil
	}
	for i, line := range strings.Split(page, "\n") {
		switch {
		case !in && tagComment.MatchString(line):
			pending = tagComment.FindStringSubmatch(line)[1]
		case !in && uncheckedComment.MatchString(line):
			pending = Unchecked
		case !in && line == fenceConsole:
			in, blockTag, pending = true, pending, ""
		case !in && strings.TrimSpace(line) != "":
			pending = ""
		case in && line == fence:
			in = false
			flush()
		case in && strings.HasPrefix(line, prompt):
			flush()
			r, err := parse(i+1, strings.TrimPrefix(line, prompt))
			if err != nil {
				return nil, err
			}
			cur = &r
		case in && cur != nil:
			cur.Want += line + "\n"
		}
	}
	return out, nil
}

// parse reads one command line.
func parse(line int, cmd string) (Run, error) {
	r := Run{Line: line, Raw: cmd}
	if rest, ok := strings.CutSuffix(cmd, showExit); ok {
		cmd, r.ShowExit = rest, true
	}
	if rest, ok := strings.CutSuffix(cmd, " "+pipeCat); ok {
		cmd, r.Pipe = rest, true
	}
	if m := headPipe.FindStringSubmatchIndex(cmd); m != nil {
		r.Head, _ = strconv.Atoi(cmd[m[2]:m[3]])
		cmd, r.Pipe = cmd[:m[0]], true
	}
	if rest, ok := strings.CutSuffix(cmd, " "+devNull); ok {
		empty := ""
		cmd, r.Stdin = rest, &empty
	}
	words, err := split(cmd)
	if err != nil {
		return Run{}, fmt.Errorf("line %d: %w", line, err)
	}
	if len(words) > 0 && words[0] == echoWord {
		bar := indexOf(words, pipeWord)
		if bar < 0 {
			return Run{}, fmt.Errorf("line %d: echo without a pipe", line)
		}
		in := strings.Join(words[1:bar], " ") + "\n"
		r.Stdin, words = &in, words[bar+1:]
	}
	for len(words) > 0 && envWord.MatchString(words[0]) {
		r.Env, words = append(r.Env, words[0]), words[1:]
	}
	if len(words) == 0 {
		return Run{}, fmt.Errorf("line %d: no command", line)
	}
	r.Args = words
	return r, nil
}

func indexOf(words []string, w string) int {
	for i, x := range words {
		if x == w {
			return i
		}
	}
	return -1
}

// split splits a command line into words: spaces separate, single quotes
// keep everything, double quotes keep everything but \" and \\.
func split(s string) ([]string, error) {
	var words []string
	var w strings.Builder
	inWord := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case ' ':
			if inWord {
				words, inWord = append(words, w.String()), false
				w.Reset()
			}
		case '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, errors.New("unclosed single quote")
			}
			w.WriteString(s[i+1 : i+1+end])
			i, inWord = i+1+end, true
		case '"':
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				if s[j] == '\\' && j+1 < len(s) {
					j++
				}
				w.WriteByte(s[j])
			}
			if j >= len(s) {
				return nil, errors.New("unclosed double quote")
			}
			i, inWord = j, true
		default:
			w.WriteByte(ch)
			inWord = true
		}
	}
	if inWord {
		words = append(words, w.String())
	}
	return words, nil
}

// AppArgs returns the arguments of a plain command of app: no stdin, no
// pipe, no exit code shown. A test that runs the app in-process calls it, so a transcript that
// runs anything else fails instead of going unchecked.
func (r Run) AppArgs(app string) ([]string, error) {
	if len(r.Args) == 0 || r.Args[0] != app || r.Stdin != nil || r.Pipe || r.ShowExit {
		return nil, fmt.Errorf("%s: not a plain %s command", r, app)
	}
	return r.Args[1:], nil
}

// Shown is what the page shows of a real output: its first Head lines.
func (r Run) Shown(out string) string {
	if r.Head == 0 {
		return out
	}
	lines := strings.SplitAfter(out, "\n")
	if len(lines) > r.Head {
		lines = lines[:r.Head]
	}
	return strings.Join(lines, "")
}

// timestamp matches an RFC 3339 time in UTC, as the mock API writes them.
var timestamp = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ`)

// SameOutput compares a page's output with a real one. fresh reports
// whether a time in the real output was made during the test (a record's
// creation time, which the page cannot know); the time at the same place
// in the page's output then counts as equal.
func SameOutput(want, got string, fresh func(string) bool) bool {
	w, g := timestamp.FindAllStringIndex(want, -1), timestamp.FindAllString(got, -1)
	if len(w) == len(g) {
		for k := len(w) - 1; k >= 0; k-- {
			if fresh(g[k]) {
				want = want[:w[k][0]] + g[k] + want[w[k][1]:]
			}
		}
	}
	return want == got
}

// ExitTail is what follows a run's output on the page: "exit N" when the
// command shows its exit code, then Go's "exit status N" line when it is a
// `go run` that failed (go run prints it on stderr after the program's own
// output).
func (r Run) ExitTail(code int) string {
	var tail string
	if r.GoRun() && code != 0 {
		tail += "exit status " + strconv.Itoa(code) + "\n"
	}
	if r.ShowExit {
		tail += "exit " + strconv.Itoa(code) + "\n"
	}
	return tail
}

// GoRun reports whether the command is `go run`.
func (r Run) GoRun() bool { return len(r.Args) > 1 && r.Args[0] == "go" && r.Args[1] == "run" }

// Placeholders are the words a page shows where only a test clock or a
// live value could give the real output, each with what it stands for.
// The page explains the one it uses; Match accepts any value in its
// place.
var Placeholders = map[string]*regexp.Regexp{
	// A time the run takes from the clock (rotatedAt), RFC 3339.
	"<now>": regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)`),
}

// wcCount matches a line that is only a count, as wc -l prints it: padded
// with blanks on macOS and BSD, not on Linux.
var wcCount = regexp.MustCompile(`^ *[0-9]+$`)

// Match compares a page's output with a real one: equal but for the
// Placeholders, which take any value of their kind, and a count line,
// whose leading blanks (wc -l's padding) do not count.
func Match(want, got string) bool {
	if want == got {
		return true
	}
	wl, gl := strings.Split(want, "\n"), strings.Split(got, "\n")
	if len(wl) != len(gl) {
		return false
	}
	for i := range wl {
		if !matchLine(wl[i], gl[i]) {
			return false
		}
	}
	return true
}

// matchLine compares one line of a page with one of a real output.
func matchLine(want, got string) bool {
	if want == got {
		return true
	}
	if wcCount.MatchString(want) && wcCount.MatchString(got) {
		return strings.TrimLeft(want, " ") == strings.TrimLeft(got, " ")
	}
	pattern := regexp.QuoteMeta(want)
	found := false
	for word, re := range Placeholders {
		if strings.Contains(want, word) {
			pattern = strings.ReplaceAll(pattern, regexp.QuoteMeta(word), "(?:"+re.String()+")")
			found = true
		}
	}
	return found && regexp.MustCompile("^"+pattern+"$").MatchString(got)
}
