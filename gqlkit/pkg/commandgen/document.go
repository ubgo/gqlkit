package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// document is a request of the app's own, declared with Model.Document.
type document struct {
	name, text   string
	op           *ast.OperationDefinition
	vars, result string // its Go types
}

func (g *generator) addDocument(name, text string) error {
	if !isCodeName(name) {
		return fmt.Errorf("Document %q is not an exported Go name", name)
	}
	if slices.ContainsFunc(g.documents, func(d *document) bool { return d.name == name }) {
		return fmt.Errorf("Document %s is declared twice", name)
	}
	doc, faults := gqlparser.LoadQueryWithRules(g.schema, text, nil)
	if len(faults) > 0 {
		return fmt.Errorf("Document %s does not fit the schema: %s", name, faults[0].Message)
	}
	if len(doc.Operations) != 1 {
		return fmt.Errorf("Document %s holds %d operations, and a request is one", name, len(doc.Operations))
	}
	if doc.Operations[0].Operation == ast.Subscription {
		return fmt.Errorf("Document %s is a subscription, which a command cannot send", name)
	}
	g.documents = append(g.documents, &document{name: name, text: strings.TrimSpace(text), op: doc.Operations[0]})
	return nil
}

// documentTypes shapes the variables of a document and its answer, the whole
// data object.
func (p *plan) documentTypes(n *typeNamer, d *document) {
	what := "the document " + d.name
	vars := &goType{name: n.name(d.name+"Vars", "Document", what)}
	vars.doc = fmt.Sprintf("%s are the variables of %sOp.", vars.name, d.name)
	var spelled []string
	for _, v := range d.op.VariableDefinitions {
		spelled = append(spelled, v.Variable)
	}
	names, secret := ownNames(spelled, goName), p.g.secretVariables(d.op)
	for _, v := range d.op.VariableDefinitions {
		t, omit := p.fieldType(v.Type, v.DefaultValue, secret[v.Variable], inRequest)
		vars.fields = append(vars.fields, goField{name: names[v.Variable], goType: t, json: v.Variable, omit: omit})
	}
	p.types = append(p.types, vars)
	a := &answer{plan: p, n: n, base: d.name, what: what, typed: d.name + "Op", ofRow: map[*goType]bool{}}
	d.vars, d.result = vars.name, a.shape(nil, d.op.SelectionSet, d.name+"Result", "", false)
}
