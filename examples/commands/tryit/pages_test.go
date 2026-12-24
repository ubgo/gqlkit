package tryit

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// root is the repository, from this module's folder.
const root = "../../.."

// pageGlobs are the pages whose transcripts must be checked: the command
// docs, the root README's command-line section, the choosing guides of the
// command line and the example READMEs.
var pageGlobs = []string{
	"docs/commands/*.md",
	"README.md",
	"docs/choosing/commands-*.md",
	"examples/commands/*/README.md",
	"gqlkit-commands/README.md",
}

// checker is a test file that runs a page's transcripts, and the tags of
// the page's blocks it runs in a setting of their own.
type checker struct {
	file string
	tags []string
}

// checkers names, per page, the tests that run its transcripts. Every
// untagged block of a page is run by the first one, which runs all of
// them (tryit.Runs(page, "")); each tag by the one that names it.
var checkers = map[string][]checker{
	"README.md":                            {{file: "examples/commands/acme/guide_test.go"}},
	"docs/commands/agents.md":              {{file: "examples/commands/acme/guide_test.go"}},
	"docs/commands/example-walkthrough.md": {{file: "examples/commands/acme/guide_test.go", tags: []string{"wrong-endpoint", "interrupted"}}},
	"docs/commands/getting-started.md":     {{file: "examples/commands/start/main_test.go"}},
	"docs/commands/input.md":               {{file: "examples/commands/acme/guide_test.go"}},
	"docs/commands/output.md":              {{file: "examples/commands/output/e2e_test.go"}},
	"docs/commands/hooks.md":               {{file: "examples/commands/shaping/transcripts_test.go"}},
	"docs/commands/generator.md":           {{file: "examples/commands/shaping/transcripts_test.go"}},
	"docs/commands/fills.md":               {{file: "examples/commands/custom/main_test.go"}},
	"docs/commands/flags.md":               {{file: "examples/commands/custom/main_test.go"}},
	"docs/commands/runner.md":              {{file: "examples/commands/custom/main_test.go"}},
	"docs/commands/paging.md":              {{file: "examples/commands/paging/transcripts_test.go", tags: []string{"server"}}},
	"examples/commands/paging/README.md":   {{file: "examples/commands/paging/transcripts_test.go", tags: []string{"server"}}},
}

// fenceLine matches a fence that opens or closes a block, with its info
// string.
var fenceLine = regexp.MustCompile("^```([a-z]*)\\s*$")

// TestEveryTranscriptIsChecked: every `$ ` command in a fenced block of
// the pages is in a console block (the only kind Runs reads), every page
// with one is run by a checker named in checkers that reads the page and
// every tag it runs, and every tag of a page is run or marked unchecked
// with a reason. Transcripts in plain blocks that no test read were wrong.
func TestEveryTranscriptIsChecked(t *testing.T) {
	var pages []string
	for _, g := range pageGlobs {
		m, err := filepath.Glob(filepath.Join(root, g))
		if err != nil || len(m) == 0 {
			t.Fatalf("%s matches no page (%v)", g, err)
		}
		for _, p := range m {
			rel, _ := filepath.Rel(root, p)
			pages = append(pages, filepath.ToSlash(rel))
		}
	}
	for _, page := range pages {
		b, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		outsideConsole(t, page, text)
		tags := pageTags(text)
		runs, err := Runs(text, "")
		if err != nil {
			t.Fatalf("%s: %v", page, err)
		}
		cs, listed := checkers[page]
		switch {
		case len(runs) == 0 && !slices.ContainsFunc(tags, func(tag string) bool { return tag != Unchecked }):
			// Nothing to run: no transcript, or only unchecked ones.
			if listed {
				t.Errorf("%s: listed in checkers but has no transcript", page)
			}
			continue
		case !listed:
			t.Errorf("%s: has transcripts but no checker; add one to checkers (or mark a block <!-- tryit: unchecked: REASON -->)", page)
			continue
		}
		var covered []string
		for i, c := range cs {
			src, err := os.ReadFile(filepath.Join(root, c.file))
			if err != nil {
				t.Errorf("%s: checker %s: %v", page, c.file, err)
				continue
			}
			rel, _ := filepath.Rel(filepath.Dir(filepath.Join(root, c.file)), filepath.Join(root, page))
			if !strings.Contains(string(src), `"`+filepath.ToSlash(rel)+`"`) {
				t.Errorf("%s: checker %s does not read the page (no %q in it)", page, c.file, rel)
			}
			if i == 0 && len(runs) > 0 && !strings.Contains(string(src), `.Check(`) {
				t.Errorf("%s: checker %s reads no transcripts", page, c.file)
			}
			for _, tag := range c.tags {
				if !strings.Contains(string(src), `"`+tag+`"`) {
					t.Errorf("%s: checker %s does not run tag %q", page, c.file, tag)
				}
				covered = append(covered, tag)
			}
		}
		for _, tag := range tags {
			if tag != Unchecked && !slices.Contains(covered, tag) {
				t.Errorf("%s: blocks tagged %q are run by no checker", page, tag)
			}
		}
		for _, tag := range covered {
			if !slices.Contains(tags, tag) {
				t.Errorf("%s: checkers run tag %q, which the page does not have", page, tag)
			}
		}
	}
	for page := range checkers {
		if !slices.Contains(pages, page) {
			t.Errorf("checkers names %s, which is not one of the pages", page)
		}
	}
}

// outsideConsole reports each `$ ` command of a page's fenced blocks that is
// not in a console block.
func outsideConsole(t *testing.T, page, text string) {
	t.Helper()
	in, info := false, ""
	for i, line := range strings.Split(text, "\n") {
		if m := fenceLine.FindStringSubmatch(line); m != nil {
			in, info = !in, m[1]
			continue
		}
		if in && strings.HasPrefix(line, prompt) && info != "console" {
			t.Errorf("%s:%d: a transcript in a %q block; make it a console block so its check reads it", page, i+1, info)
		}
	}
}

// pageTags lists the tags of a page's blocks (Unchecked for a block marked
// unchecked).
func pageTags(text string) []string {
	var tags []string
	for _, line := range strings.Split(text, "\n") {
		if m := tagComment.FindStringSubmatch(line); m != nil && !slices.Contains(tags, m[1]) {
			tags = append(tags, m[1])
		}
		if uncheckedComment.MatchString(line) && !slices.Contains(tags, Unchecked) {
			tags = append(tags, Unchecked)
		}
	}
	return tags
}

// skillAnchor is the agents guide's section on shipping the app's page as
// an agent skill.
const skillAnchor = "agents.md#ship-it-as-an-agent-skill"

// TestSkillIsDiscoverable: where an agent looks first (the root llms.txt,
// the feature reference) leads to the agents guide's section on giving an
// agent a skill file, and that section builds the SKILL.md from the
// binary's describe --llms.
func TestSkillIsDiscoverable(t *testing.T) {
	for _, page := range []string{"llms.txt", "docs/reference/features.md"} {
		b, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), skillAnchor) {
			t.Errorf("%s does not link %s", page, skillAnchor)
		}
	}
	b, err := os.ReadFile(filepath.Join(root, "docs/commands/agents.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(b), "### Ship it as an agent skill\n")
	section, _, _ = strings.Cut(section, "\n## ")
	if !ok || !strings.Contains(section, "SKILL.md") || !strings.Contains(section, "describe --llms") || !strings.Contains(section, "name: ") || !strings.Contains(section, "description: ") {
		t.Errorf("agents.md has no section that builds a SKILL.md (name, description) from describe --llms:\n%s", section)
	}
}
