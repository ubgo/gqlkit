// Package names holds the names the generator (gen/main.go) declares and
// the app (main.go) registers: values, the list lookup, hooks and the
// commands written in Go. Both sides use these constants, so a typo is a
// compile error instead of a start-up panic.
package names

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
)

// FlagKeyStdin is widget rotate-key's flag that reads the key from stdin.
const FlagKeyStdin = "key-stdin"
