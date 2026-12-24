package player

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Server is a list of numbered rows behind one of the paging styles.
type Server struct {
	Rows int
	// Cap is the most rows of a page, whatever is asked for, and Size what a
	// page has when nobody asks.
	Cap, Size int
	// EmptyEvery makes every such page an empty one that goes on (cursors).
	EmptyEvery int
	// Fault goes wrong on page FaultAt, the first being 1.
	Fault   string
	FaultAt int

	last int // where the page before began
}

type page struct {
	size, offset, number *int
	cursor               *string
}

// asked reads the variables of every style.
func asked(vars json.RawMessage) (page, error) {
	var v struct {
		First, Size, Limit, Offset, Page *int
		After, Token                     *string
		List, Window                     *struct{ Size, Page, Limit, Offset *int }
	}
	if err := json.Unmarshal(vars, &v); err != nil {
		return page{}, err
	}
	p := page{size: or(v.First, or(v.Size, v.Limit)), offset: v.Offset, number: v.Page, cursor: v.After}
	if v.Token != nil {
		p.cursor = v.Token
	}
	if v.List != nil {
		p.size, p.number = v.List.Size, v.List.Page
	}
	if v.Window != nil {
		p.size, p.offset = v.Window.Limit, v.Window.Offset
	}
	return p, nil
}

func or(a, b *int) *int {
	if a != nil {
		return a
	}
	return b
}

// answer is the page number n of a run.
func (s *Server) answer(q commands.Request, n int) (*commands.Response, error) {
	p, err := asked(q.Variables)
	if err != nil {
		return nil, err
	}
	size := s.Size
	if p.size != nil {
		size = *p.size
	}
	size = max(0, min(size, s.Cap))
	from, number := 0, 1
	switch {
	case p.cursor != nil:
		if from, err = strconv.Atoi(strings.Split(*p.cursor, ".")[0]); err != nil {
			return nil, err
		}
	case p.offset != nil:
		from = *p.offset
	case p.number != nil:
		number = *p.number
		from = (number - 1) * size
	}
	from = min(from, s.Rows)
	if strings.HasPrefix(s.Fault, "stuck") {
		from = 0 // it does not look at what page is asked for
	}
	if s.Fault == "repeats" && from == s.Rows && s.Rows > 0 {
		from = max(0, s.last) // its last page, for ever
	}
	to := min(from+size, s.Rows)
	s.last = from
	next := strconv.Itoa(to)
	if s.EmptyEvery > 0 && n%s.EmptyEvery == 0 && to < s.Rows && (q.Operation == "relay" || q.Operation == "cursor") {
		to = from
		next = fmt.Sprintf("%d.%d", from, n) // a cursor nobody has seen
	}
	if s.Fault == "stuck, new cursors" {
		next = fmt.Sprintf("%d.%d", to, n)
	}
	rows := []string{}
	for i := from; i < to; i++ {
		id := strconv.Itoa(i)
		if s.Fault == "equal" { // and nothing is wrong with it
			id = "same"
		}
		rows = append(rows, fmt.Sprintf(`{"id":"%s","name":"row"}`, id))
	}
	if n == s.FaultAt && s.Fault == "loop" && p.cursor != nil {
		next = *p.cursor // the page itself again
	}
	return s.write(q.Operation, "["+strings.Join(rows, ",")+"]", to < s.Rows, next, size, n)
}

// write puts a page into the shape of its field.
func (s Server) write(field, rows string, more bool, next string, size, n int) (*commands.Response, error) {
	fault := ""
	if n == s.FaultAt {
		fault = s.Fault
	}
	total, cursor := s.Rows, `"`+next+`"`
	pages := 0
	if size > 0 {
		pages = (s.Rows + size - 1) / size
	}
	switch s.Fault { // on every page: a count of fewer rows than were sent
	case "counts none":
		total, pages = 0, 0
	case "counts less", "repeats":
		sent, _ := strconv.Atoi(next)
		total, pages = max(0, sent-1), max(0, n-1)
	}
	switch fault {
	case "loop":
		more = true
	case "no way on":
		more, cursor = true, "null"
	case "shrinks":
		if n > 1 { // a first total is nothing to shrink from
			total, pages = 0, 0
		}
	}
	end := map[string]string{
		"relay":  fmt.Sprintf(`"pageInfo":{"hasNextPage":%t,"endCursor":%s}`, more, cursor),
		"cursor": `"next":` + map[bool]string{true: cursor, false: "null"}[more],
		"window": fmt.Sprintf(`"total":%d`, total),
		"strict": fmt.Sprintf(`"total":%d`, total),
		"number": fmt.Sprintf(`"hasMore":%t`, more),
		"pages":  fmt.Sprintf(`"totalPages":%d`, pages),
	}[field]
	if of, on := strings.CutSuffix(s.Fault, " from here"); on && n >= s.FaultAt {
		fault = of
	}
	if s.Fault == "never a mark" {
		fault = "null end"
	}
	switch fault {
	case "null flag":
		end = fmt.Sprintf(`"pageInfo":{"hasNextPage":null,"endCursor":%s}`, cursor)
	case "no flag":
		end = fmt.Sprintf(`"pageInfo":{"endCursor":%s}`, cursor)
	case "no end":
		end = ""
	case "null end":
		end = end[:strings.Index(end, ":")] + ":null"
	}
	items := `"rows":` + rows
	if fault == "no items" {
		items = ""
	}
	body := "{" + strings.Trim(items+","+end, ",") + "}"
	if field == "offset" {
		body = rows
	}
	r := &commands.Response{Status: 200, Data: json.RawMessage(`{"` + field + `":` + body + `}`)}
	switch fault {
	case "error":
		r.Data = nil
		r.Errors = []commands.GraphQLError{{Message: "the list broke", Code: "BROKEN"}}
	case "partial":
		r.Errors = []commands.GraphQLError{{Message: "a row broke", Code: "BROKEN"}}
	case "503", "429", "401":
		r.Data = nil
		r.Status, _ = strconv.Atoi(fault)
	case "gone":
		return nil, fmt.Errorf("connection lost")
	}
	return r, nil
}
