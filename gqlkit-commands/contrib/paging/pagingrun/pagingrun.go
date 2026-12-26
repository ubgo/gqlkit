// Package pagingrun reads the pages of a command with contrib/paging.
package pagingrun

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// First makes the request that of the first page. arg is the variable with
// offset and limit, flag its flag, leftOut what the server takes without it, as
// JSON; size is the rows of a page.
func First(r commands.Request, arg, flag, leftOut string, size int) error {
	list := map[string]any{}
	text := json.RawMessage(cmp.Or(leftOut, "{}"))
	given := r.Variables[arg] != nil
	if given {
		var err error
		if text, err = commands.JSON(r.Variables[arg]); err != nil {
			return err
		}
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&list); err != nil {
		return commands.Usage("--%s is no JSON object: --all sets its offset and limit", flag)
	}
	if list == nil { // null
		list = map[string]any{}
	}
	if given && (list["offset"] != nil || list["limit"] != nil) {
		return commands.Usage("--all reads every row: leave offset and limit out")
	}
	list["offset"], list["limit"] = 0, size
	r.Variables[arg] = list
	return nil
}

// Send sends the request once, or with all once per page, from the request that
// First made. The body is then that of every page, one after the other as the
// server sent them. root is the field with the rows and the page.
func Send(app *commands.App, cmd *cobra.Command, r commands.Request, all bool, root, arg string) ([]byte, error) {
	if !all {
		return app.Send(cmd, r)
	}
	rows, total, body := 0, 0, []byte{}
	fail := func(format string, args ...any) error { // with every page that came
		return &commands.Error{Code: commands.CodeError, Message: fmt.Sprintf(format, args...), Body: body}
	}
	for {
		page, err := app.Send(cmd, r)
		var e *commands.Error
		if errors.As(err, &e) {
			failed := *e
			failed.Body = append(body, e.Body...)
			return nil, &failed
		}
		if err != nil {
			return nil, err
		}
		body = append(body, page...)
		var answer struct {
			Data map[string]*struct {
				Rows []json.RawMessage
				Page struct{ Total json.RawMessage }
			}
		}
		if json.Unmarshal(page, &answer) != nil || answer.Data[root] == nil {
			return nil, fail("the answer is not a page of rows")
		}
		list := answer.Data[root]
		var count *int
		if err := json.Unmarshal([]byte(cmp.Or(string(list.Page.Total), "null")), &count); err != nil {
			return nil, fail("the page.total of the answer is no whole number, so --all cannot know when it has every row")
		}
		if count == nil {
			return nil, fail("the answer has no page.total, so --all cannot know when it has every row")
		}
		rows += len(list.Rows)
		before := ""
		if total > 0 {
			before = fmt.Sprintf(", and %d a page before", total)
		}
		if rows > *count || *count < total || rows < *count && len(list.Rows) == 0 {
			return nil, fail("the server gave %d rows and says there are %d in all%s: the list changed while it was read, or the server does not count it", rows, *count, before)
		}
		if total = *count; rows == total {
			return body, nil
		}
		r.Variables[arg].(map[string]any)["offset"] = rows
	}
}
