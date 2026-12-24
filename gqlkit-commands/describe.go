package commands

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// describeCommand prints what the generator wrote about the commands.
func (a *App) describeCommand() *cobra.Command {
	var llms, compact bool
	cmd := &cobra.Command{
		Use: builtinDescribe + " [COMMAND]", Short: "Describe the commands for programs and agents",
		Args: AnyWords(),
	}
	cmd.Flags().BoolVar(&compact, "json", false, "compact JSON")
	if a.set.Llms != nil {
		cmd.Flags().BoolVar(&llms, "llms", false, "the llms.txt page")
	}
	cmd.RunE = func(_ *cobra.Command, words []string) error {
		if llms {
			if compact || len(words) > 0 {
				return usage("--llms prints one whole page; it takes no COMMAND and no --json")
			}
			_, err := a.run.out.Write(a.set.Llms)
			return err
		}
		v, err := a.described(words)
		if err != nil {
			return err
		}
		return JSON.f.Write(a.run.out, v, output.Options{Pretty: a.terminal().Out && !compact})
	}
	return cmd
}

// The built-in commands of a generated list.
const (
	builtinDescribe = "describe"
	builtinAPI      = "api"
)

// described is the whole description, or with the words of a command that one
// alone, under "command". The generator cannot know the flags of the app's
// root, so they are added here.
func (a *App) described(words []string) (any, error) {
	v, err := output.Decode(a.set.Describe)
	all, ok := v.(*output.Object)
	if err != nil || !ok {
		return nil, internal("the description of the commands is no JSON")
	}
	if len(words) > 0 {
		return a.describedOne(all, words)
	}
	if a.opts.Version != "" {
		all.Set("version", a.opts.Version)
	}
	if own := cobraFlags(a.root.PersistentFlags(), "kind", nil); len(own) > 0 {
		all.Set("appFlags", own)
	}
	return all, nil
}

// describedOne describes a command of the list, a group, or a command the
// generator does not know: a built-in, or one of the app's own.
func (a *App) describedOne(all *output.Object, words []string) (any, error) {
	cmd, rest, err := a.root.Find(words)
	if err != nil || len(rest) > 0 {
		return nil, unknownCommand(cmd, append(rest, words...)[0])
	}
	one := named(all, "commands", a.nameOf(cmd))
	group := named(all, "groups", a.nameOf(cmd))
	if group != nil {
		one = a.describedGroup(cmd, group, named(all, "commands", textOf(group, "runs")))
	} else if one == nil {
		one = a.describedCobra(cmd)
	}
	out := &output.Object{}
	out.Set("app", all.Values["app"])
	if a.opts.Version != "" {
		out.Set("version", a.opts.Version)
	}
	out.Set("command", one)
	typesOf(all, one, out)
	out.Set("exitCodes", all.Values["exitCodes"])
	out.Set("subCodes", all.Values["subCodes"])
	return out, nil
}

// named is the entry of a list of the description with a name.
func named(all *output.Object, list, name string) *output.Object {
	entries, _ := all.Values[list].([]any)
	for _, e := range entries {
		if o, ok := e.(*output.Object); ok && name != "" && textOf(o, "name") == name {
			return o
		}
	}
	return nil
}

func textOf(o *output.Object, key string) string {
	s, _ := o.Values[key].(string)
	return s
}

// describedGroup is a group: its commands, and what the list it runs when it
// is called alone takes and prints.
func (a *App) describedGroup(cmd *cobra.Command, group, runs *output.Object) *output.Object {
	o := &output.Object{}
	copyKeys(o, group, "name", "aliases")
	o.Set("kind", "group")
	copyKeys(o, group, "summary")
	o.Set("commands", subcommands(cmd))
	copyKeys(o, group, "runs")
	if runs != nil {
		copyKeys(o, runs, "flags", "filled", "runnerFlags", "confirm", "output", "paging", "returns")
		return o
	}
	o.Set("flags", []any{})
	o.Set("runnerFlags", a.runnerFlagsOf(cmd))
	return o
}

func copyKeys(to, from *output.Object, keys ...string) {
	for _, k := range keys {
		if v, has := from.Values[k]; has {
			to.Set(k, v)
		}
	}
}

// subcommands names the commands under cmd that help shows.
func subcommands(cmd *cobra.Command) []any {
	names := []any{}
	for _, sub := range cmd.Commands() {
		if !sub.Hidden {
			names = append(names, sub.Name())
		}
	}
	return names
}

