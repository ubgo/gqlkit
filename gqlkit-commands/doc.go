// Package commands runs the command-line code gqlkit's commandgen writes.
//
// The generated code is plain: one Go function per command registers its
// flags, reads them, checks them, fills what the app knows and sends one
// request. This package holds what only a run can know: sending, output,
// prompts, paging loops, masking and errors.
//
// Five rules hold for every command:
//
//   - A flag a person typed is sent or refused. Flags are read through Get,
//     Word, Into and Read, which mark them read; nothing is sent while a
//     typed flag of the command is unread.
//   - Every failure leaves through one place, which hides the run's secrets
//     and writes one JSON line on stderr.
//   - Answers are masked in one place, before --jq.
//   - Numbers keep every digit.
//   - Nothing is sent before every check has passed, and a change is never
//     sent twice.
//
// internal/sample shows a whole generated package and the app around it.
package commands
