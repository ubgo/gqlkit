// Package confirmrun asks the question of a command with contrib/confirm.
package confirmrun

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// The error codes. App.ExitCodes may give CodeRequired another exit code than
// 2; CodeDeclined is always exit 1.
const (
	// CodeRequired is a question nobody could be asked.
	CodeRequired = "confirmation_required"
	// CodeDeclined is a question answered with no.
	CodeDeclined = "declined"
)

// Ask asks question on stderr and returns nil on yes. {name} in the question
// is values[name].
func Ask(app *commands.App, cmd *cobra.Command, question string, values map[string]any) error {
	if !app.Terminal(app.In()) || !app.Terminal(app.Err()) { // a question in a file is seen by nobody
		return commands.Exit(cmp.Or(app.ExitCodes[CodeRequired], 2), CodeRequired, cmd.CommandPath()+" asks before it runs, and there is no terminal to ask on: pass -y")
	}
	_, _ = fmt.Fprint(app.Err(), Fill(question, values)+" [y/N] ")
	line, err := bufio.NewReader(app.In()).ReadString('\n')
	if errors.Is(err, io.EOF) { // Ctrl-D leaves the cursor behind the question
		_, _ = fmt.Fprintln(app.Err())
	} else if err != nil {
		return commands.Usage("the answer cannot be read: %v", err)
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return commands.Exit(1, CodeDeclined, "not confirmed: nothing was sent")
}

// Fill puts values into a question: a list or JSON as the JSON that is sent, a
// text as it is. A text that is empty, ends in a space or has control
// characters, which could rewrite the line the person reads, is quoted. An
// argument that was not given shows as (not given), and a value that is a
// slog.LogValuer as that says, which is how Go hides a secret.
func Fill(question string, values map[string]any) string {
	return placeholder.ReplaceAllStringFunc(question, func(name string) string {
		v, ok := values[strings.Trim(name, "{}")]
		if !ok {
			return "(not given)"
		}
		if s, ok := v.(slog.LogValuer); ok {
			return s.LogValue().String()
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
					continue
				}
				for _, unit := range utf16.AppendRune(nil, r) { // as JSON writes it
					fmt.Fprintf(&line, `\u%04x`, unit)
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
