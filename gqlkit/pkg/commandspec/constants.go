package commandspec

// Rule: no bare strings for any value with a closed set of choices. Every
// switch, map key or comparison over one of these picks from the constants
// below, so a typo is a compile error and a rename is one place. Every set
// commandgen checks is one of the exported *Values slices.
//
// The exported slices and maps of this package are read-only: they are
// shared by every list in the program. Clone one before changing it.

// Operation kinds of a command.
const (
	KindQuery    = "query"
	KindMutation = "mutation"
	KindCustom   = "custom"
)

// KindValues lists every operation kind.
var KindValues = []string{KindQuery, KindMutation, KindCustom}

// Argument kinds: how a flag value is parsed.
const (
	ArgString = "string"
	ArgInt    = "int"
	ArgFloat  = "float"
	ArgBool   = "bool"
	ArgEnum   = "enum"
	ArgTime   = "time"
	// ArgDate is a calendar day, sent as YYYY-MM-DD.
	ArgDate   = "date"
	ArgJSON   = "json"
	ArgObject = "object"
)

// ArgKindValues lists every argument kind.
var ArgKindValues = []string{ArgString, ArgInt, ArgFloat, ArgBool, ArgEnum, ArgTime, ArgDate, ArgJSON, ArgObject}

// ScalarKinds are the kinds a custom scalar may map to (commandgen.Config.Scalars).
var ScalarKinds = []string{ArgString, ArgInt, ArgFloat, ArgBool, ArgTime, ArgDate, ArgJSON}

// Built-in commands mounted beside the generated ones (List.Agents):
// describe and the raw api.
const (
	BuiltinDescribe = "describe"
	BuiltinAPI      = "api"
)

// List comma-splitting rules (List.Flags.Lists.Comma).
const (
	CommaEnums = "enums"
	CommaAll   = "all"
)

// CommaValues lists every comma-splitting rule.
var CommaValues = []string{CommaEnums, CommaAll}

// Output format kinds (Format.Kind).
const (
	FormatJSON     = "json"
	FormatYAML     = "yaml"
	FormatTable    = "table"
	FormatKeyValue = "keyvalue"
	FormatTemplate = "template"
	FormatGo       = "go"
)

// FormatKindValues lists every format kind.
var FormatKindValues = []string{FormatJSON, FormatYAML, FormatTable, FormatKeyValue, FormatTemplate, FormatGo}

// Key-value styles (Format.Style of a FormatKeyValue format).
const (
	KVDotenv = "dotenv"
	KVPlain  = "plain"
	KVJSON   = "json"
	KVYAML   = "yaml"
	KVShell  = "shell"
)

// KVStyleValues lists every key-value style.
var KVStyleValues = []string{KVDotenv, KVPlain, KVJSON, KVYAML, KVShell}

// NamesVariables reports whether a key-value style writes each key as a
// variable's name ("" is dotenv), which starts with a letter or a "_".
func NamesVariables(style string) bool {
	return style == "" || style == KVDotenv || style == KVShell
}

// Secret display rules (Command.Secrets).
const (
	SecretsMask = "mask"
	SecretsShow = "show"
)

// SecretsValues lists every secret display rule.
var SecretsValues = []string{SecretsMask, SecretsShow}

// Paging styles.
const (
	PagingRelay  = "relay"
	PagingCursor = "cursor"
	PagingOffset = "offset"
	PagingPage   = "page"
)

// PagingValues are the shapes the generator can recognise from the schema
// and names in its hints (Operation.Paging). Nothing is paged unless a
// hook says so.
var PagingValues = []string{PagingRelay, PagingCursor, PagingOffset}

// PagingStyleValues are the styles a command may be paged with:
// the recognisable ones plus page (page-number paging), which is named in
// full by the hook.
var PagingStyleValues = []string{PagingRelay, PagingCursor, PagingOffset, PagingPage}

// DefaultPageStart is the number of the first page for the page style.
const DefaultPageStart = 1

// ClashPrefix is put before a translation flag's name on a command whose
// own API argument already takes that name (--cli-output beside the API's
// --output): the API's argument always keeps its name.
const ClashPrefix = "cli-"

// Custom command modes (CustomSpec.Mode).
const (
	ModeAdd  = "add"
	ModeWrap = "wrap"
)

// ModeValues lists every custom mode.
var ModeValues = []string{ModeAdd, ModeWrap}

// Custom flag types (CustomFlag.Type).
const (
	CustomFlagString = "string"
	CustomFlagBool   = "bool"
	CustomFlagInt    = "int"
	CustomFlagList   = "strings"
	// CustomFlagDuration is a length of time: a Go duration (90m, 1h30m)
	// or days and weeks (7d, 2w); Flags.Duration reads it.
	CustomFlagDuration = "duration"
)

// CustomFlagValues lists every custom flag type.
var CustomFlagValues = []string{CustomFlagString, CustomFlagBool, CustomFlagInt, CustomFlagList, CustomFlagDuration}

