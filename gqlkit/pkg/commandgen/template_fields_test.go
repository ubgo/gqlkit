package commandgen

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The generated code writes the list's fields one by one, named in
// template/commands.tmpl. A field added to List, Command or Arg and not
// to the template is lost in the generated code: List.GroupSummaries was,
// until this test, so cmdlist.List() differed from the model the hooks
// built. Every exported field must be written; Commands and Args are
// written by their own loops.
func TestTemplateWritesEveryField(t *testing.T) {
	t.Parallel()
	b, err := templateFS.ReadFile("template/commands.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := string(b)
	loops := map[string]bool{"Commands": true, "Args": true}
	for _, typ := range []reflect.Type{reflect.TypeFor[commandspec.List](), reflect.TypeFor[commandspec.Command](), reflect.TypeFor[commandspec.Arg]()} {
		for i := range typ.NumField() {
			f := typ.Field(i)
			if !f.IsExported() || loops[f.Name] {
				continue
			}
			if !strings.Contains(tmpl, `{{field "`+f.Name+`"`) && !strings.Contains(tmpl, `{{fieldAny "`+f.Name+`"`) {
				t.Errorf("%s.%s is not written by template/commands.tmpl", typ.Name(), f.Name)
			}
		}
	}
}
