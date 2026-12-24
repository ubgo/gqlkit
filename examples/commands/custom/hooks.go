package main

import (
	"bytes"
	"encoding/json"
	"fmt"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// minKeyLength is the shortest signing key the API accepts.
const minKeyLength = 16

// spellings maps a colour's old spelling to the one the app prints.
var spellings = map[string]string{"grey": "gray"}

// audit is a before hook: with WIDGETS_AUDIT=1 it prints each request's
// command and variables on stderr. Secret variables arrive as
// "[redacted]", so the audit line never holds a key.
// ds:def id=custom-audit-592k85gm
func audit(getenv func(string) string, app *commands.App) commands.Hook {
	return func(h *commands.HookCtx) error {
		if getenv(envAudit) != "1" {
			return nil
		}
		b, err := json.Marshal(map[string]any{"command": h.Command, "variables": h.Variables})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(app.Root().ErrOrStderr(), "audit:", string(b))
		return err
	}
}

// checkKey is a before hook registered with commands.NeedsSecrets: it
// must see the real key to measure it. Without NeedsSecrets it would see
// "[redacted]" and refuse every key.
// ds:def id=custom-checkkey-ssurm5kx
func checkKey(h *commands.HookCtx) error {
	key, _ := h.Variables["key"].(string)
	if len(key) < minKeyLength {
		return commands.Exit(commandspec.ExitUsage, commandspec.CodeUsage, fmt.Sprintf("the key must be at least %d characters", minKeyLength))
	}
	return nil
}

// spelling is an after hook: it rewrites every "color" field the API
// answers in an old spelling, wherever it sits in the data.
// ds:def id=custom-spelling-bct2jfc5
func spelling(h *commands.HookCtx) error {
	var data any
	dec := json.NewDecoder(bytes.NewReader(h.Data))
	dec.UseNumber() // a float64 would round an id past 2^53
	if err := dec.Decode(&data); err != nil {
		return err
	}
	respell(data)
	b, err := json.Marshal(data)
	h.Data = b
	return err
}

// respell walks decoded JSON and rewrites the colour fields in place.
func respell(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && k == "color" && spellings[s] != "" {
				t[k] = spellings[s]
			}
			respell(x)
		}
	case []any:
		for _, x := range t {
			respell(x)
		}
	}
}

// refused is an after hook for a change whose API says in the answer, not as
// a GraphQL error, that it refused it. Without the hook such a run is exit 0.
// ds:def id=custom-refused-4tq8vn2c
func refused(h *commands.HookCtx) error {
	var answer map[string]struct { // by the root field: renameWidget
		UserErrors []struct{ Message string }
	}
	if err := json.Unmarshal(h.Data, &answer); err != nil {
		return err
	}
	for _, payload := range answer {
		if len(payload.UserErrors) > 0 {
			return commands.Exit(commandspec.ExitConflict, commandspec.CodeConflict, "the API refused the change: "+payload.UserErrors[0].Message)
		}
	}
	return nil
}
