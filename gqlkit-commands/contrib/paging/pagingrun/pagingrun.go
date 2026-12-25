// Package pagingrun reads the pages of a command with contrib/paging.
package pagingrun

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Check refuses wrong use before anything is asked or sent: --all beside a
// page of one's own, or neither where the server needs one.
func Check(r commands.Request, all bool, arg, flag string, required bool) error {
	fields, err := fieldsOf(r, arg)
	switch {
	case err != nil:
		return commands.Usage("--%s must be a JSON object", flag)
	case all && (fields["offset"] != nil || fields["limit"] != nil):
		return commands.Usage("--all reads every row: leave offset and limit out")
	case !all && required && r.Variables[arg] == nil:
		return commands.Usage("give --%s, or --all", flag)
	}
	return nil
}

func fieldsOf(r commands.Request, arg string) (fields map[string]json.RawMessage, err error) {
	if given, ok := r.Variables[arg].(json.RawMessage); ok {
		err = json.Unmarshal(given, &fields)
	}
	return fields, err
}

// Send sends the request once, or with all once per page: arg is the
// variable with offset and limit, size the rows of a page. The answer is the
// last page's with the rows of every page in it.
func Send(app *commands.App, cmd *cobra.Command, r commands.Request, all bool, arg string, size int) (json.RawMessage, error) {
	if !all {
		return app.Send(cmd, r)
	}
	fields, err := fieldsOf(r, arg)
	if err != nil {
		return nil, err
	}
	list := map[string]any{}
	for name, value := range fields {
		list[name] = value
	}
	rows, total := []json.RawMessage{}, 0
	for {
		list["offset"], list["limit"] = len(rows), size
		r.Variables[arg] = list
		data, err := app.Send(cmd, r)
		if err != nil {
			return nil, err
		}
		var answer map[string]json.RawMessage
		var page struct {
			Rows []json.RawMessage
			Page struct{ Total *int }
		}
		if json.Unmarshal(data, &answer) != nil || json.Unmarshal(data, &page) != nil || answer == nil {
			return nil, commands.Exit(0, commands.CodeError, "the answer is not a page of rows")
		}
		if page.Page.Total == nil {
			return nil, commands.Exit(0, commands.CodeError, "the server did not say how many rows there are in all, so --all cannot know when it has them")
		}
		rows = append(rows, page.Rows...)
		if now := *page.Page.Total; len(rows) > now || now < total || len(rows) < now && len(page.Rows) == 0 {
			return nil, commands.Exit(0, commands.CodeError, fmt.Sprintf("the server gave %d rows and says there are %d in all, after %d: the list changed while it was read, or the server does not count it", len(rows), now, max(total, now)))
		}
		total = *page.Page.Total
		if len(rows) >= *page.Page.Total {
			if answer["rows"], err = commands.JSON(rows); err != nil {
				return nil, err
			}
			return commands.JSON(answer)
		}
	}
}
