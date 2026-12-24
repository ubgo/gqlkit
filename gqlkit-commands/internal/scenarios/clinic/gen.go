// Package clinic is blind test 5's app of the agent tasks: switches that send
// something else, a file, defaults, questions with a condition, two paging
// styles and a list of input objects.
package clinic

import (
	"errors"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// exitClosed is clinic's own exit: the clinic is closed.
const exitClosed = 71

// Lists are the app's generated packages.
func Lists() []harness.List {
	return []harness.List{{
		Config: commandgen.Config{
			Scalars: map[string]string{"Time": commandspec.ArgTime}, Naming: commandgen.Naming{Command: commandgen.GroupVerb()},
			InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(2)},
		},
		Opts: []commandgen.Option{commandgen.Hook(hook)},
	}}
}

func hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "clinic", Summary: "Visits, pets and owners of a vet clinic"}
	var errs []error
	for field, name := range map[string]string{
		"whoami": "whoami", "stats": "report", "planVisit": "visit plan", "tagPets": "pet tag", "cancelVisits": "visit cancel",
		"recordDoses": "visit doses", "attachLetter": "visit letter", "resetPortalPhrase": "owner reset-phrase", "purgeVisits": "visit purge",
	} {
		errs = append(errs, m.Rename(field, name))
	}
	errs = append(errs,
		m.Document("Mine", "{ whoami { id } }"),
		m.FillAll("clinicId", "ClinicID"),
		m.Edit("visits", func(c *commandspec.Command) error {
			c.Aliases = []string{"ls"}
			c.Examples = []string{"clinic visit list --since 7d --state done,no_show", "clinic visit list --all --jq length"}
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: "next", Items: "items", Max: 2})
		}),
		m.Edit("pets", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"})
		}),
		m.Edit("visit", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("tagPets", func(c *commandspec.Command) error {
			c.Arg("replace").Bool = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
			return m.Positional(c, "tag", "petIds...")
		}),
		m.Edit("cancelVisits", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Cancel {ids}?", If: "MoreThanTwo"}
			c.Arg("notify").Invert = &commandspec.Invert{Flag: "quiet"}
			return m.Positional(c, "ids...")
		}),
		m.Edit("attachLetter", func(c *commandspec.Command) error {
			c.Arg("text").File = true
			return m.Positional(c, "visitId")
		}),
		m.Edit("resetPortalPhrase", func(c *commandspec.Command) error {
			c.Arg("phrase").Secret = true
			return m.Positional(c, "ownerId")
		}),
		hooks.Edit(m, "purgeVisits", func(c *commandspec.Command) {
			c.Arg("dryRun").Invert = &commandspec.Invert{Flag: "really"}
			c.Confirm = &commandspec.Confirm{Message: "Remove visits before {before}?", If: "Really"}
		}),
		hooks.Edit(m, "createPet", func(c *commandspec.Command) { c.Arg("input.insurance.pin").Secret = true }),
		hooks.Edit(m, "stats", func(c *commandspec.Command) { c.Output = &commandspec.CommandOutput{Default: "yaml"} }),
	)
	for _, c := range m.Commands {
		if a := c.Arg("clinicId"); a != nil {
			a.Flag, a.Short, a.Doc = "clinic", "c", "clinic id"
		}
	}
	m.Groups = map[string][]string{"visit": {"v"}}
	m.Secrets.Fields = []string{"Visit.accessCode", "Owner.portalPhrase"}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.Exact = map[string]int{"clinic.CLOSED": exitClosed}
	m.Errors.Exits = map[string]string{strconv.Itoa(exitClosed): "clinic_closed"}
	return errors.Join(errs...)
}
