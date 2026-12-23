// Package shopapi is a fake GraphQL server for the widgets shop
// (schema.graphql), with made-up data. It reads only the root field and
// the variables of a request and answers every field of the records, so
// it is small enough to read in one sitting; the shop app and its tests
// run against it, never against a real API. Two queries misbehave on
// purpose, for the paging guide's safety section: activity repeats a
// cursor and invoices fail one record on their second page.
package shopapi

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// rootField is the first field of the document, after the operation's
// name and variables.
var rootField = regexp.MustCompile(`^[^{]*\{\s*([_A-Za-z][_0-9A-Za-z]*)`)

// Server answers the shop's queries and writes one line per request to
// its log: the root field and the variables, sorted by name.
type Server struct {
	mu  sync.Mutex
	log io.Writer
}

// New returns a server that logs each request to log (io.Discard for
// none).
func New(log io.Writer) *Server {
	return &Server{log: log}
}

// gqlError is one GraphQL error.
type gqlError struct {
	Message    string            `json:"message"`
	Extensions map[string]string `json:"extensions,omitempty"`
}

// ServeHTTP answers one GraphQL request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m := rootField.FindStringSubmatch(body.Query)
	if m == nil {
		http.Error(w, "no root field in the document", http.StatusBadRequest)
		return
	}
	field := m[1]
	s.mu.Lock()
	_, _ = fmt.Fprintln(s.log, logLine(field, body.Variables))
	s.mu.Unlock()
	data, errs := answer(field, args{body.Variables})
	out := map[string]any{"data": map[string]any{field: data}}
	if data == nil {
		out["data"] = nil
	}
	if len(errs) > 0 {
		out["errors"] = errs
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// logLine is "field name=value ...", the variables sorted by name.
func logLine(field string, vars map[string]any) string {
	parts := []string{field}
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		parts = append(parts, fmt.Sprintf("%s=%v", k, vars[k]))
	}
	return strings.Join(parts, " ")
}

// args reads a request's variables.
type args struct{ vars map[string]any }

// int is a whole-number argument, or def when it was not sent.
func (a args) int(name string, def int) int {
	if v, ok := a.vars[name].(float64); ok {
		return int(v)
	}
	return def
}

// str is a string argument, or "" when it was not sent.
func (a args) str(name string) string {
	v, _ := a.vars[name].(string)
	return v
}

// record builds one made-up record by its number (from 1).
type record func(i int) map[string]any

var (
	product record = func(i int) map[string]any {
		return map[string]any{"id": id("p", i), "title": fmt.Sprintf("Widget %d", i), "priceCents": 500 + i%40*25}
	}
	collection record = func(i int) map[string]any {
		return map[string]any{"id": id("col", i), "name": fmt.Sprintf("Collection %d", i)}
	}
	customer record = func(i int) map[string]any {
		return map[string]any{"id": id("c", i), "email": fmt.Sprintf("customer%d@example.com", i)}
	}
	order record = func(i int) map[string]any {
		return map[string]any{"id": id("o", i), "number": fmt.Sprintf("#%d", 1000+i), "totalCents": 1200 + i*35}
	}
	report record = func(i int) map[string]any {
		return map[string]any{"id": id("r", i), "name": fmt.Sprintf("Week %d sales", i)}
	}
	logEntry record = func(i int) map[string]any {
		return map[string]any{"id": id("l", i), "line": fmt.Sprintf("job %d finished", i)}
	}
	event record = func(i int) map[string]any {
		return map[string]any{"id": id("e", i), "kind": []string{"created", "updated", "deleted"}[i%3]}
	}
	review   record = func(i int) map[string]any { return map[string]any{"id": id("rv", i), "stars": 1 + i%5} }
	activity record = func(i int) map[string]any {
		return map[string]any{"id": id("a", i), "action": fmt.Sprintf("login by alice #%d", i)}
	}
	invoice record = func(i int) map[string]any {
		return map[string]any{"id": id("inv", i), "number": fmt.Sprintf("INV-%04d", i)}
	}
)

func id(prefix string, i int) string { return prefix + strconv.Itoa(i) }

// slice is records from+1 to from+size, clipped to count.
func slice(rec record, from, size, count int) []any {
	out := []any{}
	for i := from + 1; i <= min(from+size, count); i++ {
		out = append(out, rec(i))
	}
	return out
}

