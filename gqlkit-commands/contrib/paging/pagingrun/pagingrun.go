// Package pagingrun reads the pages of a command with contrib/paging.
package pagingrun

import (
	"encoding/json"
	"fmt"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Check refuses wrong use before anything is asked or sent: --all beside a
// page of one's own, or neither where the server needs one.
func Check(all *bool, arg, flag string, required bool) func(commands.Request) error {
	return func(r commands.Request) error {
		fields, err := fieldsOf(r, arg, "")
		switch {
		case err != nil:
			return err
		case *all && (given(fields["offset"]) || given(fields["limit"])):
			return commands.Usage("--all reads every row: leave offset and limit out")
		case !*all && required && r.Variables[arg] == nil:
			return commands.Usage("give --%s, or --all", flag)
		}
		return nil
	}
}

func given(field json.RawMessage) bool { return field != nil && string(field) != "null" }

// fieldsOf are the fields of the argument, whoever set it and as what Go
// type; when nobody did, those the server would take (leftOut).
func fieldsOf(r commands.Request, arg, leftOut string) (fields map[string]json.RawMessage, err error) {
	text := json.RawMessage(leftOut)
	if v := r.Variables[arg]; v != nil {
		if text, err = commands.JSON(v); err != nil {
			return nil, err
		}
	}
	if len(text) > 0 && json.Unmarshal(text, &fields) != nil {
		return nil, commands.Usage("%s must be a JSON object", arg)
	}
	return fields, nil
}

// Send sends the request once, or with all once per page: arg is the
// variable with offset and limit, leftOut what the server takes without it,
// size the rows of a page. The answer is the last page's with the rows of
// every page in it.
func Send(all *bool, arg, leftOut string, size int) func(commands.Request, func(commands.Request) (json.RawMessage, error)) (json.RawMessage, error) {
	return func(r commands.Request, send func(commands.Request) (json.RawMessage, error)) (json.RawMessage, error) {
		if !*all {
			return send(r)
		}
		fields, err := fieldsOf(r, arg, leftOut)
		if err != nil {
			return nil, err
		}
		list := map[string]any{}
		for name, value := range fields {
			list[name] = value
		}
		return pages(r, send, arg, list, size)
	}
}

func pages(r commands.Request, send func(commands.Request) (json.RawMessage, error), arg string, list map[string]any, size int) (json.RawMessage, error) {
	rows, total := []json.RawMessage{}, 0
	for {
		list["offset"], list["limit"] = len(rows), size
		r.Variables[arg] = list
		data, err := send(r)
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
