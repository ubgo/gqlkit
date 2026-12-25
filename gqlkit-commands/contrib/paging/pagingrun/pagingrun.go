// Package pagingrun reads the pages of a command with contrib/paging.
package pagingrun

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Send sends the request once, or with all once per page: arg is the
// variable with offset and limit, size the rows of a page. The answer is the
// last page's with the rows of every page in it.
func Send(app *commands.App, cmd *cobra.Command, r commands.Request, all bool, arg string, size int) (json.RawMessage, error) {
	if !all {
		return app.Send(cmd, r)
	}
	fields := map[string]json.RawMessage{}
	if given, ok := r.Variables[arg].(json.RawMessage); ok {
		if err := json.Unmarshal(given, &fields); err != nil {
			return nil, commands.Usage("the %s given must be a JSON object", arg)
		}
	}
	if fields["offset"] != nil || fields["limit"] != nil {
		return nil, commands.Usage("--all reads every row: leave offset and limit out")
	}
	list := map[string]any{}
	for name, value := range fields {
		list[name] = value
	}
	rows := []json.RawMessage{}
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
		if len(rows) > *page.Page.Total {
			return nil, commands.Exit(0, commands.CodeError, fmt.Sprintf("the server gave %d rows and says there are %d in all: the list changed while it was read, or the server does not count it", len(rows), *page.Page.Total))
		}
		if len(rows) < *page.Page.Total && len(page.Rows) == 0 {
			return nil, commands.Exit(0, commands.CodeError, "the list changed while it was read: run the command again")
		}
		if len(rows) >= *page.Page.Total {
			if answer["rows"], err = json.Marshal(rows); err != nil {
				return nil, err
			}
			return json.Marshal(answer)
		}
	}
}
