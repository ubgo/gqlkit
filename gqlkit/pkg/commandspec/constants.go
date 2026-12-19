package commandspec

// Rule: no bare strings for any value with a closed set of choices. Every
// switch, map key or comparison over one of these picks from the constants
// below, so a typo is a compile error and a rename is one place.

// FormatVersion is the command list format this package writes and reads.
// A runner refuses a list whose format is newer than the one it knows.
const FormatVersion = 1

// Operation kinds of a command.
const (
	KindQuery    = "query"
	KindMutation = "mutation"
	KindCustom   = "custom"
)

// Argument kinds: how a flag value is parsed.
const (
	ArgString   = "string"
	ArgInt      = "int"
	ArgFloat    = "float"
	ArgBool     = "bool"
	ArgEnum     = "enum"
	ArgTime     = "time"
	ArgDuration = "duration"
	ArgJSON     = "json"
	ArgObject   = "object"
)

// ScalarKinds are the kinds a custom scalar may map to in schema.scalars.
var ScalarKinds = []string{ArgString, ArgInt, ArgFloat, ArgBool, ArgTime, ArgDuration, ArgJSON}

// Built-in commands the runner mounts beside the generated ones (agents
// section): describe and the raw api.
const (
	BuiltinDescribe = "describe"
	BuiltinAPI      = "api"
)

// Resolver cache modes (resolve.cache).
const (
	CacheRun  = "run"
	CacheNone = "none"
)

// Naming styles (naming.style).
const (
	StyleNounVerb = "noun-verb"
	StyleFlat     = "flat"
)

// Word and flag cases (naming.case, flags.case).
const (
	CaseKebab = "kebab"
	CaseCamel = "camel"
)

// Input-object flag prefixes (flags.inputObjects.prefix).
const (
	PrefixArg  = "arg"
	PrefixNone = "none"
)

// List comma-splitting rules (flags.lists.comma).
const (
	CommaEnums = "enums"
	CommaAll   = "all"
	CommaNone  = "none"
)

// Pretty-printing rules (output.pretty).
const (
	PrettyTTY    = "tty"
	PrettyAlways = "always"
	PrettyNever  = "never"
)

// Table time rendering (output.table.time).
const (
	TimeRelative = "relative"
	TimeLocal    = "local"
	TimeRFC3339  = "rfc3339"
)

// Output format kinds (output.formats.<name>.kind).
const (
	FormatJSON     = "json"
	FormatYAML     = "yaml"
	FormatTable    = "table"
	FormatKeyValue = "keyvalue"
	FormatLines    = "lines"
	FormatTemplate = "template"
	FormatGo       = "go"
)

// FormatKindValues lists every format kind.
var FormatKindValues = []string{FormatJSON, FormatYAML, FormatTable, FormatKeyValue, FormatLines, FormatTemplate, FormatGo}

// Key-value styles (output.formats.<name>.style for kind keyvalue).
const (
	KVDotenv = "dotenv"
	KVPlain  = "plain"
	KVJSON   = "json"
	KVYAML   = "yaml"
	KVShell  = "shell"
)

// KVStyleValues lists every key-value style.
var KVStyleValues = []string{KVDotenv, KVPlain, KVJSON, KVYAML, KVShell}

// Secret display rules (commands.<f>.secrets).
const (
	SecretsMask = "mask"
	SecretsShow = "show"
)

// Paging styles.
const (
	PagingRelay  = "relay"
	PagingCursor = "cursor"
	PagingOffset = "offset"
	PagingPage   = "page"
)

// PagingValues are the shapes the generator can recognise from the schema:
// the styles paging.styles may switch on for every query, and the shapes it
// names in its hints. Nothing is paged unless the config says so.
var PagingValues = []string{PagingRelay, PagingCursor, PagingOffset}

// PagingStyleValues are the styles commands.<field>.paging.style accepts:
// the recognisable ones plus page (page-number paging), which is named in
// full by the config.
var PagingStyleValues = []string{PagingRelay, PagingCursor, PagingOffset, PagingPage}

// DefaultPageStart is the number of the first page for the page style.
const DefaultPageStart = 1

// ClashPrefix is put before a translation flag's name on a command whose
// own API argument already takes that name (--cli-output beside the API's
// --output): the API's argument always keeps its name.
const ClashPrefix = "cli-"

// Custom command modes (custom.<name>.mode).
const (
	ModeAdd     = "add"
	ModeReplace = "replace"
	ModeWrap    = "wrap"
)

// ModeValues lists every custom mode.
var ModeValues = []string{ModeAdd, ModeReplace, ModeWrap}

// Custom flag types (custom.<name>.args.flags.<f>.type).
const (
	CustomFlagString = "string"
	CustomFlagBool   = "bool"
	CustomFlagInt    = "int"
	CustomFlagList   = "strings"
)

// CustomFlagValues lists every custom flag type.
var CustomFlagValues = []string{CustomFlagString, CustomFlagBool, CustomFlagInt, CustomFlagList}

// GroupsKey is the key under "commands" that holds group-word aliases.
const GroupsKey = "$groups"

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
	ExitInterrupted          = 130
)

// App exit codes must fall inside this range (errors.exits).
const (
	ExitAppMin = 64
	ExitAppMax = 113
)

// ExitNames names every base exit code, as printed by describe and llms.txt.
var ExitNames = map[int]string{
	ExitOK:                   "ok",
	ExitAPIError:             "api_error",
	ExitUsage:                "usage",
	ExitUnauthenticated:      "unauthenticated",
	ExitForbidden:            "forbidden",
	ExitNotFound:             "not_found",
	ExitConflict:             "conflict",
	ExitRateLimited:          "rate_limited",
	ExitUnavailable:          "unavailable",
	ExitSchemaMismatch:       "schema_mismatch",
	ExitConfirmationRequired: "confirmation_required",
	ExitPartial:              "partial",
	ExitInterrupted:          "interrupted",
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

// DefaultConfigFile is the config file name generate-commands reads by default.
const DefaultConfigFile = "commands.config.jsonc"

// Generated file names.
const (
	ListFile = "commands.gen.json"
	LlmsFile = "llms.txt"
)
