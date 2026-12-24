package vault_test

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/vault"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/vault/cmdlist"
)

// What stands behind the root flags.
const (
	envProject     = "VAULT_PROJECT"
	envEnvironment = "VAULT_ENV"
)

const (
	typed = "velvet-anchor"
	token = "tok-sentinel-vault"
)

func TestMain(m *testing.M) {
	h.Main(scenario())
	os.Exit(m.Run())
}

func TestScenario(t *testing.T) { h.Play(t, scenario()) }

func scenario() *h.Scenario {
	return &h.Scenario{
		Name: "vault", App: "vault", List: vault.Lists()[0], Mount: mount, Resolve: resolve, Complete: true, Token: token,
		InSecrets:  map[string]string{"typed": typed},
		OutSecrets: map[string]string{"db": dbValue, "mail": mailValue, "key": newKey},
		Steps:      slices.Concat(reading(), changing(), exporting(), programs(), scopes(), raw()),
	}
}

func TestSameEachTime(t *testing.T) { vault.Lists()[0].Same(t, 8) }

func mount(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	root.PersistentFlags().StringP("project", "p", "", "the project (also "+envProject+")")
	root.PersistentFlags().StringP("env", "e", "", "the environment (also "+envEnvironment+"; default dev)")
	a := app{r}
	return cmdlist.Mount(root, cmdlist.Code{
		ProjectID: a.projectID, ProjectName: a.projectName, EnvironmentID: a.environmentID, EnvironmentName: a.environmentName,
		Replaces:   func(in cmdlist.VarImportArgs) bool { return *in.Mode == cmdlist.ImportModeReplace },
		RunCommand: a.run, ComposeCommand: a.compose, StatusCommand: a.status,
	}, o)
}

type app struct{ r *h.Run }

// project is the project in use. Every function below asks for it; one
// request answers them all.
func (a app) project(c *commands.Ctx) (*cmdlist.ScopeResultProjectBySlug, error) {
	slug := cmp.Or(c.RootFlag("project"), a.r.Env(envProject))
	if slug == "" {
		return nil, fmt.Errorf("pass --project or set %s: %w", envProject, commands.ErrNotSet)
	}
	found, err := commands.Lookup(c, cmdlist.ScopeOp, cmdlist.ScopeVars{Slug: slug})
	if err != nil {
		return nil, err
	}
	if found.ProjectBySlug == nil {
		return nil, commands.Exit(commands.ExitNotFound, commands.CodeNotFound, "no project "+slug)
	}
	return found.ProjectBySlug, nil
}

func (a app) environment(c *commands.Ctx) (cmdlist.ScopeResultProjectBySlugEnvironments, error) {
	name := cmp.Or(c.RootFlag("env"), a.r.Env(envEnvironment), "dev")
	p, err := a.project(c)
	if err != nil {
		return cmdlist.ScopeResultProjectBySlugEnvironments{}, err
	}
	for _, e := range p.Environments {
		if e.Name == name {
			return e, nil
		}
	}
	return cmdlist.ScopeResultProjectBySlugEnvironments{}, commands.Exit(commands.ExitNotFound, commands.CodeNotFound, "no environment "+name+" in "+p.Name)
}

func (a app) projectID(c *commands.Ctx) (commands.ID, error) {
	p, err := a.project(c)
	if err != nil {
		return "", err
	}
	return p.ID, nil
}

func (a app) projectName(c *commands.Ctx) (string, error) {
	p, err := a.project(c)
	if err != nil {
		return "", err
	}
	return p.Name, nil
}

func (a app) environmentID(c *commands.Ctx) (commands.ID, error) {
	e, err := a.environment(c)
	return e.ID, err
}

func (a app) environmentName(c *commands.Ctx) (string, error) {
	e, err := a.environment(c)
	return e.Name, err
}

// variables are KEY=value for a program, with the real values.
func (a app) variables(c *commands.Ctx, only []string) ([]string, error) {
	project, err := a.projectID(c)
	if err != nil {
		return nil, err
	}
	environment, err := a.environmentID(c)
	if err != nil {
		return nil, err
	}
	rows, err := commands.Do(c, cmdlist.ExportOp, cmdlist.ExportVars{ProjectID: project, EnvironmentID: environment})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, v := range rows {
		if len(only) == 0 || slices.Contains(only, v.Key) {
			out = append(out, v.Key+"="+v.Value.Reveal())
		}
	}
	if len(only) > 0 && len(out) < len(only) {
		return nil, commands.Exit(commands.ExitNotFound, commands.CodeNotFound, "not every key of --only is there")
	}
	return out, nil
}

// run prints the program it would start and what it would give it. The program
// "fail" ends with 9, and "sh" runs, as the guide shows it.
func (a app) run(c *commands.Ctx, in cmdlist.RunInput) error {
	if len(in.Passthrough) == 0 {
		return commands.Missing("a program after --")
	}
	env, err := a.variables(c, in.Only)
	if err != nil {
		return err
	}
	switch in.Passthrough[0] {
	case "fail":
		return commands.SilentExit(9)
	case "sh":
		cmd := exec.CommandContext(c.Context, "sh", in.Passthrough[1:]...)
		cmd.Env = append(os.Environ(), env...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
		return commands.PassExit(cmd.Run())
	}
	_, err = fmt.Fprintf(c.Stdout, "%s\n%s\n", strings.Join(env, "\n"), strings.Join(in.Passthrough, "|"))
	return err
}

func (a app) compose(c *commands.Ctx, in cmdlist.ComposeInput) error {
	env, err := a.variables(c, nil)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Stdout, "%s: service %q, detached %t, %d variables, %q\n", in.File, in.Service, in.Detach, len(env), in.Passthrough)
	return err
}

type where struct {
	Project     string `json:"project"`
	Environment string `json:"environment"`
}

func (a app) status(c *commands.Ctx, _ cmdlist.StatusInput) error {
	project, err := a.projectName(c)
	if err != nil {
		return err
	}
	environment, err := a.environmentName(c)
	if err != nil {
		return err
	}
	return commands.Print(c, where{project, environment})
}
