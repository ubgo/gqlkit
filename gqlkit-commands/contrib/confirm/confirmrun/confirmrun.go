// Package confirmrun asks the question of a command with contrib/confirm.
package confirmrun

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Question is the Ask of a commands.Guard: it asks question unless answered
// says that there is nothing to ask.
func Question(app *commands.App, cmd *cobra.Command, question string, answered func() bool) func(commands.Request) error {
	return func(r commands.Request) error {
		if answered() {
			return nil
		}
		return Ask(app, cmd, question, r.Shown())
	}
}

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
	if errors.Is(err, io.EOF) { // Ctrl-D leaves the cursor behind the question
		_, _ = fmt.Fprintln(app.Err())
	} else if err != nil {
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
	return placeholder.ReplaceAllStringFunc(question, func(name string) string {
		v, ok := values[strings.Trim(name, "{}")]
		if !ok {
			return "(not given)"
		}
		text := fmt.Sprint(v)
		if raw, ok := v.(json.RawMessage); ok {
			text = string(raw)
		}
		if quoted := strconv.Quote(text); quoted != `"`+text+`"` {
			return quoted
		}
		return text
	})
}

var placeholder = regexp.MustCompile(`\{\w+\}`)