// after is the position after a cursor (the record number it carries).
func after(cursor, prefix string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(cursor, prefix))
	return n
}

// next is the cursor after a page that ended at end, or nil at the end.
func next(prefix string, end, count int) any {
	if end >= count {
		return nil
	}
	return id(prefix, end)
}

// answer is the data (and errors) for one request.
func answer(field string, a args) (any, []gqlError) {
	switch field {
	case FieldProducts:
		first := a.int("first", DefaultPageSize)
		if first > MaxProducts {
			return nil, []gqlError{{Message: fmt.Sprintf("first: at most %d products a page", MaxProducts), Extensions: map[string]string{"code": CodeBadRequest}}}
		}
		return relay(product, "p", a.str("after"), first, CountProducts), nil
	case FieldCollections:
		return relay(collection, "col", a.str("after"), a.int("first", DefaultPageSize), CountCollections), nil
	case FieldFeaturedProducts:
		return relay(product, "p", "", CountFeatured, CountFeatured), nil
	case FieldCustomers:
		from, size := after(a.str("after"), "c"), a.int("limit", DefaultPageSize)
		return map[string]any{"customers": slice(customer, from, size, CountCustomers), "nextCursor": next("c", from+size, CountCustomers)}, nil
	case FieldOrders:
		return slice(order, a.int("offset", 0), a.int("limit", DefaultPageSize), CountOrders), nil
	case FieldReports:
		size := a.int("pageSize", DefaultPageSize)
		pageNo := a.int("pageNo", 1) // pages count from 1
		return map[string]any{"rows": slice(report, (pageNo-1)*size, size, CountReports), "totalPages": (CountReports + size - 1) / size}, nil
	case FieldLogs:
		size, page := a.int("perPage", DefaultPageSize), a.int("page", 0) // pages count from 0
		return map[string]any{"entries": slice(logEntry, page*size, size, CountLogs), "hasMore": (page+1)*size < CountLogs}, nil
	case FieldEvents:
		from, size := after(a.str("nextToken"), "e"), a.int("maxResults", DefaultPageSize)
		return map[string]any{"items": slice(event, from, size, CountEvents), "nextToken": next("e", from+size, CountEvents)}, nil
	case FieldReviews:
		from, size := after(a.str("pageToken"), "rv"), a.int("pageSize", DefaultPageSize)
		return map[string]any{"reviews": slice(review, from, size, CountReviews), "nextPageToken": next("rv", from+size, CountReviews)}, nil
	case FieldActivity:
		return faultyActivity(a), nil
	case FieldInvoices:
		return faultyInvoices(a)
	}
	return nil, []gqlError{{Message: "unknown field " + field, Extensions: map[string]string{"code": CodeBadRequest}}}
}

// relay is a Relay connection page after a cursor.
func relay(rec record, prefix, cursor string, first, count int) map[string]any {
	from := after(cursor, prefix)
	end := next(prefix, from+first, count)
	return map[string]any{
		"nodes":    slice(rec, from, first, count),
		"pageInfo": map[string]any{"hasNextPage": end != nil, "endCursor": end},
	}
}

// faultyActivity is a cursor page whose next cursor, from the second page
// on, is the one the first page gave: a server bug that would make a
// naive client read the same pages for ever.
func faultyActivity(a args) map[string]any {
	from, size := after(a.str("after"), "a"), a.int("limit", DefaultPageSize)
	cursor := next("a", from+size, CountActivity)
	if from > 0 {
		cursor = id("a", size)
	}
	return map[string]any{"items": slice(activity, from, size, CountActivity), "nextCursor": cursor}
}

// faultyInvoices is an offset page; on the page holding BrokenInvoice
// that invoice's number is null and an error says why, beside the data,
// as a GraphQL server answers a field it could not resolve.
func faultyInvoices(a args) ([]any, []gqlError) {
	from, size := a.int("offset", 0), a.int("limit", DefaultPageSize)
	page := slice(invoice, from, size, CountInvoices)
	if from >= BrokenInvoice || from+size < BrokenInvoice {
		return page, nil
	}
	page[BrokenInvoice-from-1].(map[string]any)["number"] = nil
	return page, []gqlError{{Message: fmt.Sprintf("invoice inv%d could not be read", BrokenInvoice), Extensions: map[string]string{"code": CodeUnreadable}}}
}
