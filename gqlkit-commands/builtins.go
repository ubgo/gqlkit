package commands

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// builtins are the commands the runner adds beside the generated ones, as
// the list's Agents settings turn them on: describe and api graphql.
// Version, completion and sign-in are the app's own.
func (inv *invocation) builtins() ([]*cobra.Command, error) {
	var out []*cobra.Command
	if commandspec.IsTrue(inv.list.Agents.Describe) {
		out = append(out, inv.describeCommand())
	}
	if commandspec.IsTrue(inv.list.Agents.RawAPI) {
		api, err := inv.apiCommand()
		if err != nil {
			return nil, err
		}
		out = append(out, api)
	}
	return out, nil
}

// apiCommand is `api graphql`: a raw document through the app's Send, with
// the same output, error mapping and --dry-run as the generated commands.
func (inv *invocation) apiCommand() (*cobra.Command, error) {
	api := &cobra.Command{Use: commandspec.BuiltinAPI, Short: "Raw API calls for what the commands do not cover"}
	var query, file, stdinVar string
	var rawVars []string
	name := inv.app.root.Name()
	spec := commandspec.APIGraphQL()
	doc := func(flag string) string { return spec.Custom.Flags[flag].Doc }
	g := &cobra.Command{
		Use:   "graphql",
		Short: spec.Summary,
		Long:  spec.Summary + ".\n\n" + spec.Doc,
		Args:  cobra.NoArgs,
		Example: "  " + name + " api graphql --query 'query { __typename }'\n" +
			"  " + name + " api graphql --file op.graphql --var id=42",
		RunE: func(cc *cobra.Command, _ []string) error {
			return inv.runAPI(cc, query, file, stdinVar, rawVars)
		},
	}
	g.Flags().StringVar(&query, commandspec.APIFlagQuery, "", doc(commandspec.APIFlagQuery))
	g.Flags().StringVar(&file, commandspec.APIFlagFile, "", doc(commandspec.APIFlagFile))
	g.Flags().StringArrayVar(&rawVars, commandspec.APIFlagVar, nil, doc(commandspec.APIFlagVar))
	g.Flags().StringVar(&stdinVar, commandspec.APIFlagVarStdin, "", doc(commandspec.APIFlagVarStdin))
	// The output flags of a generated command (no --select: the document
	// is the selection).
	if err := inv.translationFlags(inv.app.root, g, spec); err != nil {
		return nil, err
	}
	inv.rawAPI, inv.rawSpec = g, spec
	api.AddCommand(g)
	return api, nil
}

// runAPI sends the document of --query or --file with the --var
// variables (and the one --var-stdin reads), as api graphql.
func (inv *invocation) runAPI(cc *cobra.Command, query, file, stdinVar string, rawVars []string) error {
	inv.cmd = cc
	out, err := inv.stageFor(nil, false)
	if err != nil {
		return err
	}
	doc, err := inv.apiDocument(query, file)
	if err != nil {
		return err
	}
	vars, err := inv.admitVars(inv.list, doc, rawVars, stdinVar, cc.Flags().Changed(commandspec.APIFlagVarStdin))
	if err != nil {
		return err
	}
	inv.written.add(doc)
	cl := inv.admitRaw(apiGraphQL, commandspec.DocumentKind(doc), doc, vars)
	if cc.Flags().Changed(commandspec.APIFlagVarStdin) {
		// The way in for a secret: what stdin gave is never shown.
		cl.secretVars[stdinVar] = true
	}
	if err := out.beforeSend(doc); err != nil {
		return err
	}
	if inv.g.dryRun {
		return inv.printDryRun(&commandspec.Command{}, cl)
	}
	data, partial, err := inv.call(cl)
	if err != nil {
		return err
	}
	res, err := newResult(nil, doc, data, partial)
	if err != nil {
		return err
	}
	return inv.printResult(nil, res)
}

// apiDocument is the document of --query, or of the --file it names ("-"
// for stdin).
func (inv *invocation) apiDocument(query, file string) (string, error) {
	for _, flag := range []string{commandspec.APIFlagQuery, commandspec.APIFlagFile} {
		if f := inv.cmd.Flags().Lookup(flag); f != nil && f.Changed && strings.TrimSpace(f.Value.String()) == "" {
			return "", emptyFlag(specText("--" + f.Name))
		}
	}
	if query != "" && file != "" {
		return "", usage("--query and --file both give the document; pass one of them")
	}
	doc, input := query, specText("--"+commandspec.APIFlagQuery)
	if file != "" {
		input = specText("--" + commandspec.APIFlagFile)
		var err error
		if file == stdinPath {
			if doc, err = inv.readStdin(input, inv.app.limits.input); err != nil {
				return "", err
			}
		} else if doc, err = inv.readFile(file); err != nil {
			return "", inv.fileError(input, err)
		}
	}
	if strings.TrimSpace(doc) == "" {
		return "", usage("api graphql needs --query or --file")
	}
	if err := utf8Text(input, doc); err != nil {
		return "", err
	}
	if query != "" {
		return doc, inv.admitTypedDocument(doc)
	}
	return doc, nil
}
