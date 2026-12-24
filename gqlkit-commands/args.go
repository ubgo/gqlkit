package commands

import (
	"encoding/json"
	"os"
	"strings"
)

// Enum is the enum value a flag was given, upper or lower case, as the
// schema writes it.
func Enum(flag, value string, values ...string) (string, error) {
	for _, v := range values {
		if v == value {
			return v, nil
		}
	}
	for _, v := range values {
		if strings.EqualFold(v, value) {
			return v, nil
		}
	}
	return "", Usage("--%s takes %s", flag, strings.Join(values, ", "))
}

// Enums is Enum for a flag that takes a list.
func Enums(flag string, given []string, values ...string) ([]string, error) {
	out := make([]string, len(given))
	for i, g := range given {
		v, err := Enum(flag, g, values...)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// ReadJSON is the JSON a flag was given, or that of the file it names with
// @file. The error never repeats the text: it may hold a secret.
func ReadJSON(flag, value string) (json.RawMessage, error) {
	text := []byte(value)
	if file, ok := strings.CutPrefix(value, "@"); ok {
		var err error
		if text, err = os.ReadFile(file); err != nil {
			return nil, Usage("--%s: %v", flag, err)
		}
	}
	if !json.Valid(text) {
		return nil, Usage("--%s is not valid JSON", flag)
	}
	return text, nil
}
