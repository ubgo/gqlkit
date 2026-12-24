// Package asks is blind test 9's app of what a question says: of a value nobody
// looked up yet, of defaults at every depth, and of a secret.
package asks

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{Config: hooks.Config(2, map[string]string{"Long": commandspec.ArgInt}), Opts: []commandgen.Option{commandgen.Hook(hook), commandgen.Hook(plans)}}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "asks", Summary: "What a question says"}
	m.RootFlags = []string{"slug"}
	errs := []error{m.Document("BySlug", "query($slug: String!) { by(slug: $slug) { id } }"), m.Document("Myself", "{ me { id } }")}
	errs = append(errs, hooks.Renames(m, map[string]string{
		"rm": "rm", "purge": "purge", "keep": "keep", "wipe": "wipe", "planFree": "plan free", "planSet": "plan set", "planNeeds": "plan needs", "planWhole": "plan whole", "tune": "tune", "tuneBare": "tune-bare",
	})...)
	m.Field("by").Arg("slug").Flag = "of" // the app has --slug on every command
	// rm asks where n is 4, rm-shown always, and shows the id.
	shown, err := m.Copy(m.Field("rm"), "rm-shown")
	errs = append(errs, err)
	for _, c := range []*commandspec.Command{m.Field("rm"), shown} {
		c.Confirm = &commandspec.Confirm{Message: "Remove {id}?"}
		errs = append(errs, m.Fill(c, "id", "BySlug"), m.Fill(c, "i.org", "OrgID"))
		c.Arg("id").Flag, c.Arg("i.org").Flag = "id", "org"
		c.Arg("i.force").Default, c.Arg("i.n").Default = false, 5 // the fill of i.org sends i every time
	}
	m.Field("rm").Confirm.If = "NIsFour"
	keep := m.Field("keep")
	keep.Arg("phrase").Secret, keep.Arg("in.pin").Secret, keep.Arg("body").File = true, true, true
	keep.Confirm = &commandspec.Confirm{Message: "T {tags} B {body} N {n} on {on} ref {ref}?"}
	return errors.Join(errs...)
}

// plans are questions over switches and over objects with defaults.
func plans(m *commandgen.Model) error {
	for _, field := range []string{"planFree", "planSet", "planNeeds", "planWhole"} {
		c, at := m.Field(field), ""
		if field == "planWhole" {
			at = "o."
		}
		c.Arg(at + "apply").Invert = &commandspec.Invert{Flag: "preview"}
		c.Arg(at + "mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "REPLACE", False: "MERGE"}
		c.Confirm = &commandspec.Confirm{Message: "apply {" + at + "apply} mode {" + at + "mode}?"}
	}
	for _, field := range []string{"tune", "tuneBare"} {
		m.Field(field).Confirm = &commandspec.Confirm{Message: "n {in.n} wide {in.scope.wide} name {in.name}?"}
	}
	return nil
}
