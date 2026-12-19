module github.com/ubgo/gqlkit/gqlkit-commands

go 1.25.5

require (
	github.com/goccy/go-yaml v1.19.2
	github.com/itchyny/gojq v0.12.19
	github.com/spf13/cobra v1.10.2
	github.com/spf13/pflag v1.0.9
	github.com/tidwall/jsonc v0.3.2
	github.com/ubgo/gqlkit/gqlkit v0.14.1
	github.com/vektah/gqlparser/v2 v2.5.32
	github.com/zalando/go-keyring v0.2.9
	golang.org/x/term v0.37.0
)

require (
	github.com/agnivade/levenshtein v1.2.1 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.0 // indirect
	github.com/danieljoos/wincred v1.2.3 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/itchyny/timefmt-go v0.1.9 // indirect
	github.com/ubgo/goutil v0.1.4 // indirect
	golang.org/x/sys v0.38.0 // indirect
)

// The runner needs gqlkit's commandspec package, which is not released yet;
// inside this repo it builds against the sibling module. Consumers pin a
// gqlkit release that has it.
replace github.com/ubgo/gqlkit/gqlkit => ../gqlkit
