// Package orbit is blind test 5's app with every source of a secret, and
// orbit2, the same schema with arguments the app fills.
package orbit

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are orbit, then orbit2 with a flag beside each fill, without one, and
// with every kind of argument filled.
func Lists() []harness.List {
	scalars := map[string]string{"Time": commandspec.ArgTime, "JSON": commandspec.ArgJSON}
	second := func(variant string) harness.List {
		return harness.List{
			Dir: "cmdlist_" + variant,
			Config: commandgen.Config{
				Scalars: scalars,
				Flags:   map[string]commandspec.FlagSetting{commandspec.FlagShowSecrets: {Name: "reveal"}, commandspec.FlagYes: {Name: "force", Everywhere: true}},
			},
			Opts: []commandgen.Option{commandgen.Hook(valued(variant))},
		}
	}
	return []harness.List{{
		Config: commandgen.Config{Scalars: scalars, Naming: commandgen.Naming{Command: commandgen.GroupVerb()}, InputObjects: commandgen.InputObjects{Flatten: commandspec.Ptr(3)}},
		Opts:   []commandgen.Option{commandgen.Hook(shape), commandgen.Hook(secrets), commandgen.Hook(custom)},
	}, second("valued"), second("secret"), second("variants")}
}

func shape(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "orbit", Summary: "Projects, variables and credentials of Orbit"}
	m.Errors.Segment = map[string]int{"NOT_FOUND": commandspec.ExitNotFound, "CONFLICT": commandspec.ExitConflict}
	var errs []error
	for field, name := range map[string]string{
		"variablePage": "variable page", "exportVariables": "variable export", "recoveryCodes": "account codes", "masterKey": "account master-key",
		"me": "account show", "health": "health", "checkPin": "account check-pin", "login": "account login",
		"deploysWithKey": "environment by-key", "search": "search", "importConnection": "connection import",
		"importCredentials": "credential import", "invitePerson": "person invite", "setPin": "project set-pin",
	} {
		errs = append(errs, m.Rename(field, name))
	}
	for field, arg := range map[string]string{"project": "slug", "credential": "id", "search": "text", "deleteProject": "slug", "setPin": "slug", "deleteVariable": "key"} {
		errs = append(errs, m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, arg) }))
	}
	dump := func(code string) commandspec.Format {
		return commandspec.Format{Kind: commandspec.FormatGo, Code: code}
	}
	lines := func(field string) commandspec.Format { return hooks.Template("{{range .}}{{." + field + "}}\n{{end}}") }
	return errors.Join(append(errs,
		m.Edit("variablePage", func(c *commandspec.Command) error {
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes", Max: 2})
		}),
		hooks.Edit(m, "variables", func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Columns: append(commandspec.Columns("key", "value"), commandspec.ColumnFromFunc("RAW", "VariableRaw"))}
		}),
		hooks.Edit(m, "deleteProject", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Delete project {slug}?"}
		}),
		hooks.Edit(m, "deleteVariable", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{} }),
		hooks.Edit(m, "setVariable", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Set {input.key} of {project}?", If: "AsksForKey"}
		}),
		hooks.Edit(m, "login", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Sign {email} in?", If: "WeakPin"}
		}),
		hooks.Define(m, "keys", lines("key"), "variables", "variablePage"),
		hooks.Define(m, "vals", lines("value"), "variables", "variablePage"),
		hooks.Define(m, "tpl", hooks.Template("{{range .}}{{.key}} -> {{.value}}\n{{end}}"), "variables", "variablePage"),
		hooks.Define(m, "kv", hooks.Pairs("", "key", "value"), "variables", "variablePage"),
		hooks.Define(m, "gofmt", dump("VariableDump"), "variables"),
		hooks.Define(m, "gofmt", dump("ProjectDump"), "project"),
	)...)
}

