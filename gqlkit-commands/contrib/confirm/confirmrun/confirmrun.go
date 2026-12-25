// Package confirmrun asks the question of a command with contrib/confirm.
package confirmrun

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Ask asks question on stderr and returns nil on yes. {name} in the question
// is values[name]. It does not ask with --dry-run, which sends nothing.
func Ask(app *commands.App, cmd *cobra.Command, question string, values map[string]any) error {
	if commands.DryRun(cmd) {
		return nil
	}
	if !app.Terminal(app.In()) {
		return commands.Exit(0, commands.CodeConfirm, cmd.CommandPath()+" asks before it runs, and there is no terminal to ask on: pass -y")
	}
	_, _ = fmt.Fprint(app.Err(), Fill(question, values)+" [y/N] ")
	line, err := bufio.NewReader(app.In()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return commands.Exit(1, commands.CodeDeclined, "not confirmed: nothing was sent")
}

// Fill puts values into a question. A value with control characters, which
// could rewrite the line the person reads, is quoted; an argument that was
// not given shows as (not given).
func Fill(question string, values map[string]any) string {
	var out strings.Builder
	for {
		before, rest, found := strings.Cut(question, "{")
		out.WriteString(before)
		name, after, closed := strings.Cut(rest, "}")
		if !found || !closed {
			if found {
				out.WriteString("{" + rest)
			}
			return out.String()
		}
		text := "(not given)"
		if v, ok := values[name]; ok {
			text = fmt.Sprint(v)
			if raw, ok := v.(interface{ MarshalJSON() ([]byte, error) }); ok {
				b, _ := raw.MarshalJSON()
				text = string(b)
			}
			if quoted := strconv.Quote(text); quoted != `"`+text+`"` {
				text = quoted
			}
		}
		out.WriteString(text)
		question = after
	}
}
