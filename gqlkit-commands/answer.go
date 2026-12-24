package commands

import (
	"encoding/json"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// What a request and its answer must be, by the document alone.

// fitsDocument refuses variables the document does not have, and one it needs
// and lacks. The server would say so too, but a generator's mistake would then
// read like the person's.
func fitsDocument(req Request) error {
	doc, err := parser.ParseQuery(&ast.Source{Input: req.Document})
	if err != nil || len(doc.Operations) != 1 {
		return internal("the document of %s cannot be read as one operation", req.Command)
	}
	declared := doc.Operations[0].VariableDefinitions
	for name := range req.Variables {
		if declared.ForName(name) == nil {
			return internal("the document has no variable $%s, and the command sends one", name)
		}
	}
	for _, v := range declared {
		if req.Variables[v.Variable] == nil && v.Type.NonNull {
			if _, null := req.Variables[v.Variable]; null || v.DefaultValue == nil {
				return internal("the document needs the variable $%s, and the command sends none", v.Variable)
			}
		}
	}
	return nil
}

// asAsked checks the data of an answer against the fields that were asked for,
// and drops what was not: a secret among such fields would be on no list. The
// data is written back into resp.
func asAsked(document string, resp *Response) error {
	if len(resp.Data) == 0 || string(resp.Data) == "null" {
		return nil
	}
	wrong := func(why string) error {
		return &Error{Code: CodeAPIError, Message: "the answer is not what was asked for: " + why, Exit: ExitAPIError, RequestID: resp.RequestID}
	}
	v, err := output.Decode(resp.Data)
	if err != nil {
		return wrong("its data is no JSON")
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: document})
	if err != nil || len(doc.Operations) == 0 {
		return nil // the server took a document this parser does not read
	}
	v, why := shaped(doc, v, doc.Operations[0].SelectionSet, "data", 0)
	if why != "" {
		return wrong(why)
	}
	if _, list := v.([]any); list {
		return wrong("data is a list")
	}
	raw, err := output.Marshal(v)
	resp.Data = json.RawMessage(raw)
	return err
}

// shaped is v with only the fields of a selection; why says where it is not an
// object, a list of them or null.
func shaped(doc *ast.QueryDocument, v any, set ast.SelectionSet, at string, depth int) (_ any, why string) {
	switch t := v.(type) {
	case nil:
		return nil, ""
	case []any:
		for i, x := range t {
			if t[i], why = shaped(doc, x, set, at, depth); why != "" {
				return nil, why
			}
		}
		return t, ""
	case *output.Object:
		if depth > maxDepth {
			return t, ""
		}
		asked := map[string]ast.SelectionSet{}
		for _, f := range fieldsOf(doc, set, nil) {
			asked[f.Alias] = append(asked[f.Alias], f.SelectionSet...)
		}
		out := &output.Object{Values: map[string]any{}}
		for _, k := range t.Keys {
			inner, known := asked[k]
			if !known {
				continue
			}
			x := t.Values[k]
			if len(inner) > 0 {
				if x, why = shaped(doc, x, inner, at+"."+k, depth+1); why != "" {
					return nil, why
				}
			}
			out.Set(k, x)
		}
		return out, ""
	}
	return nil, at + " is no object and no list of them"
}
