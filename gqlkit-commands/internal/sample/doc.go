// Package sample is a whole small command line, acme: the schema, the app's
// own Go (columns) and, in cmdlist, the package commandgen writes for
// it. It is the contract between the generator and this library.
//
// The hooks behind cmdlist, in the words of commandgen.Model:
//
//	App "acme", "Widgets of a workspace"; Naming GroupVerb; Scalars Time: time
//	RootFlags "project", "workspace"
//	Flags: yes is on every command (Everywhere)
//	InputObjects: the fields of an object become flags one level deep, an
//	  object's prefix is left out ("--name"), a nested object's is kept
//	  ("--style-width")
//	Lists: enum lists split at commas, text lists do not
//
//	Rename   viewer "whoami", variables "variable list", setVariable
//	         "variable set", importVariables "variable import", renderReport
//	         "report render"
//	Groups   variable: aliases variables, var; runs its list
//	         summaries: event "What happened", job "Background jobs", report
//	         "Reports", variable "Variables of a project", widget "Widgets"
//	Add      "variable export": the operation of variables a second time
//	Position widget get/delete/share id, variable set key, report render id
//	FillAll  workspaceId "WorkspaceID", projectId "ProjectID"
//	Fill     environmentId "EnvironmentID", with the flag "environment,e"
//	FillWhenGiven widgets filter.teamId "TeamID"
//	Fill     events filter.workspaceId "WorkspaceID": the filter is always sent
//	Fill     createWidget input.workspaceId "WorkspaceID"
//	Set      createWidget input.source "cli"
//	Default  shareWidget days 7
//	Secret   setVariable value, createWidget input.signingKey,
//	         importVariables items.value
//	Bool     shareWidget visibility: --public is PUBLIC, --public=false PRIVATE
//	File     shareWidget note: --note-file
//	Invert   shareWidget silent: --notify
//	Confirm  deleteWidget "Delete {id} from {workspace}?", With workspace
//	         "WorkspaceName", If "IsLive"
//	Confirm  importVariables "Replace every variable?", If "ReplacesAll"
//	Confirm  shareWidget "Share {id}?"
//	Page     widgets relay (Max 250), jobs offset (Max 200,
//	         Total page.total), events cursor
//	         (page.limit, page.after), reports page
//	Output   widget get: template "card"; widget list: a Go column and the Go
//	         format "markdown"; variable export: key-value formats with the
//	         flag "format,f", secrets shown, sensitive
//	Secrets  User.apiToken; Variable.value when secret
//	Errors   Exact WIDGET_LOCKED 70 "locked"; Prefix AUTH_ 3; Segment
//	         NOT_FOUND 5
//	Wrap     "whoami"
//	Add      "init [DIR]" --force --name, DryRun, Asks
//	Add      "run -- COMMAND" --keep-env, Passthrough
//	Add      "status", Output
//
// How a command is written, top to bottom:
//
//   - One file per group, root_gen.go for commands without one; commands in the
//     order of their names, formats too.
//   - The operation, then the flags in the order of the schema's arguments: an
//     object's JSON flag, then the flags of its fields. An argument the app
//     fills or sets has no flag. --limit and --all stand where the page size
//     does when that is called limit, else last.
//   - In Run, first what the person gives, in the same order, with the checks
//     of required arguments and input objects; then Set and Default values;
//     then the fills, which may send a lookup; an empty line; the question;
//     the request.
//   - Every name has a suffix, so none can be a Go keyword or a name of the
//     code around it: nameFlag, idValue, inputObject, workspaceWord,
//     widgetGetCommand, widgetGroup, widgetDeleteDefaults. An input type has
//     checkStyleInput and, for a condition, StyleInputValue and
//     defaultStyleInput.
//   - An optional object is sent when Given; with a filled field, always.
//     MayLack stands before Check for a required field that has a flag and is
//     filled when nobody gives it; "if !x.Has(path)" stands around its fill.
package sample
