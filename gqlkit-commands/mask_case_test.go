package commands

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const caseSentinel = "SEKRET-CASE"

// maskCaseList has a secret list of codes, a secret apiKey, and a value
// that is secret only where its secret field is not false.
func maskCaseList(t *testing.T) *commandspec.List {
	t.Helper()
	return decodeList(t, genListWith(t, `
type Project { id: ID! codes: [String!] apiKey: String entries: [Entry!] }
type Entry { key: String! value: String secret: Boolean! }
type Query { project(id: ID): Project }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Secrets.Fields = []string{"Project.codes", "Project.apiKey", "Entry.value"}
		m.Secrets.When = map[string]string{"Entry.value": "secret"}
		m.Output.Formats = map[string]*commandspec.Format{
			"self":  {Kind: commandspec.FormatLines, Path: "."},
			"text":  {Kind: commandspec.FormatTemplate, Text: "{{.}}\n"},
			"gofmt": {Kind: commandspec.FormatGo},
		}
		m.Add(&commandspec.Command{Name: "show", Kind: commandspec.KindCustom, Summary: "Print a Go value", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	})))
}

// CaseBase is embedded: encoding/json gives its fields to the outer value.
type CaseBase struct{ APIKey string }

type caseTagged struct {
	Codes []string `json:"codes"`
}

type caseUntagged struct {
	Name  string
	Codes []string
}

type caseDeep struct {
	CaseBase
	*caseUntagged
	Inner *caseUntagged
	Rows  []caseUntagged
	ByKey map[int]caseUntagged
}

type caseMap map[string]any

// TestSecretNamesMatchWithoutCase (class guard, F14 of blind test 5): a
// secret field's name in every case encoding/json fills a field from ×
// every kind of Go value a handler prints (tagged and untagged structs,
// embedded ones, pointers, slices, maps of any key type) × every format ×
// the mask mode or not. c.Print masked by the exact name, so a struct
// field without a tag (Codes for codes), which c.Query fills all the
// same, printed its secret.
func TestSecretNamesMatchWithoutCase(t *testing.T) {
	t.Parallel()
	l := maskCaseList(t)
	s := []string{caseSentinel}
	u := caseUntagged{Name: "Atlas", Codes: s}
	values := map[string]any{
		"tagged": caseTagged{s}, "untagged": u, "pointer": &u, "list": []*caseUntagged{&u}, "embedded": struct{ CaseBase }{CaseBase{caseSentinel}},
		"deep":            caseDeep{CaseBase{caseSentinel}, &u, &u, []caseUntagged{u}, map[int]caseUntagged{7: u}},
		"int keys":        map[int]any{1: map[string]any{"CODES": s}},
		"named map":       caseMap{"aPiKeY": caseSentinel},
		"raw JSON":        json.RawMessage(`{"Codes":["` + caseSentinel + `"]}`),
		"JSON in a value": map[string]any{"x": json.RawMessage(`{"APIKEY":"` + caseSentinel + `"}`)},
		"kelvin sign":     map[string]any{"api\u212aey": caseSentinel}, // K: encoding/json folds it to k
		"alias":           map[string]any{"MINE": caseSentinel},
		"condition":       map[string]any{"Value": caseSentinel, "Secret": true},
		"no condition":    map[string]any{"VALUE": caseSentinel},
		"two conditions":  map[string]any{"Value": caseSentinel, "Secret": false, "secret": true},
	}
	for name, v := range values {
		for _, f := range []string{"json", "yaml", "table", "self", "text", "gofmt"} {
			for _, masked := range []bool{false, true} {
				r := runShapeWith(t, l, `{"project":{}}`, masked, func(c *Ctx) error {
					if err := c.Query(`{ project { mine: apiKey } }`, nil, nil); err != nil {
						return err
					}
					return c.Print(v)
				}, "show", "-o", f)
				if strings.Contains(r.stdout+r.stderr, caseSentinel) {
					t.Errorf("%s -o %s (mask mode %v): the secret is printed: %q %s", name, f, masked, r.stdout, r.stderr)
				}
			}
		}
	}
	// A value whose condition says it is no secret prints, in any case.
	r := runShapeWith(t, l, `{}`, false, func(c *Ctx) error {
		return c.Print([]struct {
			Key, Value string
			Secret     bool
		}{{"A", "open", false}, {"B", caseSentinel, true}})
	}, "show", "-o", "json")
	if !strings.Contains(r.stdout, "open") || strings.Contains(r.stdout, caseSentinel) {
		t.Errorf("a conditional secret: %q %s", r.stdout, r.stderr)
	}
	// An error line that holds a printed secret inside a word loses it too:
	// only a value known as secret is cut out there.
	r = runShapeWith(t, l, `{}`, false, func(c *Ctx) error {
		_ = c.Print(u)
		return fmt.Errorf("cannot use key_%s_v2", caseSentinel)
	}, "show", "-o", "json")
	if strings.Contains(r.stderr, caseSentinel) {
		t.Errorf("the error line holds the secret: %s", r.stderr)
	}
}
