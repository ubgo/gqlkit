# examples/commands/tryit

A small Go module the command-line examples share in their tests: it reads the `console` transcripts of a guide (`$ ` lines and the output below them) so a test can run every command a page shows and compare the page's output with the real one. A guide that drifts from its program then fails a test instead of a reader.

Used by [`examples/commands/acme`](../acme/README.md), [`examples/commands/start`](../start/README.md) and [`examples/commands/output`](../output/README.md), each through a `replace tryit => ../tryit` line in its `go.mod`. It is test support, not a published package.

What it reads: `NAME=value` words, the program and its arguments quoted as in a POSIX shell, and four bits of shell a guide needs (`echo WORDS | cmd`, `cmd < /dev/null`, `cmd | cat`, `cmd | head -n N`). A block right after `<!-- tryit: TAG -->` belongs to `TAG`, so a test can run it in a setting of its own. `Run.AppArgs` returns a plain command's arguments for an in-process run, and `SameOutput` lets a time made during the test differ from the page.

```sh
cd examples/commands/tryit && GOWORK=off go test ./...
```
