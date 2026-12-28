// Package describerun is the command describe of contrib/describe: every
// command of the program as JSON.
package describerun

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// annotation is the key of the cobra annotation that holds an Operation.
const annotation = "gqlkit-commands/describe"

// Name is the name of the command describe.
const Name = "describe"

// Operation is what a command sends: the GraphQL operation and its
// arguments. The generated commands are marked with theirs; a command written
// by hand may be marked with Mark.
type Operation struct {
	// Name is the root field (deleteProject), Kind "query" or "mutation".
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Confirm: the command asks before it runs; -y answers.
	Confirm bool `json:"confirm,omitempty"`
	// Args are the arguments, in schema order.
	Args []Arg `json:"args,omitempty"`
}

// Arg is one argument of an Operation.
type Arg struct {
	// Name is the argument, Type its GraphQL type ("ID!").
	Name string `json:"name"`
	Type string `json:"type"`
	// Flag is the flag that gives it; empty when none does.
	Flag string `json:"flag,omitempty"`
	// Required: the server refuses the request without it.
	Required bool `json:"required,omitempty"`
	// Default is what the server takes without it, as the schema writes it.
	Default string `json:"default,omitempty"`
	// Enum are the values of an enum.
	Enum []string `json:"enum,omitempty"`
	// File is how the flag names a file to read the value from ("@path");
	// empty: it does not.
	File string `json:"file,omitempty"`
	// Stdin is how the value is read from stdin: the flag's value ("-",
	// "@/dev/stdin"), or the flag itself ("--pin-stdin"); empty: it is not.
	Stdin string `json:"stdin,omitempty"`
	// Secret: the value never stands on the command line, and is shown as
	// ****.
	Secret bool `json:"secret,omitempty"`
	// Filled: the program gives the value (contrib/fill); there is no flag.
	Filled bool `json:"filled,omitempty"`
}

// Mark says what cmd sends, for describe.
func Mark(cmd *cobra.Command, op Operation) {
	text, err := json.Marshal(op)
	if err != nil {
		panic(err) // strings, bools and lists of them
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annotation] = string(text)
}

// Description is what describe prints.
type Description struct {
	// Name is the program's (the root command's).
	Name string `json:"name"`
	// Flags are the root's persistent flags, which every command takes.
	Flags []Flag `json:"flags"`
	// Commands are the commands that run, by path.
	Commands []Command `json:"commands"`
	// ExitCodes are the exit codes of the error codes, those of the App
	// included.
	ExitCodes map[string]int `json:"exitCodes"`
}

// Command is one command.
type Command struct {
	// Path is the command's words below the root ("projects delete").
	Path  string `json:"path"`
	Short string `json:"short,omitempty"`
	Long  string `json:"long,omitempty"`
	// Operation is the GraphQL operation's name and Kind "query" or
	// "mutation"; empty for a command that does not say.
	Operation string `json:"operation,omitempty"`
	Kind      string `json:"kind,omitempty"`
	// Confirm: the command asks before it runs (contrib/confirm).
	Confirm bool `json:"confirm,omitempty"`
	// DryRun: the command takes --dry-run (contrib/dryrun).
	DryRun bool `json:"dryRun,omitempty"`
	// Flags are the command's own flags, by name.
	Flags []Flag `json:"flags"`
	// Filled are the arguments the program gives, without a flag.
	Filled []string `json:"filled,omitempty"`
}

