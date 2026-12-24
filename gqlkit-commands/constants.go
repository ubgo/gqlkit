package commands

import "github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"

// The names shared with the generator, so generated code and most apps import
// this package alone.

// Operation kinds.
const (
	KindQuery    = commandspec.KindQuery
	KindMutation = commandspec.KindMutation
)

// The runner's flags, by their default names: the keys of FlagNames.
const (
	FlagOutput      = commandspec.FlagOutput
	FlagJSON        = commandspec.FlagJSON
	FlagJQ          = commandspec.FlagJQ
	FlagSelect      = commandspec.FlagSelect
	FlagAll         = commandspec.FlagAll
	FlagLimit       = commandspec.FlagLimit
	FlagYes         = commandspec.FlagYes
	FlagForce       = commandspec.FlagForce
	FlagDryRun      = commandspec.FlagDryRun
	FlagShowSecrets = commandspec.FlagShowSecrets
	FlagNoHeaders   = commandspec.FlagNoHeaders
)

// Styles of a key-value format.
const (
	Dotenv     = commandspec.KVDotenv
	Shell      = commandspec.KVShell
	Plain      = commandspec.KVPlain
	JSONObject = commandspec.KVJSON
	YAMLObject = commandspec.KVYAML
)

// Exit codes every app has. An app's own are 64 to 113.
const (
	ExitOK                   = commandspec.ExitOK
	ExitAPIError             = commandspec.ExitAPIError
	ExitUsage                = commandspec.ExitUsage
	ExitUnauthenticated      = commandspec.ExitUnauthenticated
	ExitForbidden            = commandspec.ExitForbidden
	ExitNotFound             = commandspec.ExitNotFound
	ExitConflict             = commandspec.ExitConflict
	ExitRateLimited          = commandspec.ExitRateLimited
	ExitUnavailable          = commandspec.ExitUnavailable
	ExitSchemaMismatch       = commandspec.ExitSchemaMismatch
	ExitConfirmationRequired = commandspec.ExitConfirmationRequired
	ExitPartial              = commandspec.ExitPartial
	ExitOutputFailed         = commandspec.ExitOutputFailed
	ExitInterrupted          = commandspec.ExitInterrupted
)

// Error codes the runner gives itself. An API error keeps the server's.
const (
	CodeAPIError             = commandspec.CodeAPIError
	CodeUsage                = commandspec.CodeUsage
	CodeUnauthenticated      = commandspec.CodeUnauthenticated
	CodeForbidden            = commandspec.CodeForbidden
	CodeNotFound             = commandspec.CodeNotFound
	CodeConflict             = commandspec.CodeConflict
	CodeRateLimited          = commandspec.CodeRateLimited
	CodeUnavailable          = commandspec.CodeUnavailable
	CodeSchemaMismatch       = commandspec.CodeSchemaMismatch
	CodeConfirmationRequired = commandspec.CodeConfirmationRequired
	CodePartial              = commandspec.CodePartial
	CodeOutputFailed         = commandspec.CodeOutputFailed
	CodeInterrupted          = commandspec.CodeInterrupted
	CodeInternal             = commandspec.CodeInternal
	CodePagingLoop           = commandspec.CodePagingLoop
	CodePagingCut            = commandspec.CodePagingCut
	CodePagingCapped         = commandspec.CodePagingCapped
)
