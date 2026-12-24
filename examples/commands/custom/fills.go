package main

import (
	"fmt"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"

	"examples/commands/custom/cmdlist"
)

// workspaceID gives workspaceId to every command that takes one: the flag,
// then the environment, then the workspace of the API key.
// ds:def id=custom-workspaceid-v4vahuf8
func (a *app) workspaceID(c *commands.Ctx) (commands.ID, error) {
	if ws := c.RootFlag("workspace"); ws != "" {
		return commands.ID(ws), nil
	}
	if ws := a.getenv(envWorkspace); ws != "" {
		return commands.ID(ws), nil
	}
	key, err := commands.Lookup(c, cmdlist.KeyWorkspaceOp, cmdlist.KeyWorkspaceVars{})
	return key.CurrentAccessKey.WorkspaceID, err
}

// projectID turns the slug of --project into the id the API wants.
// ds:def id=custom-projectid-84v74mxs
func (a *app) projectID(c *commands.Ctx) (commands.ID, error) {
	ws, err := a.workspaceID(c)
	if err != nil {
		return "", err
	}
	slug := c.RootFlag("project")
	found, err := commands.Lookup(c, cmdlist.ProjectBySlugOp, cmdlist.ProjectBySlugVars{WorkspaceID: ws, Slug: slug})
	switch {
	case err != nil:
		return "", err
	case found.ProjectBySlug == nil:
		return "", commands.Exit(commands.ExitNotFound, commands.CodeNotFound, fmt.Sprintf("no project %s in workspace %s", slug, ws))
	}
	return found.ProjectBySlug.ID, nil
}

// me gives paintedBy, the person signed in.
func me(c *commands.Ctx) (commands.ID, error) {
	who, err := commands.Lookup(c, cmdlist.ViewerOp, cmdlist.ViewerVars{})
	return who.Me.ID, err
}

// workspaceTitle is the workspace in a question: its name, or its id where it
// has none.
func (a *app) workspaceTitle(c *commands.Ctx) (string, error) {
	ws, err := a.workspaceID(c)
	if err != nil {
		return "", err
	}
	found, err := commands.Lookup(c, cmdlist.WorkspaceNameOp, cmdlist.WorkspaceNameVars{ID: ws})
	if err != nil || found.Workspace == nil {
		return string(ws), err
	}
	return found.Workspace.Name, nil
}
