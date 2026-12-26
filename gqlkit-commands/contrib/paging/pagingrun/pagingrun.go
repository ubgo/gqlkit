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

// Check refuses wrong use before anything is asked or sent: --all beside a
// page of one's own, or neither where the server needs one. arg is the
// variable with offset and limit, flag its flag.
func Check(r commands.Request, all bool, arg, flag string, required bool) error {
	fields, err := fieldsOf(r, arg, "")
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

// fieldsOf are the fields of the argument; when it was not given, those the
// server would take (leftOut).
func fieldsOf(r commands.Request, arg, leftOut string) (fields map[string]any, err error) {
	text := json.RawMessage(leftOut)
	if v := r.Variables[arg]; v != nil {
		if text, err = commands.JSON(v); err != nil {
			return nil, err
		}
	}
	if len(text) > 0 {
		dec := json.NewDecoder(bytes.NewReader(text))
		dec.UseNumber()
		err = dec.Decode(&fields)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	return fields, err
}

// Send sends the request once, or with all once per page: leftOut is what the
// server takes without the argument, size the rows of a page. The Body is then
// that of every page, one after the other as the server sent them, and Data,
// for a table, the last page's with the rows of every page in it.
func Send(app *commands.App, cmd *cobra.Command, r commands.Request, all bool, arg, leftOut string, size int) (*commands.Response, error) {
	if !all {
		return app.Send(cmd, r)
	}
	list, err := fieldsOf(r, arg, leftOut)
	if err != nil {
		return nil, err
	}
	rows, total, body := []json.RawMessage{}, 0, []byte{}
	fail := func(format string, args ...any) error { // with every page that came
		return &commands.Error{Code: commands.CodeError, Message: fmt.Sprintf(format, args...), Body: body}
	}
	add := func(page []byte) { // on a terminal indented, as one page is
		var out bytes.Buffer
		if app.Terminal(app.Out()) && json.Indent(&out, bytes.TrimSpace(page), "", "  ") == nil {
			page = append(out.Bytes(), '\n')
		}
		body = append(body, page...)
	}
	for {
		list["offset"], list["limit"] = len(rows), size
		r.Variables[arg] = list
		response, err := app.Send(cmd, r)
		var e *commands.Error
		if errors.As(err, &e) {
			add(e.Body)
			failed := *e
			failed.Body = body
			return nil, &failed
		}
		if err != nil {
			return nil, err
		}
		add(response.Body)
		var answer map[string]json.RawMessage
		var page struct {
			Rows []json.RawMessage
			Page struct{ Total json.RawMessage }
		}
		if response.Decode(&answer) != nil || response.Decode(&page) != nil || answer == nil {
			return nil, fail("the answer is not a page of rows")
		}
		var count *int
		if err := json.Unmarshal([]byte(cmp.Or(string(page.Page.Total), "null")), &count); err != nil {
			return nil, fail("the page.total of the answer is no whole number, so --all cannot know when it has every row")
		}
		if count == nil {
			return nil, fail("the answer has no page.total, so --all cannot know when it has every row")
		}
		rows = append(rows, page.Rows...)
		before := ""
		if total > 0 {
			before = fmt.Sprintf(", and %d a page before", total)
		}
		if now := *count; len(rows) > now || now < total || len(rows) < now && len(page.Rows) == 0 {
			return nil, fail("the server gave %d rows and says there are %d in all%s: the list changed while it was read, or the server does not count it", len(rows), now, before)
		}
		total = *count
		if len(rows) >= *count {
			if answer["rows"], err = commands.JSON(rows); err != nil {
				return nil, err
			}
			data, err := commands.JSON(answer)
			return &commands.Response{Body: body, Data: data}, err
		}
	}
}
