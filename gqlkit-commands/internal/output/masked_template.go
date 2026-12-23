package output

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"text/template"
	"text/template/parse"
)

// A template over an answer with masked secrets. The mask is a text, and
// what a template does with an object, a list or a number (a field of it,
// range, index, gt) fails on a text, after the request was sent. So there
// the mask is a value all of that can be done to: every field, element and
// part of it is the mask, and a comparison with it is false.

// maskedValue is a masked secret in a template: a map, for a map's fields
// can be read, that holds itself under every name the template reads.
type maskedValue map[string]any

// maskedText is the key maskedValue keeps the mask at: no field's name.
const maskedText = ""

func (m maskedValue) String() string { s, _ := m[maskedText].(string); return s }

// Format prints the mask for every verb: the map holds itself, so nothing
// else may walk it.
func (m maskedValue) Format(w fmt.State, _ rune) { _, _ = io.WriteString(w, m.String()) }

// templateFields finds the field names a template reads.
var templateFields = regexp.MustCompile(`\.([\p{L}_][\p{L}\p{N}_]*)`)

// executeMasked is t.Execute over data (templateValue's) with the masks in
// it, if any, readable as whatever the template takes them for.
func executeMasked(t *template.Template, w io.Writer, data any, o Options) error {
	secret := maskedValue{maskedText: o.Mask}
	for _, m := range templateFields.FindAllStringSubmatch(o.Format.Text, -1) {
		secret[m[1]] = secret
	}
	data, found := standIn(data, o.Mask, secret)
	if !found {
		t.Funcs(templateFuncs(nil))
		return t.Execute(w, data)
	}
	t.Funcs(templateFuncs(secret))
	for _, each := range t.Templates() {
		if each.Tree != nil {
			rangeOnce(each.Root, each.Tree)
		}
	}
	return t.Execute(w, data)
}

// standIn puts secret where the mask is, in place.
func standIn(v any, mask string, secret maskedValue) (out any, found bool) {
	each := func(x any) any {
		x, in := standIn(x, mask, secret)
		found = found || in
		return x
	}
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			t[k] = each(x)
		}
	case []any:
		for i, x := range t {
			t[i] = each(x)
		}
	default:
		if isMask(v, mask) {
			return secret, true
		}
	}
	return v, found
}

// onceFunc is the function rangeOnce adds to a range.
const onceFunc = "gqlkitMaskOnce"

// templateFuncs are the template functions that compare numbers of any
// type (compared) and, where the answer has a mask (secret), those that
// fail on a masked value, each as it is for any other one.
func templateFuncs(secret maskedValue) template.FuncMap {
	funcs, builtin := template.FuncMap{}, builtins{}.call
	for name := range templateCompare {
		funcs[name] = func(args ...any) (any, error) {
			if is, ok := compared(name, args); ok {
				return is, nil
			}
			return builtin(name, args)
		}
	}
	if secret == nil {
		return funcs
	}
	maskedFuncs(funcs, secret, builtin)
	return funcs
}

// maskedFuncs puts a function that takes a mask over each that does not.
func maskedFuncs(funcs template.FuncMap, secret maskedValue, builtin func(string, []any) (any, error)) {
	funcs[onceFunc] = func(v any) any {
		if _, masked := v.(maskedValue); masked {
			return []any{v}
		}
		return v
	}
	for name, of := range map[string]any{"eq": false, "ne": true, "lt": false, "le": false, "gt": false, "ge": false, "index": secret, "slice": secret} {
		funcs[name] = func(args ...any) (any, error) {
			for _, a := range args {
				if _, masked := a.(maskedValue); masked {
					return of, nil
				}
			}
			if is, ok := compared(name, args); ok {
				return is, nil
			}
			return builtin(name, args)
		}
	}
}

// builtins calls text/template's own functions, which it does not export,
// each through a template of its own, made once for a number of arguments:
// a template over many rows calls them for each.
type builtins map[string]*builtinCall

// builtinCall is one such template, the arguments it reads and the value it
// was given.
type builtinCall struct {
	t    *template.Template
	args []any
	got  any
}

func newBuiltin(name string, args int) (*builtinCall, error) {
	text := "{{got (" + name
	for i := range args {
		text += fmt.Sprintf(" (arg %d)", i)
	}
	b := &builtinCall{}
	t, err := template.New(name).Funcs(template.FuncMap{
		"arg": func(i int) any { return b.args[i] },
		"got": func(v any) string { b.got = v; return "" },
	}).Parse(text + ")}}")
	b.t = t
	return b, err
}

func (c builtins) call(name string, args []any) (got any, err error) {
	key := fmt.Sprint(name, len(args))
	b := c[key]
	if b == nil {
		if b, err = newBuiltin(name, len(args)); err != nil {
			return nil, err
		}
		c[key] = b
	}
	b.args, b.got = args, nil
	err = b.t.Execute(io.Discard, nil)
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner // what the function itself says
	}
	return b.got, err
}

// rangeOnce makes every range of a template go over a masked value once,
// not once for each field name it holds.
func rangeOnce(n parse.Node, tree *parse.Tree) {
	branch := func(b *parse.BranchNode) {
		rangeOnce(b.List, tree)
		rangeOnce(b.ElseList, tree)
	}
	switch x := n.(type) {
	case *parse.ListNode:
		if x == nil {
			return
		}
		for _, c := range x.Nodes {
			rangeOnce(c, tree)
		}
	case *parse.IfNode:
		branch(&x.BranchNode)
	case *parse.WithNode:
		branch(&x.BranchNode)
	case *parse.RangeNode:
		once := parse.NewIdentifier(onceFunc).SetTree(tree).SetPos(x.Pos)
		over := &parse.PipeNode{NodeType: parse.NodePipe, Pos: x.Pipe.Pos, Line: x.Pipe.Line, Cmds: x.Pipe.Cmds}
		x.Pipe.Cmds = []*parse.CommandNode{{NodeType: parse.NodeCommand, Pos: x.Pos, Args: []parse.Node{once, over}}}
		branch(&x.BranchNode)
	}
}

// HoldsMask reports whether a value is a mask or holds one. A path that
// fails over such a row reads a part of the secret, so it gives the mask.
func HoldsMask(row any, mask string) bool {
	switch t := row.(type) {
	case *Object:
		for _, x := range t.Values {
			if HoldsMask(x, mask) {
				return true
			}
		}
	case map[string]any:
		for _, x := range t {
			if HoldsMask(x, mask) {
				return true
			}
		}
	case []any:
		for _, x := range t {
			if HoldsMask(x, mask) {
				return true
			}
		}
	}
	return isMask(row, mask)
}
