package commands

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// builtins are the commands the runner adds beside the generated ones, as
// the config's agents section turns them on: describe (and its hidden
// alias commands) and api graphql. Version, completion and sign-in are the
// app's own.
func (inv *invocation) builtins() []*cobra.Command {
	var out []*cobra.Command
	if commandspec.IsTrue(inv.list.Agents.Describe) {
		out = append(out, inv.describeCommand(), inv.commandsAlias())
	}
	if commandspec.IsTrue(inv.list.Agents.RawAPI) {
		out = append(out, inv.apiCommand())
	}
	return out
}

// apiCommand is `api graphql`: a raw document through the app's Send, with
// the same output, error mapping and --dry-run as the generated commands.
func (inv *invocation) apiCommand() *cobra.Command {
	api := &cobra.Command{Use: commandspec.BuiltinAPI, Short: "Raw API calls for what the commands do not cover"}
	var query, file string
	var rawVars []string
	name := inv.app.root.Name()
	g := &cobra.Command{
		Use:   "graphql",
		Short: "Send a GraphQL document; prints the data object",
		Args:  cobra.NoArgs,
		Example: "  " + name + " api graphql --query 'query { __typename }'\n" +
			"  " + name + " api graphql --file op.graphql --var id=42",
		RunE: func(cc *cobra.Command, _ []string) error {
			inv.cmd = cc
			doc := query
			if file != "" {
				var b []byte
				var err error
				if file == "-" {
					s, rerr := inv.readStdin("file")
					b, err = []byte(s), rerr
				} else {
					b, err = os.ReadFile(file)
				}
				if err != nil {
					return usage("--file: cannot read %s", file)
				}
				doc = string(b)
			}
			if strings.TrimSpace(doc) == "" {
				return usage("api graphql needs --query or --file")
			}
			vars := map[string]any{}
			for _, kv := range rawVars {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return usage("--var takes NAME=VALUE (a JSON value, or text)")
				}
				var x any
				if json.Unmarshal([]byte(v), &x) != nil {
					x = v
				}
				vars[k] = x
			}
			cl := &call{command: "api graphql", kind: kindOfDoc(strings.TrimSpace(doc)), doc: doc, vars: vars}
			if inv.g.dryRun {
				return inv.printDryRun(&commandspec.Command{}, cl)
			}
			resp, err := inv.send(cl)
			var partial *Error
			if err != nil {
				e, ok := err.(*Error)
				if !ok || e.Exit != commandspec.ExitPartial || resp == nil {
					return err
				}
				partial = e
			}
			data, err := inv.unwrap(cl, resp)
			if err != nil {
				return err
			}
			if err := inv.print(nil, data, false); err != nil {
				return err
			}
			if partial != nil {
				return partial
			}
			return nil
		},
	}
	g.Flags().StringVar(&query, "query", "", "GraphQL document")
	g.Flags().StringVar(&file, "file", "", "file holding the document, or - for stdin")
	g.Flags().StringArrayVar(&rawVars, "var", nil, "variable NAME=VALUE (repeatable)")
	// The output flags of a generated command (no --select: the document
	// is the selection).
	_ = inv.translationFlags(inv.app.root, g, &commandspec.Command{Name: "api graphql", Kind: commandspec.KindCustom})
	api.AddCommand(g)
	return api
}
