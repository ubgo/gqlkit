package commandgen

import (
	"fmt"
	"slices"
	"strings"
	"text/template/parse"

	"github.com/ubgo/gqlkit/gqlkit/pkg/templater"
)

// addTemplates parses the app's texts (Templates) into t, which holds the
// built-in templates, and refuses what would do nothing: text outside a
// define, an empty define of a built-in block (text/template keeps the
// block then), and a define that is no built-in block and no file name and
// that no template calls.
func addTemplates(t *templater.Template, texts []string) error {
	builtin := map[string]bool{}
	for _, tt := range t.Templates() {
		if n := tt.Name(); n != t.Name() && !strings.HasSuffix(n, ".tmpl") {
			builtin[n] = true
		}
	}
	defined := make([][]string, len(texts))
	for i, text := range texts {
		// Alone first: t would mix the text's blocks with the ones before.
		own, err := templater.NewTemplate("").Funcs(renderFuncs).Parse(text)
		if err != nil {
			return fmt.Errorf("Templates text %d: %w", i+1, err)
		}
		for _, tt := range own.Templates() {
			empty := tt.Tree == nil || parse.IsEmptyTree(tt.Root)
			switch {
			case tt.Name() == own.Name():
				if !empty {
					return fmt.Errorf("Templates text %d: the text outside a {{define}} goes to no file; put it in one", i+1)
				}
			case empty && builtin[tt.Name()]:
				return fmt.Errorf("Templates text %d: block %q is empty, which replaces nothing; write {{\"\"}} in it for no text", i+1, tt.Name())
			default:
				defined[i] = append(defined[i], tt.Name())
			}
		}
		if _, err := t.Parse(text); err != nil {
			return fmt.Errorf("Templates text %d: %w", i+1, err)
		}
	}
	called := map[string]bool{}
	for _, tt := range t.Templates() {
		if tt.Tree != nil {
			for _, n := range calls(tt.Root) {
				called[n] = called[n] || n != tt.Name()
			}
		}
	}
	for i, names := range defined {
		slices.Sort(names)
		for _, n := range names {
			if !builtin[n] && !isFileName(n) && !called[n] {
				return fmt.Errorf("Templates text %d: block %q does nothing: it is no file name, no template calls it and the built-in blocks are %s", i+1, n, strings.Join(blockNames(builtin), ", "))
			}
		}
	}
	return nil
}

// blockNames are the built-in blocks an app may replace, without the file.
func blockNames(builtin map[string]bool) []string {
	return slices.DeleteFunc(sortedKeys(builtin), isFileName)
}

// calls are the templates a template's list of nodes calls, at any depth.
func calls(list *parse.ListNode) []string {
	if list == nil {
		return nil
	}
	var out []string
	branch := func(b parse.BranchNode) { out = append(append(out, calls(b.List)...), calls(b.ElseList)...) }
	for _, n := range list.Nodes {
		switch n := n.(type) {
		case *parse.TemplateNode:
			out = append(out, n.Name)
		case *parse.IfNode:
			branch(n.BranchNode)
		case *parse.RangeNode:
			branch(n.BranchNode)
		case *parse.WithNode:
			branch(n.BranchNode)
		}
	}
	return out
}