func secrets(m *commandgen.Model) error {
	m.Secrets.Public = []string{"Note.value"}
	m.Secrets.Fields = []string{
		"Variable.value", "Credential.token", "SshKey.privateKey", "Session.token", "Environment.deployKey", "Project.deployKey",
		"Project.pin", "Project.ratio", "Project.meta", "Project.codes", "Project.matrix", "Query.recoveryCodes", "Query.masterKey",
	}
	m.Secrets.When = map[string]string{"Variable.value": "secret"}
	secret := func(field string, args ...string) error {
		return hooks.Edit(m, field, func(c *commandspec.Command) {
			for _, a := range args {
				c.Arg(a).Secret = true
			}
		})
	}
	return errors.Join(
		secret("login", "pin"), secret("checkPin", "pin"), secret("deploysWithKey", "deployKey"), secret("setPin", "pin"),
		secret("setVariable", "input.value"),
		secret("createConnection", "input.auth.pin", "input.auth.tls.privateKey", "input.auth.tls.phrase"),
		secret("importConnection", "input.auth.pin", "input.auth.tls.privateKey", "input.auth.tls.phrase"),
		hooks.Edit(m, "exportVariables", func(c *commandspec.Command) {
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
			c.Output = &commandspec.CommandOutput{
				Default: "dotenv", FormatFlag: "format", FormatShort: "f", Formats: []string{"dotenv", "shell", "plain", "json", "yaml", "table"},
				Define: hooks.KeyValues(map[string]string{
					"dotenv": commandspec.KVDotenv, "shell": commandspec.KVShell, "plain": commandspec.KVPlain, "json": commandspec.KVJSON, "yaml": commandspec.KVYAML,
				}),
			}
		}),
		hooks.Edit(m, "createToken", func(c *commandspec.Command) { c.Secrets, c.Sensitive = commandspec.SecretsShow, true }),
	)
}

// custom adds the commands written in Go, each of which does one thing with a
// secret by the word it is given.
func custom(m *commandgen.Model) error {
	rotate := hooks.Add(m, "credential rotate", "Set a new pin for a person, asking first", commandspec.CustomSpec{
		Positional: []string{"EMAIL"}, DryRun: true, Asks: true,
		Flags: map[string]*commandspec.CustomFlag{
			"pin-stdin": {Type: commandspec.CustomFlagBool, Doc: "read the new pin from stdin"},
			"how":       {Type: commandspec.CustomFlagString, Doc: "ok, exit, err, panic, print, query, confirm"},
		},
	})
	probe := hooks.Add(m, "probe", "Call project get and fail with its answer", commandspec.CustomSpec{Positional: []string{"HOW"}, DryRun: true})
	rotate.Output, probe.Output = &commandspec.CommandOutput{}, &commandspec.CommandOutput{}
	return hooks.Edit(m, "deleteVariable", func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap} })
}

// valued is orbit2: the same schema with arguments the app fills from other
// answers, another mask and renamed flags.
func valued(variant string) func(m *commandgen.Model) error {
	return func(m *commandgen.Model) error {
		m.App = commandspec.App{Name: "orbit2", Summary: "Orbit, with values"}
		m.Secrets.Mask = "***"
		m.Secrets.Fields = []string{"Variable.value", "Credential.token", "SshKey.privateKey", "Session.token", "Project.deployKey", "Environment.deployKey", "Query.masterKey"}
		m.Secrets.Public = []string{"Note.value"}
		errs := []error{
			m.Document("AtlasKey", `{ project(slug: "atlas") { deployKey } }`), m.Document("Master", "{ masterKey }"),
			m.Fill(m.Field("deploysWithKey"), "deployKey", "DeployKey"),
		}
		if variant != "secret" {
			m.Field("deploysWithKey").Arg("deployKey").Flag = "project-key"
		}
		if variant != "variants" {
			errs = append(errs, m.Fill(m.Field("checkPin"), "pin", "Pin"))
			m.Field("checkPin").Arg("pin").Flag = "pin"
			return errors.Join(errs...)
		}
		for field, arg := range map[string]string{"login": "pin", "setPin": "pin", "createConnection": "input.name"} {
			flag := m.Field(field).Arg(arg).Flag
			errs = append(errs, m.Fill(m.Field(field), arg, "Who"))
			m.Field(field).Arg(arg).Flag = flag
		}
		m.Field("setPin").Arg("pin").File = true
		m.Field("checkPin").Arg("pin").Default = "HOOK-DEFAULT"
		errs = append(errs, m.Fill(m.Field("importCredentials"), "payload", "Payload"))
		m.Field("importCredentials").Arg("payload").Flag = "payload"
		return errors.Join(errs...)
	}
}
