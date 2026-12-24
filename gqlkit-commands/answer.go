package commands

import (
	"encoding/json"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// asAsked checks the data of an answer against the fields that were asked for,
// and drops what was not: a secret among such fields would be on no list. The
// data is written back into resp.
func asAsked(document string, resp *Response) error {
	if len(resp.Data) == 0 || string(resp.Data) == "null" {
		return nil
	}
	wrong := func(why string) error {
		e := wrongAnswer(why)
		if e, ok := e.(*Error); ok { //nolint:errorlint // made right here
			e.RequestID = resp.RequestID
		}
		return e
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
