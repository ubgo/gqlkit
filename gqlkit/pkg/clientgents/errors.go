package clientgents

import "errors"

// Sentinel errors returned by Config.Validate and binding validation.
var (
	ErrSchemaPathRequired = errors.New("schema path is required")
	// ErrDryRunWithoutPrune: PruneDryRun only describes a prune.
	ErrDryRunWithoutPrune = errors.New("--dry-run requires --prune")

	// ErrNullModeInvalid: "nullable" or a "nullableOverrides" value is not a NullMode.
	ErrNullModeInvalid = errors.New("unknown nullable mode")
	// ErrNullOverrideUnknown: a "nullableOverrides" key names no output type or field.
	ErrNullOverrideUnknown = errors.New("unknown type or field")

	// ErrTypedIDNameInvalid: a "typedIds" type is not a capitalised identifier.
	ErrTypedIDNameInvalid = errors.New("an id type needs a plain name that starts with a capital letter")
	// ErrTypedIDNameTaken: a generated file already uses the name.
	ErrTypedIDNameTaken = errors.New("the name is already used in the SDK")
	// ErrTypedIDUnknown: a "typedIds" key names no scalar position.
	ErrTypedIDUnknown = errors.New("no such ID field or argument")
	// ErrTypedIDDuplicate: a "typedIds" key is listed twice.
	ErrTypedIDDuplicate = errors.New("a position has one type")
	// ErrTypedIDUnused: a "typedIds" type or key that covers nothing.
	ErrTypedIDUnused = errors.New("covers no position")
	// ErrTypedIDBase: a position whose scalar is no plain string or number.
	ErrTypedIDBase = errors.New("an id type needs one scalar typed string or number, without a codec")
	// ErrTypedIDMissing: "strict" is on and an ID position is in no list.
	ErrTypedIDMissing = errors.New(`has no type; list it under a type or under "untyped"`)

	// ErrBindingTypeRequired: a binding has no (or an empty) TS "type".
	ErrBindingTypeRequired = errors.New(`missing TypeScript "type"`)

	// ErrCodecImportRequired: a binding names decode/encode but no codecImport.
	ErrCodecImportRequired = errors.New("decode/encode need codecImport, the module that exports them")
	// ErrCodecWithoutFunctions: a binding names codecImport but no decode/encode.
	ErrCodecWithoutFunctions = errors.New("codecImport is set but neither decode nor encode is")
	// ErrCodecNameInvalid: decode/encode is not a plain identifier.
	ErrCodecNameInvalid = errors.New("decode/encode must be a plain identifier exported by codecImport")
)
