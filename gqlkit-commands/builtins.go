package commands

import (
	"os"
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
	var query, file string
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
			return inv.runAPI(cc, query, file, rawVars)
		},
	}
	g.Flags().StringVar(&query, commandspec.APIFlagQuery, "", doc(commandspec.APIFlagQuery))
	g.Flags().StringVar(&file, commandspec.APIFlagFile, "", doc(commandspec.APIFlagFile))
	g.Flags().StringArrayVar(&rawVars, commandspec.APIFlagVar, nil, doc(commandspec.APIFlagVar))
	// The output flags of a generated command (no --select: the document
	// is the selection).
	if err := inv.translationFlags(inv.app.root, g, spec); err != nil {
		return nil, err
	}
	api.AddCommand(g)
	return api, nil
}

// runAPI sends the document of --query or --file with the --var
// variables, as api graphql.
func (inv *invocation) runAPI(cc *cobra.Command, query, file string, rawVars []string) error {
	inv.cmd = cc
	if err := inv.checkOutput(nil); err != nil {
		return err
	}
	doc, err := inv.apiDocument(query, file)
	if err != nil {
		return err
	}
	vars, err := apiVars(rawVars)
	if err != nil {
		return err
	}
	inv.written = append(inv.written, doc)
	cl := &call{command: apiGraphQL, kind: documentKind(doc), doc: doc, vars: vars}
	if err := inv.checkPrintable(nil, doc); err != nil {
		return err
	}
	if inv.g.dryRun {
		return inv.printDryRun(&commandspec.Command{}, cl)
	}
	data, partial, err := inv.call(cl)
	if err != nil {
		return err
	}
	res, err := newResult(nil, data, partial)
	if err != nil {
		return err
	}
	return inv.printResult(nil, res, false)
}

// apiDocument is the document of --query, or of the --file it names ("-"
// for stdin).
func (inv *invocation) apiDocument(query, file string) (string, error) {
	if query != "" && file != "" {
		return "", usage("--query and --file both give the document; pass one of them")
	}
	doc := query
	if file != "" {
		var b []byte
		var err error
		if file == stdinPath {
			s, rerr := inv.readStdin("--file")
			b, err = []byte(s), rerr
		} else {
			b, err = os.ReadFile(file)
		}
		if err != nil {
			return "", usage("--file: cannot read %s", file)
		}
		doc = string(b)
	}
	if strings.TrimSpace(doc) == "" {
		return "", usage("api graphql needs --query or --file")
	}
	return doc, nil
}

// apiVars reads --var NAME=VALUE pairs: a value that is JSON is sent as
// that JSON value, any other as text.
func apiVars(raw []string) (map[string]any, error) {
	vars := map[string]any{}
	for _, kv := range raw {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return nil, usage("--var takes NAME=VALUE (a JSON value, or text)")
		}
		if x, err := decodeJSON([]byte(v)); err == nil {
			vars[k] = x
		} else {
			vars[k] = v
		}
	}
	return vars, nil
}
