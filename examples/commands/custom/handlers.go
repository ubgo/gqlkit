package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"

	"examples/commands/custom/names"
)

// webBase is where the widgets web app shows a widget.
const webBase = "https://widgets.example.com/w/"

// origin is one value and where it came from (commands.ValueFrom*).
type origin struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}

// whereabouts is what whereami prints.
type whereabouts struct {
	Workspace     origin `json:"workspace"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	Project       origin `json:"project"`
}

// whereami prints the workspace and project the other commands would use,
// with the source of each, and the workspace's name from the API.
// ds:def id=custom-whereami-mbdsmfs7
func whereami(c *commands.Ctx) error {
	var w whereabouts
	for _, v := range []struct {
		name string
		into *origin
	}{{names.ValueWorkspace, &w.Workspace}, {names.ValueProject, &w.Project}} {
		value, source, err := c.Value(v.name)
		if err != nil {
			return err
		}
		*v.into = origin{Value: value, Source: source}
	}
	if !c.DryRun() && w.Workspace.Value != "" {
		var answer struct{ Workspace *struct{ Name string } }
		doc := "query($id: ID!) { workspace(id: $id) { name } }"
		if err := c.Query(doc, map[string]any{"id": w.Workspace.Value}, &answer); err != nil {
			return err
		}
		if answer.Workspace != nil {
			w.WorkspaceName = answer.Workspace.Name
		}
	}
	return c.Print(w)
}

// widget is a widget as the API answers it.
type widget struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Color     string  `json:"color"`
	PaintedBy *string `json:"paintedBy"`
}

// shown is a widget with its web address.
type shown struct {
	widget
	URL string `json:"url"`
}

// showWidget replaces the generated `widget show`: it runs the original
// operation (calling the replaced name with nil vars sends the run's own
// arguments, checked before the handler ran) and adds the address. ID is
// required, so c.Args[0] is there, given as the word or as --id.
// ds:def id=custom-showwidget-wubjchvn
func showWidget(c *commands.Ctx) error {
	res, err := c.Call(names.CommandShow, nil)
	var e *commands.Error
	if errors.As(err, &e) && e.Code == commandspec.CodeNotFound { // a null answer: exit 5
		return commands.Exit(commandspec.ExitNotFound, commandspec.CodeNotFound, "no widget "+c.Args[0])
	}
	if err != nil || res == nil { // res is nil on --dry-run
		return err
	}
	var w widget
	if err := res.Decode(&w); err != nil {
		return err
	}
	return c.Print(shown{widget: w, URL: webBase + w.ID})
}

// widgetExists answers with its exit code only, for scripts:
// `widgets widget exists w1 && ...`.
// ds:def id=custom-widgetexists-f7n2ddwx
func widgetExists(c *commands.Ctx) error {
	if len(c.Args) != 1 {
		return usage("widget exists takes one widget id")
	}
	ws, err := c.RequireValue(names.ValueWorkspace)
	if err != nil || c.DryRun() {
		return err
	}
	var answer struct{ Widget *struct{ ID string } }
	doc := "query($workspaceId: ID!, $id: ID!) { widget(workspaceId: $workspaceId, id: $id) { id } }"
	if err := c.Query(doc, map[string]any{"workspaceId": ws, "id": c.Args[0]}, &answer); err != nil {
		return err
	}
	if answer.Widget == nil {
		return commands.SilentExit(commandspec.ExitNotFound)
	}
	return nil
}

// rotation is what rotate-key prints.
type rotation struct {
	Widget    string `json:"widget"`
	RotatedAt string `json:"rotatedAt"`
	Command   string `json:"command"`
}

// rotateKey reads a new key (stdin or a no-echo prompt, never argv), asks
// before changing anything, and sets it through the generated command.
// ds:def id=custom-rotatekey-389qb98a
func rotateKey(c *commands.Ctx) error {
	if len(c.Args) != 1 {
		return usage("widget rotate-key takes one widget id")
	}
	if c.IsTerminal() {
		if _, err := fmt.Fprintln(c.Stderr, "The old key stops working at once."); err != nil {
			return err
		}
	}
	key, err := c.ReadSecret("New key:", names.FlagKeyStdin)
	if err != nil {
		return err
	}
	if err := c.Confirm(fmt.Sprintf("Rotate the key of widget %s?", c.Args[0])); err != nil {
		return err
	}
	res, err := c.Call(names.CommandSetKey, map[string]any{"id": c.Args[0], "key": key})
	if err != nil || res == nil { // res is nil on --dry-run
		return err
	}
	if err := res.Partial(); err != nil { // an error beside the answer: do not say it was rotated
		return err
	}
	return c.Print(rotation{Widget: c.Args[0], RotatedAt: c.Now().UTC().Format(time.RFC3339), Command: c.Name()})
}

// execProgram runs the program after -- with the workspace and project
// in its environment, and ends with the program's exit code.
// ds:def id=custom-execprogram-une5amye
func execProgram(c *commands.Ctx) error {
	if len(c.Passthrough) == 0 {
		return usage("exec needs a program after --")
	}
	ws, err := c.RequireValue(names.ValueWorkspace)
	if err != nil {
		return err
	}
	project, err := c.RequireValue(names.ValueProject)
	if err != nil {
		return err
	}
	if c.DryRun() {
		return c.Print(map[string]any{"run": c.Passthrough, envWorkspace: ws, envProject: project})
	}
	cmd := exec.CommandContext(c.Context, c.Passthrough[0], c.Passthrough[1:]...)
	cmd.Env = append(os.Environ(), envWorkspace+"="+ws, envProject+"="+project)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	return commands.PassExit(cmd.Run())
}

// deleteWidget wraps the generated `widget delete`: the runner has
// checked its arguments and asked its confirmation before the wrapper
// runs, and next sends the request.
// ds:def id=custom-deletewidget-nq7jstpu
func deleteWidget(c *commands.Ctx, next func() (*commands.Result, error)) (*commands.Result, error) {
	if c.DryRun() {
		return next()
	}
	if _, err := fmt.Fprintf(c.Stderr, "deleting widget %s\n", c.Args[0]); err != nil {
		return nil, err
	}
	res, err := next()
	if err != nil {
		return nil, err
	}
	_, err = fmt.Fprintf(c.Stderr, "deleted widget %s\n", c.Args[0])
	return res, err
}
