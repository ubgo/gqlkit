// Package commands is the runner of gqlkit-commands: it turns a command
// list written by `gqlkit generate-commands` (commands.gen.json) into a
// full command-line app with sign-in, profiles, values, output formats,
// paging, documented exit codes and a machine-readable description for
// AI agents.
//
//	app := commands.New(gen.List, commands.WithVersion(version))
//	app.Add("init", initCommand) // custom commands declared in the config
//	os.Exit(app.Run(os.Args[1:]))
package commands
