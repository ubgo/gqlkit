// Package commandspec holds the types a hook of package commandgen changes
// (the command list, a command, an argument, an output) and the constants the
// generator and the library gqlkit-commands share: exit codes, error codes,
// flag names, formats.
//
// It interprets nothing: commandgen checks a list and writes plain Go code
// from it, and that code calls the library.
package commandspec
