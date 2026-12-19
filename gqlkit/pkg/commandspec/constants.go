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

// Built-in commands an app may mount (app.builtins).
const (
	BuiltinLogin      = "login"
	BuiltinLogout     = "logout"
	BuiltinWhoami     = "whoami"
	BuiltinProfile    = "profile"
	BuiltinDescribe   = "describe"
	BuiltinVersion    = "version"
	BuiltinCompletion = "completion"
	BuiltinAPI        = "api"
)

// BuiltinValues is every built-in command, in the default mount order.
var BuiltinValues = []string{BuiltinLogin, BuiltinLogout, BuiltinWhoami, BuiltinProfile, BuiltinDescribe, BuiltinVersion, BuiltinCompletion, BuiltinAPI}

// Token sources, in their fixed order (auth.sources).
const (
	SourceStdin   = "stdin"
	SourceEnv     = "env"
	SourceProfile = "profile"
	SourceSaved   = "saved"
)

// SourceValues is the fixed order of token sources.
var SourceValues = []string{SourceStdin, SourceEnv, SourceProfile, SourceSaved}

// Credential stores (auth.store).
const (
	StoreAuto     = "auto"
	StoreKeychain = "keychain"
	StoreFile     = "file"
)

// StoreValues lists every store.
var StoreValues = []string{StoreAuto, StoreKeychain, StoreFile}

// Login modes (auth.login.mode).
const (
	LoginPaste  = "paste"
	LoginDevice = "device"
	LoginNone   = "none"
)

// LoginValues lists every login mode.
var LoginValues = []string{LoginPaste, LoginDevice, LoginNone}

// Profile field writers (profiles.fields.<f>.set).
const (
	FieldSetLogin = "login"
	FieldSetUser  = "user"
)

// Project file search stops (projectFile.stopAt).
const (
	StopHome = "home"
	StopRoot = "root"
	StopGit  = "git"
)

// StopValues lists every stop rule.
var StopValues = []string{StopHome, StopRoot, StopGit}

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

// Retry triggers (server.retries.on) other than HTTP status codes.
const RetryNetwork = "network"

// Mutation retry rules (server.retries.mutations).
const (
	MutationRetryUnsent = "unsent"
	MutationRetryAlways = "always"
	MutationRetryNever  = "never"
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
)

// PagingValues is the default detection order.
var PagingValues = []string{PagingRelay, PagingCursor, PagingOffset}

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

// Global flag names. flags.global and flags.short are keyed by these.
const (
	FlagProfile     = "profile"
	FlagHost        = "host"
	FlagTokenStdin  = "token-stdin"
	FlagOutput      = "output"
	FlagJSON        = "json"
	FlagJQ          = "jq"
	FlagSelect      = "select"
	FlagAll         = "all"
	FlagLimit       = "limit"
	FlagYes         = "yes"
	FlagDryRun      = "dry-run"
	FlagShowSecrets = "show-secrets"
	FlagTimeout     = "timeout"
	FlagVerbose     = "verbose"
	FlagTrace       = "trace"
	FlagNoColor     = "no-color"
	FlagNoInput     = "no-input"
	FlagNoHeaders   = "no-headers"
	FlagHelp        = "help"
)

// GlobalFlagValues lists every global flag that flags.global may turn off.
var GlobalFlagValues = []string{FlagProfile, FlagHost, FlagTokenStdin, FlagOutput, FlagJSON, FlagJQ, FlagSelect, FlagAll, FlagLimit, FlagYes, FlagDryRun, FlagShowSecrets, FlagTimeout, FlagVerbose, FlagTrace, FlagNoColor, FlagNoInput, FlagNoHeaders}

// Env var suffixes appended to app.envPrefix.
const (
	EnvToken     = "TOKEN"
	EnvHost      = "HOST"
	EnvProfile   = "PROFILE"
	EnvOutput    = "OUTPUT"
	EnvTimeout   = "TIMEOUT"
	EnvNoInput   = "NO_INPUT"
	EnvConfigDir = "CONFIG_DIR"
	// EnvStore overrides auth.store for one run (auto, keychain, file):
	// scripts that keep several logins apart by config folder use file.
	EnvStore = "STORE"
)

// DefaultConfigFile is the config file name generate-commands reads by default.
const DefaultConfigFile = "commands.config.jsonc"

// Generated file names.
const (
	ListFile = "commands.gen.json"
	LlmsFile = "llms.txt"
)
