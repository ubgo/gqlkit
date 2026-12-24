// Package names holds the names the generator (gen/main.go) declares and
// the app (main.go) registers: values, the list lookup, hooks, the
// commands written in Go and the runner's flag settings. Both sides use these constants, so a typo is a
// compile error instead of a failure of every run.
package names

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"

// Flags are the runner's flag settings. The app mounts with them
// (Options.Flags) and the generator writes llms.txt with them
// (Config.Flags), so the generated page says what `widgets describe
// --llms` says.
var Flags = map[string]commandspec.FlagSetting{
	commandspec.FlagDryRun: {Short: "n"}, // -n as well as --dry-run
	commandspec.FlagJSON:   {Off: true},  // -o json is enough
	// Scripts pass -y to every command; it answers yes where a command
	// asks and does nothing elsewhere.
	commandspec.FlagYes: {Everywhere: true},
}

// ClashPrefix is the runner's clash prefix (Options.ClashPrefix and
// Config.ClashPrefix): widget export keeps --output for the API.
const ClashPrefix = "x-"

// Values (List.Values).
const (
	ValueWorkspace = "workspaceId"
	ValueProject   = "project"
	ValueMe        = "me"
)

// LookupProjectID is the list lookup (List.Arguments) that turns the
// project slug into the project id.
const LookupProjectID = "projectId"

// Hooks (List.Hooks), registered with App.Hook.
const (
	HookAudit    = "audit"
	HookCheckKey = "checkkey"
	HookSpelling = "spelling"
	HookRefused  = "refused"
)

// Commands written or taken over in Go.
const (
	CommandWhereami  = "whereami"
	CommandShow      = "widget show"
	CommandExists    = "widget exists"
	CommandRotateKey = "widget rotate-key"
	CommandExec      = "exec"
	CommandDelete    = "widget delete"
	CommandSetKey    = "widget set-key"
	CommandRename    = "widget rename"
)

// FlagKeyStdin is widget rotate-key's flag that reads the key from stdin.
const FlagKeyStdin = "key-stdin"
