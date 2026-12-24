package jqshape

import "testing"

// TestTemplateSkips: what a template writes nothing of, for a field that is
// not there, and every way it writes something all the same.
func TestTemplateSkips(t *testing.T) {
	row := &Value{Kind: Object, Name: "a row", Lacks: func(n string) string { return "no " + n }, Field: func(n string) *Value {
		if n == "id" {
			return &Value{Kind: Text, Name: ".id"}
		}
		return nil
	}}
	rows := &Value{Kind: List, Name: "the answer", Elem: row}
	for text, want := range map[string]string{
		"{{range .}}{{if .live}}{{.id}}{{end}}{{end}}":                          "live",
		"All:\n{{range .}}{{if .live}}{{.id}}{{\"\\n\"}}{{end}}{{end}}":         "live",
		"{{range .}}{{with .live}}on{{end}}\n{{end}}":                           "live",
		"{{range .}}{{if and .id .live}}{{.id}}{{end}}{{end}}":                  "live",
		"{{range .}}{{if and .id (eq .live true)}}{{.id}}{{end}}{{end}}":        "live",
		"{{range .}}{{if .live}}{{if .id}}{{.id}}{{end}}{{end}}{{end}}":         "live",
		"{{range .}}{{if .live}}{{.id}}{{else}}off{{end}}{{end}}":               "",
		"{{range .}}{{if not .live}}{{.id}}{{end}}{{end}}":                      "",
		"{{range .}}{{if or .live .id}}{{.id}}{{end}}{{end}}":                   "",
		"{{range .}}{{.id}}{{if .live}} live{{end}}{{end}}":                     "",
		"{{range .}}{{if .live}}{{.id}}{{end}}{{end}}{{range .}}{{.id}}{{end}}": "",
		"{{range .}}{{if .id}}{{.id}}{{end}}{{end}}":                            "",
		"{{range .}}{{.id}}{{end}}":                                             "",
	} {
		if got := TemplateSkips(text, rows); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}
