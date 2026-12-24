package harness

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Raw is a whole HTTP answer in place of the GraphQL one.
type Raw struct {
	// Status is 200 when 0, Type application/json when empty.
	Status int
	Body   string
	Type   string
	Header map[string]string
	// HangUp closes the connection without an answer.
	HangUp bool
}

func (a Raw) write(w http.ResponseWriter) {
	if a.HangUp {
		if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = c.Close()
		}
		return
	}
	if a.Type == "" {
		a.Type = "application/json"
	}
	w.Header().Set("Content-Type", a.Type)
	for k, v := range a.Header {
		w.Header().Set(k, v)
	}
	if a.Status == 0 {
		a.Status = http.StatusOK
	}
	w.WriteHeader(a.Status)
	_, _ = io.WriteString(w, a.Body)
}

// Partial is data with errors beside it.
type Partial struct {
	Data   any
	Errors []map[string]any
}

// Err is an error answer with no data.
func Err(msg, code string) Partial {
	e := map[string]any{"message": msg}
	if code != "" {
		e["extensions"] = map[string]any{"code": code}
	}
	return Partial{Errors: []map[string]any{e}}
}

// RawMode reads the server mode "raw STATUS BODY", or "raw@N STATUS BODY"
// for the answers from the Nth request of a field on.
func RawMode(c *Call) (Raw, bool) {
	word, rest, _ := strings.Cut(c.Mode, " ")
	name, from, _ := strings.Cut(word, "@")
	first, _ := strconv.Atoi(from)
	if name != "raw" || c.N < first {
		return Raw{}, false
	}
	status, body, _ := strings.Cut(rest, " ")
	code, _ := strconv.Atoi(status)
	return Raw{Status: code, Body: body, Type: "text/html"}, true
}

// Sentinel is the secret of a name in a shape ("%" is the name).
func Sentinel(shape, name string) string {
	if shape == "" {
		shape = "SEKRET-%"
	}
	return strings.ReplaceAll(shape, "%", name)
}

// Data is an answer with one root field, whose value is given as JSON.
func Data(field, value string) string { return `{"data":{"` + field + `":` + value + `}}` }

// RowsJSON is n rows with an id and a name, from id 1 on.
func RowsJSON(from, n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"id":"%d","name":"n%d"}`, from+i, from+i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}
