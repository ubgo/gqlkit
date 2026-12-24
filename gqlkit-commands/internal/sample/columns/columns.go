// Package columns holds the output code of the sample app.
package columns

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Tags is a widget's tags in one cell.
func Tags(row map[string]any) string {
	tags, _ := row["tags"].([]any)
	texts := make([]string, len(tags))
	for i, t := range tags {
		texts[i], _ = t.(string)
	}
	return strings.Join(texts, ",")
}

// Markdown writes widgets as a Markdown list.
func Markdown(w io.Writer, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var rows []struct{ ID, Name string }
	if err := json.Unmarshal(b, &rows); err != nil {
		return fmt.Errorf("markdown needs a list of widgets: %w", err)
	}
	for _, r := range rows {
		if _, err := fmt.Fprintf(w, "- %s (`%s`)\n", r.Name, r.ID); err != nil {
			return err
		}
	}
	return nil
}
