package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// errStale is returned by --check when a generated file would change.
var errStale = errors.New("generated command files are stale; run gqlkit generate-commands")

// generateCommandsFlags are the flags of the generate-commands subcommand.
type generateCommandsFlags struct {
	schema  []string
	config  string
	output  string
	check   bool
	print   bool
	summary bool
}

// newGenerateCommandsCmd builds `gqlkit generate-commands`: schema plus
// commands.config.jsonc to commands.gen.json and llms.txt.
func newGenerateCommandsCmd() *cobra.Command {
	var f generateCommandsFlags
	cmd := &cobra.Command{
		Use:   "generate-commands",
		Short: "Generate a command list (commands.gen.json) for a gqlkit-commands app",
		Long: `Reads a GraphQL schema and commands.config.jsonc and writes commands.gen.json
(the command list an app embeds and hands to the gqlkit-commands runner) and
llms.txt (a page describing the app for AI agents).`,
		Example: `  gqlkit generate-commands -s 'schema/*.graphql' -c commands.config.jsonc -o gen
  gqlkit generate-commands --check   # exit 1 when the committed files are stale
  gqlkit generate-commands --summary # paged and unpaged commands and hints, as JSON`,
		Args: noPositionalArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runGenerateCommands(cmd, f)
		},
	}
	cmd.Flags().StringSliceVarP(&f.schema, "schema", "s", nil, "SDL file globs (default: schema.files in the config)")
	cmd.Flags().StringVarP(&f.config, "config", "c", commandspec.DefaultConfigFile, "Config file")
	cmd.Flags().StringVarP(&f.output, "output", "o", "gen", "Output folder")
	cmd.Flags().BoolVar(&f.check, "check", false, "Write nothing; exit 1 when the files would change")
	cmd.Flags().BoolVar(&f.print, "print", false, "Print the command list to stdout instead of writing files")
	cmd.Flags().BoolVar(&f.summary, "summary", false, "Print the summary (paged commands and their style, unpaged list commands, hints) as JSON to stdout instead of writing files")
	return cmd
}

func runGenerateCommands(cmd *cobra.Command, f generateCommandsFlags) error {
	out, err := commandgen.FromFiles(f.config, f.schema, resolveVersion(version, debug.ReadBuildInfo))
	if err != nil {
		return err
	}
	// The generator's notes (a field flag that kept its prefix, and why)
	// go to stderr in every mode, so the config author sees each clash.
	for _, n := range out.Notes {
		fmt.Fprintln(cmd.ErrOrStderr(), "note:", n)
	}
	if f.summary {
		b, err := json.MarshalIndent(out.Summary, "", "  ")
		if err != nil {
			return err
		}
		_, err = cmd.OutOrStdout().Write(append(b, '\n'))
		return err
	}
	// The summary goes to stderr on every run, so a wrong guess (a list
	// left unpaged, a shape the config could page) shows at once.
	fmt.Fprint(cmd.ErrOrStderr(), out.Summary.Text())
	if f.print {
		_, err := cmd.OutOrStdout().Write(out.Files[commandspec.ListFile])
		return err
	}
	names := slices.Sorted(maps.Keys(out.Files))
	if f.check {
		var stale []string
		for _, n := range names {
			have, err := os.ReadFile(filepath.Join(f.output, n))
			if err != nil || !bytes.Equal(have, out.Files[n]) {
				stale = append(stale, filepath.Join(f.output, n))
			}
		}
		if len(stale) > 0 {
			return fmt.Errorf("%w: %v", errStale, stale)
		}
		return nil
	}
	if err := os.MkdirAll(f.output, 0o755); err != nil {
		return err
	}
	for _, n := range names {
		p := filepath.Join(f.output, n)
		if err := os.WriteFile(p, out.Files[n], 0o644); err != nil {
			return err
		}
		fmt.Fprintln(cmd.ErrOrStderr(), "wrote", p)
	}
	return nil
}
