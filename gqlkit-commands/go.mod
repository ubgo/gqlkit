module github.com/ubgo/gqlkit/gqlkit-commands

go 1.25.5

require (
	github.com/rivo/uniseg v0.4.7
	github.com/spf13/cobra v1.10.2
	github.com/spf13/pflag v1.0.9
	github.com/ubgo/gqlkit/gqlkit v0.14.4
	golang.org/x/sys v0.38.0
	golang.org/x/term v0.37.0
)

require (
	github.com/agnivade/levenshtein v1.2.1 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/ubgo/goutil v0.1.4 // indirect
	github.com/vektah/gqlparser/v2 v2.5.32 // indirect
)

// Inside this repository the runtime builds and tests against the gqlkit
// beside it. Users ignore this line and get the release required above.
replace github.com/ubgo/gqlkit/gqlkit => ../gqlkit
