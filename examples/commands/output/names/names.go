// Package names holds the names gen/main.go declares and main.go
// registers: a custom command and a Go format. Both sides use these
// constants, so a rename is one place and App.Check never finds one side
// missing.
package names

// AppName is the app's name (describe, llms.txt, the binary).
const AppName = "acme-env"

// Commands, as the generator names them.
const (
	CommandVariableList   = "variable list"
	CommandVariableGet    = "variable get"
	CommandVariableExport = "variable export"
	CommandVariableValue  = "variable value" // custom, written in Go
	CommandTokenList      = "token list"
	CommandTokenCreate    = "token create"
)

// Formats every command can use (List.Output.Formats).
const (
	FormatKeys     = "keys"     // lines: one key per line
	FormatReport   = "report"   // template: one sentence per variable
	FormatMarkdown = "markdown" // go: a Markdown table, written in main.go
)

// Formats of variable export only (its CommandOutput.Define). json and
// yaml reuse built-in names: for this command they are key-value styles.
const (
	FormatDotenv = "dotenv"
	FormatShell  = "shell"
	FormatPlain  = "plain"
	FormatJSON   = "json"
	FormatYAML   = "yaml"
)

// ExportFormats are the formats variable export allows, default first.
var ExportFormats = []string{FormatDotenv, FormatShell, FormatPlain, FormatJSON, FormatYAML}
