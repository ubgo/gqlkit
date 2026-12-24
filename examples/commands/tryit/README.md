# examples/commands/tryit

A small Go module the command-line examples share in their tests. It reads the `console` transcripts of a guide (`$ ` lines and the output below them) so that a test runs every command a page shows and compares the outputs. A guide that drifts from its program fails a test instead of a reader.

`tryit.Page{Path, Tag, Run}.Check(t, least)` runs a page. After a change that is meant, let it write the real outputs into the page, and read the diff:

```sh
TRYIT_UPDATE=1 GOWORK=off go test -count=1 ./...     # in the example's folder
```

What it reads: `NAME=value` words, the program and its arguments quoted as in a POSIX shell, and the bits of shell a guide needs (`echo WORDS | cmd`, `cmd < /dev/null`, `cmd | cat`, `cmd | head -n N`, `; echo "exit $?"`). `Sandbox` runs a page's lines through `sh` in a copy of the example instead. A block right after `<!-- tryit: TAG -->` is run by a test of its own, one after `<!-- tryit: unchecked: REASON -->` by none. `Screen` takes stdout and stderr of a run in the order written.

`pages_test.go` fails when a page of the command-line docs has a transcript that no test runs.
