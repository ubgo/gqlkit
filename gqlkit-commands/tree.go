package commands

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// globals holds the parsed global flags.
type globals struct {
	profile     string
	host        string
	tokenStdin  bool
	output      string
	json        bool
	jq          string
	selectSet   string
	all         bool
	limit       int
	yes         bool
	dryRun      bool
	showSecrets bool
	timeout     time.Duration
	verbose     bool
	trace       bool
	noColor     bool
	noInput     bool
	noHeaders   bool
}

// invocation is the state of one Run: parsed flags and per-run caches.
type invocation struct {
	app  *App
	ctx  context.Context
	list *commandspec.List
	g    globals
	// started is set once cobra accepted the command line.
	started bool

	// Resolved once per run.
	profileName string
	profileSet  bool
	host        string
	token       string
	tokenFrom   string
	tokenDone   bool
	stdinTaken  string // the flag that read stdin, so a second reader is refused

	flags       flagSource // the running command's flags, for value flags
	project     map[string]any
	projectRead bool

	values   map[string]resolvedValue
	resolved map[string]any
	lookups  []map[string]any // dry-run: requests a real run would make first
	// answers caches lookup answers by document and variables, so values
	// whose fallbacks share one query send it once per run.
	answers map[string]any
}

func newInvocation(a *App, ctx context.Context) *invocation {
	return &invocation{app: a, ctx: ctx, list: a.list, values: map[string]resolvedValue{}, resolved: map[string]any{}, answers: map[string]any{}}
}

// pflagSource reads value flags from a cobra flag set.
type pflagSource struct{ fs *pflag.FlagSet }

func (p pflagSource) valueFlag(name string) (string, bool) {
	f := p.fs.Lookup(name)
	if f == nil || !f.Changed {
		return "", false
	}
	return f.Value.String(), true
}

// globalOn reports whether a global flag is mounted.
func (inv *invocation) globalOn(name string) bool { return inv.list.Flags.Global[name] }

// buildTree builds the cobra tree: root, global flags, generated and custom
// commands with their groups and aliases, and the built-ins.
func (inv *invocation) buildTree() *cobra.Command {
	l := inv.list
	root := &cobra.Command{
		Use:           l.App.Name,
		Short:         l.App.Summary,
		Version:       inv.app.version,
		SilenceErrors: true,
		SilenceUsage:  true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: !slices.Contains(l.App.Builtins, commandspec.BuiltinCompletion),
		},
	}
	// started marks that cobra accepted the command line and a command
	// runs; errors before it are usage errors (Run).
	root.PersistentPreRun = func(*cobra.Command, []string) { inv.started = true }
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return usage("%s", safeFlagError(err))
	})
	root.SetHelpCommand(&cobra.Command{Hidden: true, Use: "no-help"})
	inv.globalFlags(root.PersistentFlags())

	for _, c := range l.Commands {
		parent := inv.ensureGroups(root, c.Name)
		leaf := c.Name[strings.LastIndex(c.Name, " ")+1:]
		cc := inv.commandFor(c, leaf)
		parent.AddCommand(cc)
	}
	inv.addBuiltins(root)
	groupsRefuseArgs(root)
	return root
}

// groupsRefuseArgs gives every group without a run of its own (a built-in
// such as api or profile) one that refuses a word it does not know with a
// usage error (exit 2), instead of printing help and exiting 0, and prints
// help when given nothing.
func groupsRefuseArgs(c *cobra.Command) {
	for _, sub := range c.Commands() {
		groupsRefuseArgs(sub)
	}
	if c.HasParent() && c.HasSubCommands() && c.RunE == nil && c.Run == nil {
		c.Args = cobra.ArbitraryArgs
		c.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return unknownSub(cmd)
			}
			return cmd.Help()
		}
	}
}

// unknownSub is the usage error for a word a group does not know.
func unknownSub(cmd *cobra.Command) *Error {
	path := cmd.CommandPath()
	return usage("unknown command for %s; run `%s --help` to list them", path, path)
}

// ensureGroups creates the group commands of a command path and returns
// the parent of its leaf. A group with no verb runs its list command.
func (inv *invocation) ensureGroups(root *cobra.Command, name string) *cobra.Command {
	words := strings.Fields(name)
	parent := root
	path := ""
	for _, w := range words[:len(words)-1] {
		if path != "" {
			path += " "
		}
		path += w
		var found *cobra.Command
		for _, c := range parent.Commands() {
			if c.Name() == w {
				found = c
			}
		}
		if found == nil {
			found = &cobra.Command{
				Use:     w,
				Short:   "Commands for " + w,
				Aliases: inv.list.Groups[path],
				Args:    cobra.ArbitraryArgs,
			}
			group := found
			found.RunE = func(cmd *cobra.Command, args []string) error {
				for _, c := range group.Commands() {
					if c.Name() == inv.listVerb() && len(args) == 0 {
						return c.RunE(c, args)
					}
				}
				if len(args) > 0 {
					// Never echo the argument (it may be a pasted secret).
					return unknownSub(cmd)
				}
				return cmd.Help()
			}
			parent.AddCommand(found)
		}
		parent = found
	}
	return parent
}

