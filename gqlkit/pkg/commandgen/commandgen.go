// Package commandgen turns a GraphQL schema into Go code that builds a
// command list for the runner (module gqlkit-commands, commands.Mount).
//
// A project calls Generate from a small program of its own (gen/main.go,
// run with `go run ./gen`), as ent's entc.go:
//
//	sum, err := commandgen.Generate(commandgen.Config{
//		Schema:  []string{"../api/schema/*.graphql"},
//		Output:  "cmdlist",
//		Package: "cmdlist",
//	},
//		commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "internalStats" }),
//		commandgen.Hook(func(m *commandgen.Model) error {
//			m.App.Name = "acme"
//			return nil
//		}),
//	)
//
// Nothing is switched on from names: a command is paged, confirmed, or has
// a secret argument only when a hook says so. What the generator
// recognises (a paging shape, a delete-like mutation, a password-like
// argument) only shows as hints in the returned Summary.
package commandgen

import (
	"errors"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Config holds the options every project needs. Anything else is changed
// through a Hook (or a Filter).
type Config struct {
	// Schema is the SDL files, as globs (doublestar: "schema/**/*.graphql").
	Schema []string
	// Output is the folder the generated files are written to.
	Output string
	// Package is the Go package name of the generated code; default the
	// base name of Output.
	Package string
	// Scalars maps a custom scalar to how its flag is parsed: one of
	// commandspec.ScalarKinds ("DateTime": commandspec.ArgTime, sent as
	// RFC 3339; "Date": commandspec.ArgDate, sent as YYYY-MM-DD). Any other
	// custom scalar is a string flag (the summary hints at each one).
	Scalars map[string]string
	// Naming is how operation and argument names become command and flag
	// names; the zero value is the default.
	Naming Naming
	// InputObjects is how input-object arguments become flags; the zero
	// value is the default.
	InputObjects InputObjects
	// Flags are the translation flag settings the app passes to Mount as
	// Options.Flags (renames, short forms, Off, Everywhere). The generated
	// llms.txt names the flags and their scope with them, so it says what
	// `describe --llms` of the mounted app says. Keep one variable and pass
	// it to both; nil is the defaults.
	Flags map[string]commandspec.FlagSetting
	// ClashPrefix is the app's Options.ClashPrefix, for the same reason;
	// "" is the default (commandspec.ClashPrefix).
	ClashPrefix string
}

// InputObjects is how an input-object argument (input: CreateTodoInput!)
// becomes flags. It is part of Config because the flags are made before
// the hooks run.
type InputObjects struct {
	// Flatten is how many levels of the object get a flag per field; nil
	// is DefaultFlatten (--title, but a nested object only through
	// --input-json), 0 leaves only the whole-object flag.
	Flatten *int
	// Prefix puts the argument's name before every field's flag
	// (--input-title). Without it a field has it only where its own flag
	// would clash with another.
	Prefix bool
	// WholeFlag names the flag that takes the whole object as JSON, with
	// <arg> for the argument's flag name; "" is DefaultWholeFlag.
	WholeFlag string
}

// Defaults of InputObjects.
const (
	DefaultFlatten   = 1
	DefaultWholeFlag = wholeArgPlaceholder + "-json"
)

// check refuses settings that cannot work.
func (in InputObjects) check() error {
	if in.Flatten != nil && *in.Flatten < 0 {
		return fmt.Errorf("Config.InputObjects.Flatten is %d; it must be 0 or more", *in.Flatten)
	}
	if in.WholeFlag != "" && !wholeFlagPattern.MatchString(strings.ReplaceAll(in.WholeFlag, wholeArgPlaceholder, "x")) {
		return fmt.Errorf("Config.InputObjects.WholeFlag %q is not a flag name (%s stands for the argument's name)", in.WholeFlag, wholeArgPlaceholder)
	}
	return nil
}

// wholeFlagPattern is what a flag name may be made of.
var wholeFlagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Naming turns names into command and flag names. A nil function is the
// default.
type Naming struct {
	// Command names the command of an operation: words separated by
	// spaces make groups ("var set"). Default: the field in kebab case
	// (setVariable is set-variable). GroupVerb gives "noun verb" names
	// (createTodo is "todo create").
	Command func(op *Operation) string
	// Flag names the flag of an argument or input field (userId, or the
	// field "title" of an input). Default: kebab case (--user-id).
	Flag func(name string) string
}

// Operation is one Query or Mutation root field.
type Operation struct {
	// Name is the root field's name (setVariable).
	Name string
	// Kind is commandspec.KindQuery or commandspec.KindMutation.
	Kind string
	// Field is the schema's field definition (arguments, type, directives).
	Field *ast.FieldDefinition
	// ListLike is true when the answer reads as a list: a list, a
	// connection or a page shape the generator recognises.
	ListLike bool
	// Paging is the paging style the answer looks like (relay, cursor,
	// offset), or "": a hint only; Model.Page pages the command.
	Paging string
	// nouns are the last words of the schema's names, by which GroupVerb
	// reads a plural.
	nouns map[string]bool
}

// Option changes how Generate works: Filter, FilterArgs, FilterFields,
// Hook, Templates.
type Option func(*options)

type options struct {
	filters     []func(*Operation) bool
	argFilters  []func(*Operation, *ast.ArgumentDefinition) bool
	fieldFilter []func(*ast.Definition, *ast.FieldDefinition) bool
	hooks       []func(*Model) error
	templates   []string
	requireHelp bool
	// missing names the options that were given nil for a function.
	missing []string
}

// addFunc adds what an option was given to the ones before it. A nil
// function is a fault of the program that calls Generate, which names it
// where a call to it would panic.
func addFunc[F any](o *options, option string, to *[]F, f F) {
	if reflect.ValueOf(f).IsNil() {
		o.missing = append(o.missing, fmt.Sprintf("%s %d is given nil, not a function", option, len(*to)+1))
	}
	*to = append(*to, f)
}

// Filter keeps the operations f returns true for; the others get no
// command. Several filters must all keep an operation.
func Filter(f func(op *Operation) bool) Option {
	return func(o *options) { addFunc(o, "Filter", &o.filters, f) }
}

// FilterArgs keeps the arguments f returns true for; a dropped argument is
// neither a flag nor sent (the server's default applies). A required
// argument with no default cannot be dropped: Generate fails, naming it.
func FilterArgs(f func(op *Operation, arg *ast.ArgumentDefinition) bool) Option {
	return func(o *options) { addFunc(o, "FilterArgs", &o.argFilters, f) }
}

// FilterFields keeps the fields f returns true for in generated selections
// and table columns (typ is the object, interface or union that holds
// field). A command can still ask for a dropped field with --select, and
// one that its paging reads (a next cursor) is asked for all the same, with
// a note in the summary.
func FilterFields(f func(typ *ast.Definition, field *ast.FieldDefinition) bool) Option {
	return func(o *options) { addFunc(o, "FilterFields", &o.fieldFilter, f) }
}

// Hook changes the command model before the code is written: rename,
// regroup, make an argument positional, secret or filled by the app, page
// a command, confirm one, set its output, add or remove commands, and
// every list-wide setting. Hooks run in order.
func Hook(f func(m *Model) error) Option {
	return func(o *options) { addFunc(o, "Hook", &o.hooks, f) }
}

// Templates adds template text, parsed after the built-in templates. A
// {{define "name"}} of a built-in block (header, list, settings, command,
// arg) replaces it; a define whose name is a file name ("extra_gen.go") is
// rendered with the Model and written to Output as that file (gofmt'd when
// it ends in .go). A define that is neither, and that no template calls,
// fails Generate.
func Templates(texts ...string) Option {
	return func(o *options) { o.templates = append(o.templates, texts...) }
}

// Result is one generation: the model after the hooks, the rendered files
// (name to content) and the summary.
type Result struct {
	Model   *Model
	Files   map[string][]byte
	Summary Summary
}

// Generate reads the schema, builds the command model, runs the hooks and
// writes the generated files to cfg.Output. It returns the summary (paged
// commands, hints, notes, with one for each file it wrote there before and
// no longer does, and the changes since the list it wrote there last time) for the caller to print (Summary.Text).
func Generate(cfg Config, opts ...Option) (*Summary, error) {
	if cfg.Output == "" {
		return nil, errors.New("commandgen: Config.Output is required")
	}
	res, err := Build(cfg, opts...)
	if err != nil {
		return nil, err
	}
	changes, note := compareWithPrevious(cfg.Output, res.Files, res.Model.List, commandspec.MountInput{Flags: cfg.Flags, ClashPrefix: cfg.ClashPrefix})
	res.Summary.Changes = changes
	if note != "" {
		res.Summary.Notes = append(res.Summary.Notes, note)
	}
	res.Summary.Notes = append(res.Summary.Notes, noteLeftovers(cfg.Output, res.Files)...)
	if err := res.write(cfg.Output); err != nil {
		return nil, fmt.Errorf("commandgen: %w", err)
	}
	return &res.Summary, nil
}

// write puts the files into dir, making it when it is missing.
func (res *Result) write(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	names := make([]string, 0, len(res.Files))
	for name := range res.Files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), res.Files[name], 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Build is Generate without writing: the model, the files and the summary,
// with no changes part (it compares nothing with Config.Output). Tests and
// tools that compare the output use it.
func Build(cfg Config, opts ...Option) (*Result, error) {
	res, err := build(cfg, opts)
	if err != nil {
		return nil, fmt.Errorf("commandgen: %w", err)
	}
	return res, nil
}

// build is Build; Build puts the package's name before its errors.
func build(cfg Config, opts []Option) (*Result, error) {
	var o options
	for i, opt := range opts {
		if opt == nil {
			o.missing = append(o.missing, fmt.Sprintf("option %d is nil", i+1))
			continue
		}
		opt(&o)
	}
	if len(o.missing) > 0 {
		return nil, errors.New(strings.Join(o.missing, "\n"))
	}
	if len(cfg.Schema) == 0 {
		return nil, errors.New("Config.Schema names no schema file")
	}
	pkg := cfg.Package
	if pkg == "" {
		pkg = filepath.Base(cfg.Output)
	}
	if !isPackageName(pkg) {
		return nil, fmt.Errorf("Config.Package %q is not a Go package name; set it", pkg)
	}
	for k, kind := range cfg.Scalars {
		if !slices.Contains(commandspec.ScalarKinds, kind) {
			return nil, fmt.Errorf("Config.Scalars[%q]: %q is not one of %s", k, kind, strings.Join(commandspec.ScalarKinds, ", "))
		}
	}
	if err := cfg.InputObjects.check(); err != nil {
		return nil, err
	}
	if err := commandspec.CheckFlagSettings(cfg.Flags); err != nil {
		return nil, fmt.Errorf("Config.Flags: %w", err)
	}
	if err := commandspec.CheckClashPrefix(cfg.ClashPrefix); err != nil {
		return nil, fmt.Errorf("Config.%w", err)
	}
	schema, err := loadSchema(cfg.Schema)
	if err != nil {
		return nil, err
	}
	if err := checkScalars(schema, cfg.Scalars); err != nil {
		return nil, err
	}
	g := newGenerator(schema, cfg, &o)
	m, err := g.build(pkg)
	if err != nil {
		return nil, err
	}
	if !isPackageName(m.Package) {
		return nil, fmt.Errorf("Model.Package %q is not a Go package name", m.Package)
	}
	files, err := render(m, o.templates, commandspec.LlmsOptions{Flags: cfg.Flags, ClashPrefix: cfg.ClashPrefix})
	if err != nil {
		return nil, err
	}
	return &Result{Model: m, Files: files, Summary: g.summary}, nil
}

// isPackageName is whether Go takes name as a package's: an identifier
// (not cmd-list), no keyword (func) and not "_".
func isPackageName(name string) bool { return token.IsIdentifier(name) && name != "_" }

// checkScalars refuses a Config.Scalars entry that names no scalar of the
// schema: its kind would apply to nothing, without a word. An enum may be
// read as another kind, and an input object as JSON, as it is.
func checkScalars(schema *ast.Schema, scalars map[string]string) error {
	for _, name := range sortedKeys(scalars) {
		def := schema.Types[name]
		switch {
		case def == nil:
			var custom []string
			for _, d := range sortedKeys(schema.Types) {
				if t := schema.Types[d]; t.Kind == ast.Scalar && !t.BuiltIn {
					custom = append(custom, d)
				}
			}
			return fmt.Errorf("Config.Scalars[%q]: the schema has no scalar of that name; it has %s", name, someNames(custom))
		case def.Kind == ast.Scalar || def.Kind == ast.Enum || def.Kind == ast.InputObject && scalars[name] == commandspec.ArgJSON:
		default:
			return fmt.Errorf("Config.Scalars[%q]: %s is an %s type, not a scalar", name, name, strings.ToLower(strings.ReplaceAll(string(def.Kind), "_", " ")))
		}
	}
	return nil
}
