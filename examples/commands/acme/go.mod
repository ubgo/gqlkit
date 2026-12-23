module examples/commands/acme

go 1.25.5

require (
	github.com/99designs/gqlgen v0.17.87
	github.com/spf13/cobra v1.10.2
	github.com/ubgo/gqlkit/gqlkit v0.14.4
	github.com/ubgo/gqlkit/gqlkit-commands v0.1.0
	mockapi v0.0.0
	tryit v0.0.0
)

require (
	github.com/agnivade/levenshtein v1.2.1 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.0 // indirect
	github.com/clipperhouse/stringish v0.1.1 // indirect
	github.com/clipperhouse/uax29/v2 v2.3.0 // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/goccy/go-yaml v1.19.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/websocket v1.5.0 // indirect
	github.com/hashicorp/golang-lru/v2 v2.0.7 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/itchyny/gojq v0.12.19 // indirect
	github.com/itchyny/timefmt-go v0.1.9 // indirect
	github.com/mattn/go-runewidth v0.0.19 // indirect
	github.com/sosodev/duration v1.3.1 // indirect
	github.com/spf13/pflag v1.0.9 // indirect
	github.com/ubgo/goutil v0.1.4 // indirect
	github.com/vektah/gqlparser/v2 v2.5.32 // indirect
	golang.org/x/sync v0.19.0 // indirect
	golang.org/x/sys v0.41.0 // indirect
	golang.org/x/term v0.37.0 // indirect
)

replace (
	github.com/ubgo/gqlkit/gqlkit => ../../../gqlkit
	github.com/ubgo/gqlkit/gqlkit-commands => ../../../gqlkit-commands
	mockapi => ../../../mockapi
	tryit => ../tryit
)
