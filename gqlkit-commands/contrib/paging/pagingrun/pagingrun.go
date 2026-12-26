// Package pagingrun reads the pages of a command with contrib/paging.
package pagingrun

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// First makes the request that of the first page. arg is the variable with
// offset and limit; size is the rows of a page.
func First(r commands.Request, arg string, size int) error {
	var typed map[string]json.RawMessage
	text := json.RawMessage("{}")
	if r.Variables[arg] != nil {
		var err error
		if text, err = commands.JSON(r.Variables[arg]); err != nil {
			return commands.Usage("%v", err)
		}
	}
	if err := json.Unmarshal(text, &typed); err != nil {
		return commands.Usage("--all sets offset and limit in a JSON object, and what was given beside it for that is none")
	}
	for name := range typed {
		if name == "offset" || name == "limit" {
			return commands.Usage("--all reads every row: leave offset and limit out")
		}
	}
	list := page{limit: size}
	if len(typed) > 0 {
		list.typed = string(bytes.TrimSuffix(bytes.TrimPrefix(bytes.TrimSpace(text), []byte("{")), []byte("}"))) + ","
	}
	r.Variables[arg] = list
	return nil
}

// page is the argument with offset and limit: typed is what the person gave
// beside them, as it was typed.
type page struct {
	typed         string
	offset, limit int
}

// MarshalJSON is the object that is sent.
func (p page) MarshalJSON() ([]byte, error) {
	return fmt.Appendf(nil, `{%s"offset":%d,"limit":%d}`, p.typed, p.offset, p.limit), nil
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
		answered, err := app.Send(cmd, r)
		var e *commands.Error
		if errors.As(err, &e) {
			failed := *e
			failed.Body = append(body, e.Body...)
			return nil, &failed
		}
		if err != nil {
			return nil, err
		}
		body = append(body, answered...)
		var answer struct {
			Data map[string]*struct {
				Rows []json.RawMessage
				Page struct{ Total json.RawMessage }
			}
		}
		if json.Unmarshal(answered, &answer) != nil || answer.Data[root] == nil {
			return nil, fail("the answer is not a page of rows")
		}
		list := answer.Data[root]
		var number *float64 // a Float may come as 2.0
		if err := json.Unmarshal([]byte(cmp.Or(string(list.Page.Total), "null")), &number); err != nil || number != nil && (*number != math.Trunc(*number) || math.Abs(*number) > 1<<53) {
			return nil, fail("the page.total of the answer is no whole number, so --all cannot know when it has every row")
		}
		if number == nil {
			return nil, fail("the answer has no page.total, so --all cannot know when it has every row")
		}
		count := int(*number)
		rows += len(list.Rows)
		before := ""
		if total > 0 {
			before = fmt.Sprintf(", and %d a page before", total)
		}
		if rows > count || count < total || rows < count && len(list.Rows) == 0 {
			return nil, fail("the server gave %d rows and says there are %d in all%s: the list changed while it was read, or the server does not count it", rows, count, before)
		}
		if total = count; rows == total {
			return body, nil
		}
		next := r.Variables[arg].(page)
		next.offset = rows
		r.Variables[arg] = next
	}
}