// Flag is one flag. The fields from Argument on are those of the GraphQL
// argument it gives.
type Flag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	// Type is pflag's word: string, int, bool, "string,..." for a list.
	Type string `json:"type"`
	// Default is the flag's own default; a flag of an argument has none.
	Default string `json:"default,omitempty"`
	Help    string `json:"help,omitempty"`
	// Argument is the GraphQL argument, GraphQLType its type.
	Argument    string   `json:"argument,omitempty"`
	GraphQLType string   `json:"graphqlType,omitempty"`
	Required    bool     `json:"required,omitempty"`
	SchemaValue string   `json:"schemaDefault,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	File        string   `json:"file,omitempty"`
	Stdin       string   `json:"stdin,omitempty"`
	Secret      bool     `json:"secret,omitempty"`
}

// Add adds the command describe to root; a root that has one keeps it.
func Add(root *cobra.Command, app *commands.App) {
	for _, c := range root.Commands() {
		if c.Name() == Name {
			return
		}
	}
	root.AddCommand(&cobra.Command{
		Use:   Name + " [command]",
		Short: "Print every command, or one, as JSON: flags, types, the GraphQL operation",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			d := Describe(cmd.Root(), app)
			if len(args) > 0 {
				path := strings.Join(args, " ")
				d.Commands = slices.DeleteFunc(d.Commands, func(c Command) bool { return c.Path != path && !strings.HasPrefix(c.Path, path+" ") })
				if len(d.Commands) == 0 {
					return commands.Usage("there is no command %q: run %s %s for every command", path, cmd.Root().Name(), Name)
				}
			}
			return app.Print(d)
		},
	})
}

// Describe is the Description of the commands under root, sorted by path and
// name. Groups that do nothing themselves, hidden commands, help, completion
// and describe are left out.
func Describe(root *cobra.Command, app *commands.App) Description {
	d := Description{Name: root.Name(), Flags: flagsOf(root.PersistentFlags(), nil), Commands: []Command{}, ExitCodes: map[string]int{commands.CodeError: 1, commands.CodeUsage: 2, commands.CodeUnavailable: 1}}
	maps.Copy(d.ExitCodes, app.ExitCodes)
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || c == root && (sub.Name() == "help" || sub.Name() == "completion" || sub.Name() == Name) {
				continue
			}
			if sub.Runnable() {
				d.Commands = append(d.Commands, command(root, sub))
			}
			walk(sub)
		}
	}
	walk(root)
	slices.SortFunc(d.Commands, func(a, b Command) int { return strings.Compare(a.Path, b.Path) })
	return d
}

// command is one command's description.
func command(root, cmd *cobra.Command) Command {
	c := Command{Path: strings.TrimPrefix(cmd.CommandPath(), root.CommandPath()+" "), Short: cmd.Short, Long: cmd.Long}
	if c.Long == c.Short {
		c.Long = ""
	}
	var op Operation
	_ = json.Unmarshal([]byte(cmd.Annotations[annotation]), &op) // none: a command that does not say
	c.Operation, c.Kind, c.Confirm = op.Name, op.Kind, op.Confirm
	args := map[string]Arg{}
	for _, a := range op.Args {
		if a.Flag == "" {
			c.Filled = append(c.Filled, a.Name)
		} else {
			args[a.Flag] = a
		}
	}
	c.DryRun = cmd.Flags().Lookup("dry-run") != nil
	c.Flags = flagsOf(cmd.LocalFlags(), args)
	// The flags of a group between the root and the command are its own too.
	cmd.InheritedFlags().VisitAll(func(f *pflag.Flag) {
		if root.PersistentFlags().Lookup(f.Name) == nil && f.Name != "help" {
			c.Flags = append(c.Flags, flagOf(f, args))
		}
	})
	slices.SortFunc(c.Flags, func(a, b Flag) int { return strings.Compare(a.Name, b.Name) })
	return c
}

// flagsOf are the flags of a set but help, sorted by name.
func flagsOf(set *pflag.FlagSet, args map[string]Arg) []Flag {
	list := []Flag{}
	set.VisitAll(func(f *pflag.Flag) {
		if f.Name != "help" {
			list = append(list, flagOf(f, args))
		}
	})
	return list
}

// flagOf is one flag, with the argument it gives.
func flagOf(f *pflag.Flag, args map[string]Arg) Flag {
	flag := Flag{Name: f.Name, Shorthand: f.Shorthand, Type: f.Value.Type(), Default: f.DefValue, Help: f.Usage}
	if flag.Type == "bool" && flag.Default == "false" {
		flag.Default = ""
	}
	if a, ok := args[f.Name]; ok {
		flag.Argument, flag.GraphQLType, flag.Required, flag.SchemaValue, flag.Enum = a.Name, a.Type, a.Required, a.Default, a.Enum
		flag.File, flag.Stdin, flag.Secret = a.File, a.Stdin, a.Secret
	}
	if _, required := f.Annotations[cobra.BashCompOneRequiredFlag]; required {
		flag.Required = true
	}
	return flag
}
