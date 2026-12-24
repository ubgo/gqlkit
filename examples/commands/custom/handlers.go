package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"

	"examples/commands/custom/cmdlist"
)

// widgetURL is the column WEB of widget list.
func widgetURL(row cmdlist.WidgetListRow) string {
	return "https://widgets.example.com/w/" + string(row.ID)
}

// aroundDelete runs around the generated `widget delete`: its arguments are
// checked and its question is answered before this runs, and next sends the
// request and prints the answer.
// ds:def id=custom-arounddelete-nq7jstpu
func aroundDelete(c *commands.Ctx, args cmdlist.WidgetDeleteArgs, next func() error) error {
	if err := next(); err != nil {
		return err // commands.ErrDryRun too
	}
	_, err := fmt.Fprintf(c.Stderr, "deleted widget %s; its reports stay for 30 days\n", args.ID)
	return err
}

// whereabouts is what whereami prints.
type whereabouts struct {
	Workspace     commands.ID `json:"workspace"`
	WorkspaceName string      `json:"workspaceName"`
	Project       string      `json:"project"`
}

// whereami shows the workspace and project the other commands use.
// ds:def id=custom-whereami-mbdsmfs7
func (a *app) whereami(c *commands.Ctx, _ cmdlist.WhereamiInput) error {
	ws, err := a.workspaceID(c)
	if err != nil {
		return err
	}
	name, err := a.workspaceTitle(c)
	if err != nil {
		return err
	}
	return commands.Print(c, whereabouts{Workspace: ws, WorkspaceName: name, Project: c.RootFlag("project")})
}

// widgetExists answers with its exit code only, for scripts:
// `widgets widget exists w1 && ...`.
// ds:def id=custom-widgetexists-f7n2ddwx
func (a *app) widgetExists(c *commands.Ctx, in cmdlist.WidgetExistsInput) error {
	ws, err := a.workspaceID(c)
	if err != nil {
		return err
	}
	// The request of the generated `widget get`. No such widget is an error
	// with exit 5.
	_, err = commands.Do(c, cmdlist.WidgetGetOp, cmdlist.WidgetGetVars{WorkspaceID: ws, ID: commands.ID(in.ID)})
	var e *commands.Error
	if errors.As(err, &e) && e.Exit == commands.ExitNotFound {
		return commands.SilentExit(commands.ExitNotFound)
	}
	return err
}

// rotation is what rotate-key prints.
type rotation struct {
	Widget    string `json:"widget"`
	RotatedAt string `json:"rotatedAt"`
}

// rotateKey reads a new key (stdin, or a prompt that shows nothing typed, never
// the command line), asks, and sets it with the request of `widget set-key`.
// ds:def id=custom-rotatekey-389qb98a
func (a *app) rotateKey(c *commands.Ctx, in cmdlist.WidgetRotateKeyInput) error {
	key, err := c.ReadSecret("New key:", in.KeyStdin)
	if err != nil {
		return err
	}
	ws, err := a.workspaceID(c)
	if err != nil {
		return err
	}
	if err := c.Confirm("Rotate the key of widget " + in.ID + "? The old one stops working at once."); err != nil {
		return err
	}
	vars := cmdlist.WidgetSetKeyVars{WorkspaceID: ws, ID: commands.ID(in.ID), Key: key}
	if _, err := commands.Do(c, cmdlist.WidgetSetKeyOp, vars); err != nil {
		return err // on a dry run commands.ErrDryRun: it ends with exit 0
	}
	return commands.Print(c, rotation{Widget: in.ID, RotatedAt: c.Now().UTC().Format(time.RFC3339)})
}

// key is a widget's signing key.
func (a *app) key(c *commands.Ctx, id string) (commands.Secret, error) {
	ws, err := a.workspaceID(c)
	if err != nil {
		return commands.Secret{}, err
	}
	found, err := commands.Do(c, cmdlist.WidgetKeyOp, cmdlist.WidgetKeyVars{WorkspaceID: ws, ID: commands.ID(id)})
	return found.Key, err
}

// widgetEnv prints the key for a person or a shell. Show gives its text, or the
// mask where Options.MaskSecrets is on.
// ds:def id=custom-widgetenv-wubjchvn
func (a *app) widgetEnv(c *commands.Ctx, in cmdlist.WidgetEnvInput) error {
	key, err := a.key(c, in.ID)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Stdout, "WIDGET_KEY=%s\n", c.Show(key))
	return err
}

// exec runs the program after -- with the widget's key in its environment, and
// ends with the program's exit code. Reveal is the real text: the program needs
// it, and nothing is printed.
// ds:def id=custom-exec-une5amye
func (a *app) exec(c *commands.Ctx, in cmdlist.ExecInput) error {
	if len(in.Passthrough) == 0 {
		return commands.Missing("a program after --")
	}
	key, err := a.key(c, in.ID)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(c.Context, in.Passthrough[0], in.Passthrough[1:]...)
	cmd.Env = append(os.Environ(), "WIDGET_KEY="+key.Reveal())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	return commands.PassExit(cmd.Run())
}