// listVerb is the verb of list queries; a bare group runs it.
func (inv *invocation) listVerb() string {
	if inv.list.ListVerb != "" {
		return inv.list.ListVerb
	}
	return commandspec.DefaultQueryList
}

// commandFor builds the cobra command of one list entry.
func (inv *invocation) commandFor(c *commandspec.Command, leaf string) *cobra.Command {
	use := leaf
	for _, a := range c.Args {
		if a.Positional > 0 {
			p := commandspec.EnvName(a.Name)
			if a.Variadic {
				p += "..."
			}
			use += " " + p
		}
	}
	if c.Custom != nil {
		for _, p := range c.Custom.Positional {
			use += " " + p
		}
		if c.Custom.Passthrough {
			use += " [-- ARGS...]"
		}
	}
	long := c.Doc
	if long == "" {
		long = c.Summary
	}
	var aliases []string
	for _, al := range c.Aliases {
		aliases = append(aliases, al[strings.LastIndex(al, " ")+1:])
	}
	cmd := &cobra.Command{
		Use:     use,
		Short:   c.Summary,
		Long:    long,
		Aliases: aliases,
		Hidden:  c.Hidden,
		Args:    cobra.ArbitraryArgs,
		Example: indentExamples(c.Examples),
	}
	fs := cmd.Flags()
	inv.valueFlags(fs, c.Values)
	if c.Custom != nil && c.Custom.Mode == commandspec.ModeAdd {
		inv.customFlags(fs, c.Custom)
	} else {
		inv.argFlags(fs, c)
		if c.Output != nil && c.Output.FormatFlag != "" {
			fs.StringP(c.Output.FormatFlag, c.Output.FormatShort, "", "output format (same as -o)")
		}
		if c.Custom != nil && c.Custom.Mode == commandspec.ModeReplace {
			inv.customFlags(fs, c.Custom)
		}
	}
	command := c
	cmd.RunE = func(cc *cobra.Command, args []string) error {
		return inv.runEntry(cc, command, args)
	}
	return cmd
}

func indentExamples(ex []string) string {
	out := make([]string, len(ex))
	for i, e := range ex {
		out[i] = "  " + e
	}
	return strings.Join(out, "\n")
}

// globalFlags mounts the global flags that flags.global leaves on.
func (inv *invocation) globalFlags(fs *pflag.FlagSet) {
	g := &inv.g
	short := inv.list.Flags.Short
	on := inv.globalOn
	if on(commandspec.FlagProfile) {
		fs.StringVarP(&g.profile, commandspec.FlagProfile, short[commandspec.FlagProfile], "", "profile to use")
	}
	if on(commandspec.FlagHost) {
		fs.StringVar(&g.host, commandspec.FlagHost, "", "server URL")
	}
	if on(commandspec.FlagTokenStdin) && len(inv.list.Auth.Sources) > 0 && slices.Contains(inv.list.Auth.Sources, commandspec.SourceStdin) {
		fs.BoolVar(&g.tokenStdin, commandspec.FlagTokenStdin, false, "read the token from stdin")
	}
	if on(commandspec.FlagOutput) {
		fs.StringVarP(&g.output, commandspec.FlagOutput, short[commandspec.FlagOutput], "", "output format: "+strings.Join(inv.formatNames(nil), ", "))
	}
	if on(commandspec.FlagJSON) {
		fs.BoolVar(&g.json, commandspec.FlagJSON, false, "compact JSON (same as -o json)")
	}
	if on(commandspec.FlagJQ) {
		fs.StringVar(&g.jq, commandspec.FlagJQ, "", "jq expression over the answer")
	}
	if on(commandspec.FlagSelect) {
		fs.StringVar(&g.selectSet, commandspec.FlagSelect, "", "GraphQL selection that replaces the default")
	}
	if on(commandspec.FlagAll) {
		fs.BoolVar(&g.all, commandspec.FlagAll, false, "follow every page")
	}
	if on(commandspec.FlagLimit) {
		fs.IntVar(&g.limit, commandspec.FlagLimit, 0, "stop after N items")
	}
	if on(commandspec.FlagYes) {
		fs.BoolVarP(&g.yes, commandspec.FlagYes, short[commandspec.FlagYes], false, "answer yes to confirmations")
	}
	if on(commandspec.FlagDryRun) && commandspec.IsTrue(inv.list.Agents.DryRun) {
		fs.BoolVar(&g.dryRun, commandspec.FlagDryRun, false, "print the request and send nothing")
	}
	if on(commandspec.FlagShowSecrets) {
		fs.BoolVar(&g.showSecrets, inv.list.Secrets.ShowFlag, false, "print secret fields unmasked")
	}
	if on(commandspec.FlagTimeout) {
		fs.DurationVar(&g.timeout, commandspec.FlagTimeout, 0, "whole-request timeout")
	}
	if on(commandspec.FlagVerbose) {
		fs.BoolVar(&g.verbose, commandspec.FlagVerbose, false, "log requests to stderr")
	}
	if on(commandspec.FlagTrace) {
		fs.BoolVar(&g.trace, commandspec.FlagTrace, false, "log documents and variables to stderr, secrets redacted")
	}
	if on(commandspec.FlagNoColor) {
		fs.BoolVar(&g.noColor, commandspec.FlagNoColor, false, "no colour")
	}
	if on(commandspec.FlagNoInput) {
		fs.BoolVar(&g.noInput, commandspec.FlagNoInput, false, "never prompt")
	}
	if on(commandspec.FlagNoHeaders) {
		fs.BoolVar(&g.noHeaders, commandspec.FlagNoHeaders, false, "tables without a header row")
	}
	if s := short[commandspec.FlagHelp]; s != "" {
		fs.BoolP(commandspec.FlagHelp, s, false, "help")
	}
}

