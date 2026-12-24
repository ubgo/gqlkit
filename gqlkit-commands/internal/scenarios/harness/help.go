package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// helpFile keeps the --help of every command and group of an app.
const helpFile = "help.golden"

const helpHead = `# The --help of every command and group: rewritten by go test -update; read every change as a person would.
# Not here: -h, the root's flags on other pages, cobra's own help and completion, headings, columns, and a
# usage line that is only the command's name with [flags] or [command].
# "+ --jq" is a flag whose line stands under "On many pages" at the end.
# «B16» and «I70» stand where the help says something false: gqlkit-commands/REGRESSIONS.md, "Promises that are broken".
`

// often is on how many pages a flag's line is written once for all.
const often = 4

// playHelp compares the help of the app's lists with the kept one. A second
// list shows only what differs from the one before it that is most like it.
func playHelp(t *testing.T, scenarios []*Scenario) {
	t.Helper()
	seen := map[string]bool{}
	var lists []helpList
	for _, sc := range scenarios {
		dir := sc.List.Filled().Output
		if !seen[dir] {
			seen[dir] = true
			lists = append(lists, helpPages(t, dir, sc.App, func(args ...string) Result { return sc.help(t, args) }))
		}
	}
	compare(t, helpFile, helpText(lists))
}

// CompareHelp compares the help of one program with the kept one in file.
func CompareHelp(t *testing.T, file, app string, run func(args ...string) Result) {
	t.Helper()
	compare(t, file, helpText([]helpList{helpPages(t, "", app, run)}))
}

// helpList is the help of one program: its pages by command, line by line.
type helpList struct {
	dir   string
	names []string
	pages map[string][]string
}

// helpText writes the first list, what the others have different, and the
// lines of flags that are on many pages. A command only the other list has is
// named, not shown as gone from each page above it.
func helpText(lists []helpList) string {
	count := map[string]int{}
	for _, l := range lists {
		for _, page := range l.pages {
			for _, line := range page {
				count[line]++
			}
		}
	}
	common := commonFlags(count)
	var b strings.Builder
	b.WriteString(helpHead)
	for i, l := range lists {
		var base helpList
		if i > 0 {
			base = l.nearest(lists[:i])
			fmt.Fprintf(&b, "\n# %s: what differs from %s\n", l.dir, base.dir)
			var gone []string
			for _, name := range base.names {
				if l.pages[name] == nil {
					gone = append(gone, name)
				}
			}
			if len(gone) > 0 {
				b.WriteString("# not there: " + strings.Join(gone, ", ") + "\n")
			}
		}
		for _, name := range l.names {
			page := folded(l.pages[name], common)
			if was, both := base.pages[name]; both {
				if page = changedLines(folded(was, common), page); len(page) == 0 {
					continue
				}
			}
			fmt.Fprintf(&b, "\n## %s\n%s\n", name, strings.Join(page, "\n"))
		}
	}
	b.WriteString("\n# On many pages\n")
	for _, line := range slices.Sorted(maps.Keys(common)) {
		b.WriteString(line + "\n")
	}
	return b.String()
}

// commonFlags are the lines written once for all: of each flag the one line
// that is on most pages, so that the name alone says which it is.
func commonFlags(count map[string]int) map[string]bool {
	most := map[string]string{}
	for _, line := range slices.Sorted(maps.Keys(count)) {
		if name := flagWords.FindString(line); strings.HasPrefix(line, "  -") && count[line] >= often && count[line] > count[most[name]] {
			most[name] = line
		}
	}
	common := map[string]bool{}
	for _, line := range most {
		common[line] = true
	}
	return common
}

// folded is a page with its common flags named in one line.
func folded(page []string, common map[string]bool) []string {
	var out, names []string
	for _, line := range page {
		if common[line] {
			names = append(names, flagWords.FindString(line))
		} else {
			out = append(out, line)
		}
	}
	if len(names) > 0 {
		out = append(out, "  + "+strings.Join(names, " "))
	}
	return out
}

// flagWords is the long name of a flag in its line of help.
var flagWords = regexp.MustCompile(`--[^ ]+`)

// nearest is the list that has the most pages of l just as they are.
func (l helpList) nearest(others []helpList) helpList {
	most, best := -1, others[0]
	for _, o := range others {
		same := 0
		for name, page := range l.pages {
			if slices.Equal(page, o.pages[name]) {
				same++
			}
		}
		if same > most {
			most, best = same, o
		}
	}
	return best
}

// commandLine is a command in the list of a page: a flag begins with a hyphen.
var commandLine = regexp.MustCompile(`^  [a-z]`)

