package commands

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// exitOrder is the order of the exit codes in describe's exitCodes object
// (read token by token: a map would lose it).
func exitOrder(t *testing.T, raw json.RawMessage) []int {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	var out []int
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		n, err := strconv.Atoi(tok.(string))
		if err != nil {
			t.Fatalf("exit code %q", tok)
		}
		out = append(out, n)
		var skip any
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// llmsExitOrder is the order of the "- N: name" lines of llms.txt's exit
// codes.
func llmsExitOrder(t *testing.T, page string) []int {
	t.Helper()
	i := strings.Index(page, "## Errors and exit codes")
	if i < 0 {
		t.Fatal("llms.txt has no exit codes")
	}
	var out []int
	for _, line := range strings.Split(page[i:], "\n") {
		if code, _, ok := strings.Cut(strings.TrimPrefix(line, "- "), ": "); ok && strings.HasPrefix(line, "- ") {
			n, err := strconv.Atoi(code)
			if err != nil {
				t.Fatalf("exit line %q", line)
			}
			out = append(out, n)
		}
	}
	return out
}

// Every list of exit codes is in numeric order, the app's codes among the
// runner's: commandspec.ExitCodes, describe --json, describe --json
// COMMAND, describe --llms and the generated llms.txt. Blind test 2 (C13)
// found 130 before the app's 70.
func TestExitCodesInNumericOrder(t *testing.T) {
	t.Parallel()
	built, list := mountedBuild(t, nil, "")
	var lists [][]int
	var fromSpec []int
	for _, e := range commandspec.ExitCodes(decodeList(t, list)) {
		n, err := strconv.Atoi(e[0])
		if err != nil {
			t.Fatal(err)
		}
		fromSpec = append(fromSpec, n)
	}
	lists = append(lists, fromSpec)
	for _, args := range [][]string{{"describe", "--json"}, {"describe", "--json", "widget", "get"}, {"describe", "--json", "api", "graphql"}} {
		_, raw := mountedApp(t, list, nil, "", args...)
		var d struct {
			ExitCodes json.RawMessage `json:"exitCodes"`
		}
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		lists = append(lists, exitOrder(t, d.ExitCodes))
	}
	_, page := mountedApp(t, list, nil, "", "describe", "--llms")
	lists = append(lists, llmsExitOrder(t, page), llmsExitOrder(t, built))
	for i, l := range lists {
		if !slices.IsSorted(l) || !slices.Contains(l, 70) || !slices.Contains(l, 130) {
			t.Errorf("exit list %d not in numeric order (or missing codes): %v", i, l)
		}
	}
}

// usageWord is one word a usage line shows after the command's name: an
// upper-case positional (ID, ORDER_ID, IDS...) or an optional tail.
var usageWord = regexp.MustCompile(`^([A-Z][A-Z0-9_]*(\.\.\.)?|\[ARGS\.\.\.\]|\[--|ARGS\.\.\.\])$`)

// Every positional is shown by its upper-case name, generated and custom
// alike: cobra's usage line, the llms.txt heading (describe --llms and the
// generated page) and a custom command's usage error. Blind test 2 (C13)
// found a custom command's `id` lower-case beside a generated `ID`.
func TestPositionalShownUpperCase(t *testing.T) {
	t.Parallel()
	built, list := mountedBuild(t, nil, "")
	a, page := mountedApp(t, list, nil, "", "describe", "--llms")
	checked := 0
	for _, c := range a.list.Commands {
		cc, _, err := a.Root().Find(strings.Fields(c.Name))
		if err != nil {
			t.Fatal(err)
		}
		words := strings.Fields(cc.Use)[1:]
		for _, w := range words {
			if !usageWord.MatchString(w) {
				t.Errorf("%s: usage %q shows %q", c.Name, cc.Use, w)
			}
		}
		checked += len(words)
		if c.Hidden {
			continue
		}
		head := "### `acme " + strings.Join(append(strings.Fields(c.Name), words...), " ") + "`"
		for name, p := range map[string]string{"describe --llms": page, "generated llms.txt": built} {
			if !strings.Contains(p, head+"\n") {
				t.Errorf("%s has no heading %s", name, head)
			}
		}
	}
	if checked < 4 {
		t.Fatalf("only %d positional words checked", checked)
	}
	e := newEnv(t, list)
	e.setup = mountedHandlers
	if r := e.run("", "widget", "card", "a", "b", "--style", "short"); r.code != commandspec.ExitUsage || !strings.Contains(r.stderr, "1 argument(s): ID") {
		t.Errorf("widget card a b: exit %d %s", r.code, r.stderr)
	}
}

// scopedKeys are the translation flags whose scope is not every command:
// a command's section names those it takes.
var scopedKeys = []string{commandspec.FlagSelect, commandspec.FlagAll, commandspec.FlagLimit, commandspec.FlagYes, commandspec.FlagConfirm, commandspec.FlagShowSecrets, commandspec.FlagNoHeaders}

// llmsSections are llms.txt's command sections by heading ("acme widget
// get ID"), each its text up to the next heading.
func llmsSections(page string) map[string]string {
	out := map[string]string{}
	end := strings.Index(page, "\n## Output")
	for _, part := range strings.Split(page[:end], "\n### `")[1:] {
		head, body, _ := strings.Cut(part, "`\n")
		out[head] = body
	}
	return out
}

// runnerLines are the lines of a command's section that say which runner
// flags it takes.
func runnerLines(body string) string {
	var out []string
	for _, line := range strings.Split(body, "\n") {
		for _, p := range []string{commandspec.LlmsScopedFlagsLine, "Paged: ", "Asks before running"} {
			if strings.HasPrefix(line, p) {
				out = append(out, line)
			}
		}
	}
	return strings.Join(out, "\n")
}

// names reports whether text names the flag --name as a word.
func names(text, name string) bool {
	return regexp.MustCompile(`(^|[ ` + "`" + `(])--` + regexp.QuoteMeta(name) + `($|[ ` + "`" + `.,;)])`).MatchString(text)
}

// The flags section's claim holds for every kind of command it covers:
// generated (query, mutation, paged, confirming), custom (add, replace,
// wrap), api graphql, and describe. A flag with no note is on every
// command under Commands as shown, or listed apart under it; describe
// takes none but a flag set Everywhere. Each section names exactly the
// scoped flags cobra mounted there (the --select, --show-secrets,
// --no-headers and --yes line, Paged and the confirmation line). Blind
// test 2 (C13): the heading said "every generated command", and custom
// commands' sections listed only some of the runner flags they take.
func TestLlmsFlagScopeClaims(t *testing.T) {
	t.Parallel()
	for _, tc := range mountedSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			built, list := mountedBuild(t, tc.flags, tc.prefix)
			a, page := mountedApp(t, list, tc.flags, tc.prefix, "describe", "--llms")
			keyOf := map[string]string{}
			for _, key := range commandspec.GlobalFlagValues {
				if name, _, on := commandspec.FlagFor(tc.flags, key); on {
					keyOf[name] = key
				}
			}
			if strings.Contains(commandspec.LlmsFlagsHeading, "generated") {
				t.Errorf("heading %q claims only generated commands", commandspec.LlmsFlagsHeading)
			}
			for name, p := range map[string]string{"describe --llms": page, "generated llms.txt": built} {
				if !strings.Contains(p, "\n## "+commandspec.LlmsFlagsHeading+"\n\nEvery command under Commands takes each flag below where its note says") {
					t.Errorf("%s: no flags heading with its claim", name)
				}
			}
			claims := llmsClaims(t, page, keyOf)
			sections := llmsSections(page)
			kinds := map[string]bool{}
			commandsOf := map[string]*cobra.Command{}
			for _, c := range append(slices.Clone(a.list.Commands), commandspec.APIGraphQL()) {
				if c.Hidden {
					continue
				}
				cc, _, err := a.Root().Find(strings.Fields(c.Name))
				if err != nil {
					t.Fatal(err)
				}
				head := strings.TrimSuffix(cc.CommandPath(), " "+cc.Name()) + " " + cc.Use
				body, ok := sections[head]
				if !ok {
					t.Errorf("no section %q", head)
					continue
				}
				commandsOf[head] = cc
				kind := c.Kind
				if c.Custom != nil {
					kind += "/" + c.Custom.Mode
				}
				kinds[kind] = true
				lines := runnerLines(body)
				for _, key := range commandspec.GlobalFlagValues {
					shown, on := claims.shown[key]
					if !on {
						continue
					}
					got := cobraRunnerFlag(cc, key)
					if g, apart := claims.gaps[key][cc.CommandPath()]; apart {
						if got != g {
							t.Errorf("%s: %s listed apart as %q, cobra has %q", head, key, g, got)
						}
					} else if !slices.Contains(scopedKeys, key) || commandspec.Everywhere(tc.flags, key) {
						// No note, or every command: it is here as shown.
						if got != shown {
							t.Errorf("%s: %s claimed on every command as %q, cobra has %q", head, key, shown, got)
						}
						continue
					}
					if !slices.Contains(scopedKeys, key) || commandspec.Everywhere(tc.flags, key) {
						continue
					}
					if got == "" {
						if name, _, _ := commandspec.FlagFor(tc.flags, key); names(lines, name) {
							t.Errorf("%s: section names --%s, cobra has no runner %s:\n%s", head, name, key, lines)
						}
						continue
					}
					if !names(lines, longName(got)) {
						t.Errorf("%s: cobra has %s, its section does not name --%s:\n%s", head, got, longName(got), lines)
					}
				}
			}
			for _, k := range []string{commandspec.KindQuery, commandspec.KindMutation, commandspec.KindCustom + "/" + commandspec.ModeAdd, commandspec.KindQuery + "/" + commandspec.ModeReplace, commandspec.KindMutation + "/" + commandspec.ModeWrap} {
				if !kinds[k] {
					t.Errorf("no %s command was checked (%v)", k, kinds)
				}
			}
			// describe takes none of them, but a flag set Everywhere.
			d, _, _ := a.Root().Find([]string{commandspec.BuiltinDescribe})
			for key := range claims.shown {
				want := ""
				if commandspec.Everywhere(tc.flags, key) {
					want = claims.shown[key]
				}
				if g, apart := claims.gaps[key][d.CommandPath()]; apart {
					want = g
				}
				if got := cobraRunnerFlag(d, key); got != want {
					t.Errorf("describe: %s is %q, the page says %q", key, got, want)
				}
			}
		})
	}
}