// Base exit codes, the same for every app.
const (
	ExitOK                   = 0
	ExitAPIError             = 1
	ExitUsage                = 2
	ExitUnauthenticated      = 3
	ExitForbidden            = 4
	ExitNotFound             = 5
	ExitConflict             = 6
	ExitRateLimited          = 7
	ExitUnavailable          = 8
	ExitSchemaMismatch       = 9
	ExitConfirmationRequired = 10
	ExitPartial              = 11
	// ExitOutputFailed: the request was answered (a mutation ran), but its
	// answer could not be printed in the format asked; or the output of a
	// run that sends nothing (describe, a dry run) could not be written,
	// which the message says.
	ExitOutputFailed = 12
	ExitInterrupted  = 130
)

// App exit codes must fall inside this range (Errors.Exits).
const (
	ExitAppMin = 64
	ExitAppMax = 113
)

// Defaults of the list-wide settings.
const (
	DefaultQueryGet   = "get"
	DefaultPageSize   = 100
	DefaultMaxItems   = 10000
	DefaultMaxColumns = 8
	DefaultMask       = "••••••"
	DefaultQueryList  = "list"
)

// DefaultVerbs are the words commandgen.GroupVerb reads as a command's verb.
var DefaultVerbs = []string{"create", "update", "delete", "set", "add", "remove", "get", "list", "import", "export", "restore", "reveal", "roll", "revoke", "enable", "disable", "send", "start", "stop", "cancel", "move", "copy"}

// HTTP5xx is the Errors.HTTP key that matches every 5xx status.
const HTTP5xx = "5xx"

// Error codes the runner itself gives: the "code" of its JSON error line. An
// API error keeps the server's own code.
const (
	CodeOK                   = "ok"
	CodeAPIError             = "api_error"
	CodeUsage                = "usage"
	CodeUnauthenticated      = "unauthenticated"
	CodeForbidden            = "forbidden"
	CodeNotFound             = "not_found"
	CodeConflict             = "conflict"
	CodeRateLimited          = "rate_limited"
	CodeUnavailable          = "unavailable"
	CodeSchemaMismatch       = "schema_mismatch"
	CodeConfirmationRequired = "confirmation_required"
	// CodePartial: data and errors came back and the server gave the error
	// no code of its own (exit 11 either way).
	CodePartial      = "partial"
	CodeInterrupted  = "interrupted"
	CodeOutputFailed = "output_failed"
	// CodeInternal: the app's or the generated Go code used the library
	// wrongly (a typed flag nobody read, a variable the document lacks).
	CodeInternal = "internal"
	// CodePagingLoop: the server gave a next cursor it had already given
	// (exit 11: the items read before print).
	CodePagingLoop = "paging_loop"
	// CodePagingCut: the server said more pages follow but gave no way to
	// read them (no next cursor), or 100 pages in a row gave no item. Exit 11: the
	// items read before print.
	CodePagingCut = "paging_cut"
	// CodePagingCapped: the run reached the list's Paging.MaxItems stop
	// while more items follow (exit 11: the items read print). An explicit
	// --limit sets the stop instead.
	CodePagingCapped = "paging_capped"
)

// ExitNames names every base exit code, as printed by describe and llms.txt.
var ExitNames = map[int]string{
	ExitOK:                   CodeOK,
	ExitAPIError:             CodeAPIError,
	ExitUsage:                CodeUsage,
	ExitUnauthenticated:      CodeUnauthenticated,
	ExitForbidden:            CodeForbidden,
	ExitNotFound:             CodeNotFound,
	ExitConflict:             CodeConflict,
	ExitRateLimited:          CodeRateLimited,
	ExitUnavailable:          CodeUnavailable,
	ExitSchemaMismatch:       CodeSchemaMismatch,
	ExitConfirmationRequired: CodeConfirmationRequired,
	ExitPartial:              CodePartial,
	ExitOutputFailed:         CodeOutputFailed,
	ExitInterrupted:          CodeInterrupted,
}

// ExitSubCodes are the runner's own codes that end with a base exit code
// beside its name, as describe ("subCodes") and llms.txt list them: the
// paging stops of exit 11, whose items read print.
var ExitSubCodes = map[int][]string{
	ExitPartial: {CodePagingLoop, CodePagingCut, CodePagingCapped},
}

// Translation flag names: the only flags the runner adds to a generated
// command. The app may rename, shorten or turn off each one
// (commands.Options.Flags); every other flag (host, profile, token) is the
// app's own.
const (
	FlagOutput      = "output"
	FlagJSON        = "json"
	FlagJQ          = "jq"
	FlagSelect      = "select"
	FlagAll         = "all"
	FlagLimit       = "limit"
	FlagYes         = "yes"
	FlagDryRun      = "dry-run"
	FlagShowSecrets = "show-secrets"
	FlagNoHeaders   = "no-headers"
	FlagHelp        = "help"
)

// GlobalFlagValues lists every translation flag (help excluded), the names
// a generated argument's flag may not take.
var GlobalFlagValues = []string{FlagOutput, FlagJSON, FlagJQ, FlagSelect, FlagAll, FlagLimit, FlagYes, FlagDryRun, FlagShowSecrets, FlagNoHeaders}

// LlmsFile is the llms.txt page commandgen writes beside the code
// (Agents.LlmsTxt; "" turns it off).
const LlmsFile = "llms.txt"
