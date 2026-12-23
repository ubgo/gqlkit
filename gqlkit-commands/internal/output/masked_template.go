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
		return t.Execute(w, data)
	}
	t.Funcs(maskedFuncs(secret))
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

// maskedFuncs are the template functions that fail on a masked value, each
// as it is for any other one.
func maskedFuncs(secret maskedValue) template.FuncMap {
	funcs := template.FuncMap{onceFunc: func(v any) any {
		if _, masked := v.(maskedValue); masked {
			return []any{v}
		}
		return v
	}}
	for name, of := range map[string]any{"eq": false, "ne": true, "lt": false, "le": false, "gt": false, "ge": false, "index": secret, "slice": secret} {
		funcs[name] = func(args ...any) (any, error) {
			for _, a := range args {
				if _, masked := a.(maskedValue); masked {
					return of, nil
				}
			}
			return builtin(name, args)
		}
	}
	return funcs
}

// builtin calls one of text/template's own functions, which it does not
// export.
func builtin(name string, args []any) (got any, err error) {
	text := "{{got (" + name
	for i := range args {
		text += fmt.Sprintf(" (arg %d)", i)
	}
	t, err := template.New(name).Funcs(template.FuncMap{
		"arg": func(i int) any { return args[i] },
		"got": func(v any) string { got = v; return "" },
	}).Parse(text + ")}}")
	if err != nil {
		return nil, err
	}
	err = t.Execute(io.Discard, nil)
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner // what the function itself says
	}
	return got, err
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