// valueFlags mounts the flags of the values a command uses.
func (inv *invocation) valueFlags(fs *pflag.FlagSet, values []string) {
	for _, name := range values {
		v := inv.list.Values[name]
		if v == nil || commandspec.OrDefault(v.Flag, "") == "" || fs.Lookup(*v.Flag) != nil {
			continue
		}
		doc := v.Doc
		if doc == "" {
			doc = name
		}
		fs.StringP(*v.Flag, v.Short, "", doc)
	}
}

// customFlags mounts the flags a custom command declares.
func (inv *invocation) customFlags(fs *pflag.FlagSet, c *commandspec.CustomSpec) {
	for _, name := range sortedKeys(c.Flags) {
		if fs.Lookup(name) != nil {
			continue
		}
		d := c.Flags[name]
		switch d.Type {
		case commandspec.CustomFlagBool:
			fs.BoolP(name, d.Short, false, d.Doc)
		case commandspec.CustomFlagInt:
			fs.IntP(name, d.Short, 0, d.Doc)
		case commandspec.CustomFlagList:
			fs.StringArrayP(name, d.Short, nil, d.Doc)
		default:
			fs.StringP(name, d.Short, "", d.Doc)
		}
	}
}

// argFlags mounts the flags of a generated command's arguments.
func (inv *invocation) argFlags(fs *pflag.FlagSet, c *commandspec.Command) {
	for _, a := range c.Args {
		if a.Flag == "" || a.Positional > 0 || fs.Lookup(a.Flag) != nil {
			continue
		}
		doc := argHelp(a)
		switch {
		case a.Secret:
			fs.Bool(a.Flag+"-stdin", false, "read "+a.Name+" from stdin (secret)")
			fs.String(a.Flag, "", "")
			_ = fs.MarkHidden(a.Flag)
		case a.Bool != nil || a.Invert != nil || (a.Kind == commandspec.ArgBool && !a.List):
			fs.BoolP(a.Flag, a.Short, false, doc)
		case a.List:
			fs.StringArrayP(a.Flag, a.Short, nil, doc)
		case a.Kind == commandspec.ArgInt || a.Kind == commandspec.ArgFloat:
			// The text is parsed later with the other values; the type
			// only names the flag's kind in help ("--limit int").
			fs.VarP(&typedText{kind: a.Kind}, a.Flag, a.Short, doc)
		default:
			fs.StringP(a.Flag, a.Short, "", doc)
		}
		if a.HiddenFlag {
			_ = fs.MarkHidden(a.Flag)
		}
	}
}

func argHelp(a *commandspec.Arg) string {
	doc := a.Doc
	var notes []string
	if a.Required {
		notes = append(notes, "required")
	}
	if len(a.Choices) > 0 {
		notes = append(notes, "one of "+strings.Join(a.Choices, "|"))
	}
	if a.File {
		notes = append(notes, "a file path, or - for stdin")
	}
	if a.Kind == commandspec.ArgObject || a.Kind == commandspec.ArgJSON {
		notes = append(notes, "JSON, @file or -")
	}
	if len(notes) > 0 {
		if doc != "" {
			doc += " "
		}
		doc += "(" + strings.Join(notes, "; ") + ")"
	}
	return doc
}

// flagValueInError matches pflag's `invalid argument "VALUE" for` so a flag
// error never echoes a value (S3).
var flagValueInError = regexp.MustCompile(`invalid argument ".*" for`)

func safeFlagError(err error) string {
	return flagValueInError.ReplaceAllString(err.Error(), "invalid value for")
}

// openBrowser opens a URL with the platform's opener.
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open %s: %w", url, err)
	}
	return cmd.Process.Release()
}

// typedText is a string flag whose help names another kind (int, float):
// the runner parses the text with the rest of the values, so a wrong value
// is a usage error that names the flag, but help still says "int".
type typedText struct {
	text string
	kind string
}

func (t *typedText) String() string     { return t.text }
func (t *typedText) Set(v string) error { t.text = v; return nil }
func (t *typedText) Type() string       { return t.kind }

// flagText is the text of a string-like flag: a plain string flag or a
// typedText one ("" for any other kind or a missing flag).
func flagText(fs *pflag.FlagSet, name string) string {
	fl := fs.Lookup(name)
	if fl == nil {
		return ""
	}
	if _, ok := fl.Value.(*typedText); ok || fl.Value.Type() == "string" {
		return fl.Value.String()
	}
	return ""
}
