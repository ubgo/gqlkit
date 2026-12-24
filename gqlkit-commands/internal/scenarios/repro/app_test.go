package repro_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/repro"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/repro/cmdlist"
	four "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/repro/cmdlist_four"
)

const (
	account = "linden-creek"
	pin     = "juniper-lane"
)

func TestScenario(t *testing.T) {
	h.Play(t, &h.Scenario{
		Name: "round7-repro", App: "repro", List: repro.Lists()[0], Mount: mount,
		Root: func(root *cobra.Command) {
			login := &cobra.Command{Use: "sign-in", Short: "Sign in", Run: func(*cobra.Command, []string) {}}
			login.Flags().String("team", "", "team")
			login.Flags().Bool("web", false, "in the browser")
			login.Flags().Bool("code", false, "with a code")
			_ = login.MarkFlagRequired("team")
			login.MarkFlagsMutuallyExclusive("web", "code")
			root.AddCommand(login)
		},
		Resolve: Resolve(), InSecrets: map[string]string{"pin": pin}, OutSecrets: map[string]string{"account": account}, Token: "tok-sentinel-r7p",
		Probes: reproProbes(), Steps: slices.Concat(reproSteps(), reproInputs()),
	}, &h.Scenario{Name: "round7-repro-four", App: "repro", List: repro.Lists()[1], Mount: atMostFour, Resolve: Resolve(), Token: "tok-sentinel-r7p", Steps: []h.Step{
		h.Ln("ok: two rows a page", "rows --limit 3 --jq length").Exits(0).Sends(`"limit":2`, `"limit":1`),
	}})
}

func mount(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
	root.PersistentFlags().String("project", "web", "project slug")
	return cmdlist.Mount(root, code(), o)
}

// inOrg is an app every command of which needs --org.
func inOrg(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	root.PersistentFlags().String("org", "", "organisation")
	_ = root.MarkPersistentFlagRequired("org")
	return mount(root, o, r)
}

// atMostFour collects four rows at most, two a page.
func atMostFour(root *cobra.Command, o commands.Options, _ *h.Run) (h.Executor, error) {
	return four.Mount(root, four.Code{}, o)
}

func code() cmdlist.Code {
	return cmdlist.Code{
		Project: func(c *commands.Ctx) (commands.ID, error) { return commands.ID(c.RootFlag("project")), nil },
		Mine: func(c *commands.Ctx) (commands.ID, error) {
			me, err := commands.Lookup(c, cmdlist.MeOp, cmdlist.MeVars{})
			if err != nil {
				return "", err
			}
			return *me, nil
		},
		Production: func(a cmdlist.DeployArgs) bool { return *a.Env == "PROD" },
		MakesOwner: func(a cmdlist.SetRolesArgs) bool { return slices.Contains(a.Roles, "owner") },
		InDollars: func(a cmdlist.CreateArgs) bool {
			price, _ := a.Input.Price.Get()
			currency, _ := price.Currency.Get()
			return currency == "USD"
		},
		OverTCP: func(a cmdlist.PortsArgs) bool {
			return slices.ContainsFunc(a.P, func(p cmdlist.Port) bool { proto, _ := p.Proto.Get(); return proto == "tcp" })
		},
		Everything: func(a cmdlist.PurgeArgs) bool { return len(a.Ids) == 0 },
		SweepCommand: func(c *commands.Ctx, in cmdlist.SweepInput) error {
			_, _ = fmt.Fprintf(c.Stderr, "reason=%q keep=%d age=%v scope=%q\n", in.Reason, in.Keep, in.Age, in.Scope)
			_, err := commands.Do(c, cmdlist.SweepOp, cmdlist.SweepVars{ID: commands.ID(in.ID)})
			return err
		},
		ReportCommand: func(c *commands.Ctx, in cmdlist.ReportInput) error {
			return commands.Print(c, []map[string]int{{in.Key: 7, "ok": 2}})
		},
		LateCommand: func(c *commands.Ctx, _ cmdlist.LateInput) error {
			var none []string
			return errors.Join(commands.Print(c, none), commands.Print(c, map[string][]string{"late": none}), commands.Print(c, []string{}))
		},
		UsesCommand: func(c *commands.Ctx, _ cmdlist.UsesInput) error {
			x, err := commands.Do(c, cmdlist.AccountOp, cmdlist.AccountVars{})
			if err != nil {
				return err
			}
			return errors.Join(commands.Print(c, map[string]commands.Secret{"last": *x.Token}), commands.Print(c, map[commands.Secret]int{*x.Token: 3}))
		},
		KeepPinCommand: keepPin,
		GoTypesCommand: goTypes,
	}
}

// keepPin sends a secret in each place an operation has for one.
func keepPin(c *commands.Ctx, in cmdlist.KeepPinInput) error {
	secret := c.MarkSecret(pin)
	vars := map[string]cmdlist.StoreVars{
		"struct": {In: &cmdlist.Creds{Title: commands.Some("t"), Pin: commands.Some(secret)}}, "text": {Pin: &secret},
		// A place that is no secret's: the text is known all the same.
		"title": {In: &cmdlist.Creds{Title: commands.Some(secret.Reveal())}}, "json": {Creds: json.RawMessage(`{"pin":"` + secret.Reveal() + `"}`)},
	}[in.Way]
	_, err := commands.Do(c, cmdlist.StoreOp, vars)
	return err
}

// goTypes sends the values of an app's own types.
func goTypes(c *commands.Ctx, in cmdlist.GoTypesInput) error {
	var err error
	switch in.Way {
	case "enum":
		_, err = commands.Do(c, cmdlist.InviteOp, cmdlist.InviteVars{Role: cmdlist.RoleAdmin})
	case "pointer":
		_, err = commands.Do(c, cmdlist.SizeOp, cmdlist.SizeVars{N: commands.Ptr(5)})
	case "struct":
		_, err = commands.Do(c, cmdlist.KeepOp, cmdlist.KeepVars{In: cmdlist.Draft{Title: "a"}})
	default:
		_, err = commands.Do(c, cmdlist.NoteOp, cmdlist.NoteVars{Text: string(cmdlist.RoleAdmin)})
	}
	return err
}
