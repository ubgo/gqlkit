// Package confirmrun asks the question of a command with contrib/confirm.
package confirmrun

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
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
	if !app.Terminal(app.In()) || !app.Terminal(app.Err()) { // a question in a file is seen by nobody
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

// Fill puts values into a question: a list or JSON as the JSON that is sent, a
// text as it is. A text that is empty, ends in a space or has control
// characters, which could rewrite the line the person reads, is quoted. An
// argument that was not given shows as (not given).
func Fill(question string, values map[string]any) string {
	return placeholder.ReplaceAllStringFunc(question, func(name string) string {
		v, ok := values[strings.Trim(name, "{}")]
		if !ok {
			return "(not given)"
		}
		text, ok := v.(string)
		if !ok {
			raw, err := commands.JSON(v)
			if err != nil {
				return strconv.Quote(fmt.Sprint(v))
			}
			var line strings.Builder
			for _, r := range string(raw) {
				if strconv.IsPrint(r) {
					line.WriteRune(r)
				} else {
					line.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
				}
			}
			return line.String()
		}
		if quoted := strconv.Quote(text); quoted != `"`+text+`"` || strings.TrimSpace(text) != text || text == "" {
			return quoted
		}
		return text
	})
}

var placeholder = regexp.MustCompile(`\{\w+\}`)