// The generated llms.txt is the page `describe --llms` prints, line for
// line, under every app setting the describe guards use (mountedSettings:
// renamed, short forms, Off, Everywhere, a clash prefix, a name an API
// argument or api graphql's --query has), with the app's own commands
// mounted beside the list's. Both are written from commandspec.MountFlags,
// the set the runner mounts. The documented exceptions only: the
// build-time note under a flag set Everywhere, and the lines listing a
// command only the app knows (one of its own, cobra's help and
// completion, the root, a group that runs no list command) under a flag
// it takes otherwise. Any other difference means one page computed flags
// on its own.
func TestGeneratedLlmsEqualsDescribeLlms(t *testing.T) {
	t.Parallel()
	for _, tc := range mountedSettings {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			built, list := mountedBuild(t, tc.flags, tc.prefix)
			a, page := mountedApp(t, list, tc.flags, tc.prefix, "describe", "--llms")
			known := map[string]bool{"acme " + commandspec.BuiltinAPIGraphQL: true, "acme " + commandspec.BuiltinDescribe: true}
			for _, c := range a.list.Commands {
				known["acme "+c.Name] = true
				if i := strings.LastIndex(c.Name, " "); i > 0 && c.Name[i+1:] == a.inv.listVerb() {
					known["acme "+c.Name[:i]] = true
				}
			}
			appOnly := regexp.MustCompile("^  - (?:not on )?`([^`]+)`")
			page = dropLines(page, func(l string) bool {
				m := appOnly.FindStringSubmatch(l)
				return m != nil && !known[m[1]]
			})
			built = dropLines(built, func(l string) bool { return strings.HasPrefix(l, buildTimeNote) })
			if built != page {
				t.Errorf("generated llms.txt differs from describe --llms beyond the documented lines:\n%s", lineDiff(built, page))
			}
		})
	}
}
