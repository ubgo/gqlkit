package output

import (
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SameText is a text two JSON values share when a Go program that decoded
// one could print the other: field names in any case and order, a number
// as a float64 holds it, a time in any zone.
func SameText(v any) string {
	switch t := v.(type) {
	case map[string]any:
		parts := make([]string, 0, len(t))
		for k, x := range t {
			parts = append(parts, strconv.Quote(Fold(k))+":"+SameText(x))
		}
		slices.Sort(parts)
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		parts := make([]string, len(t))
		for i, x := range t {
			parts[i] = SameText(x)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case json.Number:
		if i, ok := new(big.Int).SetString(t.String(), 10); ok && i.IsInt64() {
			return i.String()
		}
		if f, err := t.Float64(); err == nil {
			return strconv.FormatFloat(f, 'g', -1, 64)
		}
		return t.String()
	case string:
		if at, err := time.Parse(time.RFC3339Nano, t); err == nil {
			return "time " + at.UTC().Format(time.RFC3339Nano)
		}
		return strconv.Quote(t)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