// changedLines are the lines only one of two pages has.
func changedLines(old, now []string) []string {
	var out []string
	for _, line := range old {
		if !slices.Contains(now, line) && !commandLine.MatchString(line) {
			out = append(out, "-"+line)
		}
	}
	for _, line := range now {
		if !slices.Contains(old, line) {
			out = append(out, "+"+line)
		}
	}
	return out
}

// helpPages runs --help of the root and of every command its help lists, at
// every depth, in the order of the help.
func helpPages(t *testing.T, dir, app string, run func(args ...string) Result) helpList {
	t.Helper()
	l := helpList{dir: dir, pages: map[string][]string{}}
	var walk func(path []string)
	walk = func(path []string) {
		r := run(append(slices.Clone(path), "--help")...)
		if r.Code != 0 || r.Stderr != "" {
			t.Errorf("%v --help: exit %d: %s", path, r.Code, r.Stderr)
		}
		name := strings.Join(append([]string{app}, path...), " ")
		page, below := readHelp(r.Stdout, path)
		l.names = append(l.names, name)
		l.pages[name] = page
		for _, word := range below {
			walk(append(slices.Clone(path), word))
		}
	}
	walk(nil)
	l.leaveOutFalse(run("describe", "--json").Stdout)
	return l
}

const inlineJSON = ": JSON, @file or - for stdin"

// besideOutput is what the help of --json says of the flag for formats.
var besideOutput = regexp.MustCompile(`\(-\w json on one line\)`)

// leaveOutFalse puts the name of a known fault in place of words that are not
// true, so that no golden asks for them. Remove a case with its fault.
func (l helpList) leaveOutFalse(describe string) {
	var page struct {
		Commands []struct {
			Flags []struct {
				Doc, Kind string
				Secret    bool
			}
		}
	}
	// An app may have no describe; then nothing says which JSON is secret.
	_ = json.Unmarshal([]byte(describe), &page)
	secret := map[string]bool{}
	for _, c := range page.Commands {
		for _, f := range c.Flags {
			if f.Secret && f.Kind == "object" && strings.Contains(f.Doc, inlineJSON) {
				secret[f.Doc] = true
			}
		}
	}
	for _, lines := range l.pages {
		formats := slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "  output format: ") })
		for i, line := range lines {
			if !formats {
				lines[i] = besideOutput.ReplaceAllString(line, "«I70»")
			}
			// B16: JSON that can hold a secret is refused on the command line.
			if _, doc, _ := strings.Cut(line, "  --"); secret[after(doc, "  ")] {
				lines[i] = strings.Replace(line, inlineJSON, ": «B16»", 1)
			}
		}
	}
}

// after is what follows the first sep.
func after(text, sep string) string {
	_, rest, _ := strings.Cut(text, sep)
	return rest
}

// columns is the space between a flag or command and its text.
var columns = regexp.MustCompile(`(\S)  +`)

// readHelp is a page without what every page repeats, and the commands it
// lists.
func readHelp(text string, path []string) (page, below []string) {
	section := ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \n")
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, " ") && strings.HasSuffix(line, ":") {
			section = line
		}
		words := strings.Fields(line)
		switch {
		case section == "Global Flags:", line == "Usage:", plainUsage(words, path), line == "Flags:", strings.HasPrefix(line, `Use "`), strings.HasPrefix(line, "  -h, --help "):
			continue
		case section == "Available Commands:" && line != section:
			if len(path) == 0 && (words[0] == "help" || words[0] == "completion") {
				continue
			}
			below = append(below, words[0])
		case section == "Flags:":
			line = "  " + strings.TrimLeft(line, " ")
		}
		page = append(page, columns.ReplaceAllString(line, "$1  "))
	}
	return page, below
}

// plainUsage is whether a usage line is the command's name and no more.
func plainUsage(words, path []string) bool {
	n := len(words) - 1
	return n == len(path)+1 && slices.Equal(words[1:n], path) && (words[n] == "[flags]" || words[n] == "[command]")
}

// help runs one help line of the app: nothing is sent, so there is no server.
func (sc *Scenario) help(t *testing.T, args []string) Result {
	t.Helper()
	var out, errs bytes.Buffer
	run := &Run{Stderr: &errs, URL: "http://" + closedAddr}
	o := sc.options(run)
	o.Stdin, o.Stdout, o.Stderr, o.Terminal = strings.NewReader(""), &out, &errs, terminal("")
	if sc.Options != nil {
		sc.Options(&o, run)
	}
	app, err := sc.mounted(Step{}, o, run)
	if err != nil {
		t.Fatal(err)
	}
	defer release(app)
	return Result{Code: app.Execute(args), Stdout: out.String(), Stderr: errs.String()}
}
