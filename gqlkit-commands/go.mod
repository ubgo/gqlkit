module github.com/ubgo/gqlkit/gqlkit-commands

go 1.25.5

require (
	github.com/goccy/go-yaml v1.19.2
	github.com/itchyny/gojq v0.12.19
	github.com/mattn/go-runewidth v0.0.19
	github.com/spf13/cobra v1.10.2
	github.com/spf13/pflag v1.0.9
	github.com/ubgo/gqlkit/gqlkit v0.14.4
	github.com/vektah/gqlparser/v2 v2.5.32
	golang.org/x/term v0.37.0
)

require (
	github.com/agnivade/levenshtein v1.2.1 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.0 // indirect
	github.com/clipperhouse/stringish v0.1.1 // indirect
	github.com/clipperhouse/uax29/v2 v2.3.0 // indirect
	github.com/creack/pty v1.1.24 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/itchyny/timefmt-go v0.1.9 // indirect
	github.com/ubgo/goutil v0.1.4 // indirect
	golang.org/x/sys v0.38.0 // indirect
)

// Inside this repo the runner builds and tests against the sibling gqlkit
// module, so a change to commandspec and the runner is tested together.
// Outside users ignore this replace and get the gqlkit release required above
// (v0.14.2 is the first with commandgen and commandspec).
replace github.com/ubgo/gqlkit/gqlkit => ../gqlkit