// describedCobra is a command as cobra knows it: "builtin" for describe and
// api, "app" for one of the app's own.
func (a *App) describedCobra(cmd *cobra.Command) *output.Object {
	o := &output.Object{}
	o.Set("name", a.nameOf(cmd))
	if len(cmd.Aliases) > 0 {
		o.Set("aliases", cmd.Aliases)
	}
	kind := "app"
	switch top, _, _ := strings.Cut(a.nameOf(cmd), " "); top {
	case builtinDescribe:
		kind = "builtin"
	case builtinAPI:
		if a.set.RawAPI {
			kind = "builtin"
		}
	}
	o.Set("kind", kind)
	if cmd.Hidden {
		o.Set("hidden", true)
	}
	o.Set("summary", cmd.Short)
	if cmd.Long != "" && cmd.Long != cmd.Short {
		o.Set("doc", cmd.Long)
	}
	if cmd.Example != "" {
		o.Set("example", cmd.Example)
	}
	if subs := subcommands(cmd); len(subs) > 0 {
		o.Set("commands", subs)
	}
	runner := a.runnerFlagsOf(cmd)
	o.Set("flags", cobraFlags(cmd.NonInheritedFlags(), "type", runner))
	o.Set("runnerFlags", runner)
	if out := a.flagsOf(cmd).out; out != nil {
		var names []string
		for _, f := range out.spec.Formats {
			names = append(names, f.f.Name)
		}
		formats := &output.Object{}
		formats.Set("formats", names)
		o.Set("output", formats)
	}
	return o
}

// cobraFlags are flags as cobra has them, but help and those in without. The
// kind of value stands under kindKey.
func cobraFlags(set *pflag.FlagSet, kindKey string, without []any) []any {
	flags := []any{}
	set.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" || slices.ContainsFunc(without, func(v any) bool { return textOf(v.(*output.Object), "flag") == f.Name }) {
			return
		}
		flag := &output.Object{}
		flag.Set("flag", f.Name)
		if f.Shorthand != "" {
			flag.Set("short", f.Shorthand)
		}
		flag.Set(kindKey, f.Value.Type())
		if f.Usage != "" {
			flag.Set("doc", f.Usage)
		}
		flags = append(flags, flag)
	})
	return flags
}

// runnerFlagsOf are the runner's flags of a command the generator does not know:
// the key an app names each by, and its name there.
func (a *App) runnerFlagsOf(cmd *cobra.Command) []any {
	flags := []any{}
	for _, key := range []string{FlagOutput, FlagJSON, FlagJQ, FlagYes, FlagDryRun, FlagShowSecrets, FlagNoHeaders} {
		name, short := a.nameOn(cmd, key)
		f := cmd.Flags().Lookup(name)
		if f == nil {
			continue
		}
		if _, runner := f.Value.(*ownFlag); !runner {
			continue
		}
		flag := &output.Object{}
		flag.Set("key", key)
		flag.Set("flag", name)
		if short != "" {
			flag.Set("short", short)
		}
		flags = append(flags, flag)
	}
	return flags
}

// typesOf sets the input types the flags of one command take, those inside them
// too, and the enums they use.
func typesOf(all, one, out *output.Object) {
	inputs, enums := &output.Object{}, &output.Object{}
	from := func(key string) *output.Object {
		if o, ok := all.Values[key].(*output.Object); ok {
			return o
		}
		return &output.Object{}
	}
	var add func(typ string)
	add = func(typ string) {
		typ, _, _ = strings.Cut(typ, " ")
		name := strings.Trim(typ, "[]!")
		if v, is := from("enums").Values[name]; is {
			enums.Set(name, v)
		}
		fields, is := from("inputs").Values[name].(*output.Object)
		if _, seen := inputs.Values[name]; !is || seen {
			return
		}
		inputs.Set(name, fields)
		for _, k := range fields.Keys {
			add(textOf(fields, k))
		}
	}
	flags, _ := one.Values["flags"].([]any)
	for _, f := range flags {
		add(textOf(f.(*output.Object), "type"))
	}
	if len(inputs.Keys) > 0 {
		out.Set("inputs", inputs)
	}
	if len(enums.Keys) > 0 {
		out.Set("enums", enums)
	}
}
