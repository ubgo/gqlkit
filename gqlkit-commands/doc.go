// Package commands is the runner of gqlkit-commands: it mounts a command
// list written by `gqlkit generate-commands` (commands.gen.json) under an
// app's own cobra root command. It only translates: command-line input
// into a GraphQL request, and the answer into output (formats, paging,
// masking) and documented exit codes, with a machine-readable description
// for AI agents. The app keeps its own flags, sign-in and token storage,
// and sends every request through Options.Send (HTTPSender is a small
// default).
//
//	root := &cobra.Command{Use: "acme"}
//	app := commands.MustMount(root, list, commands.Options{Send: send})
//	app.Add("todo stats", todoStats) // custom commands declared in the config
//	os.Exit(app.Run(os.Args[1:]))
package commands
