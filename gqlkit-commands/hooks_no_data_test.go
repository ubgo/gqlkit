package commands

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Blind test 9 (found with its scenarios): the guide's after hooks decode
// Data, and an answer with errors and no data at all gave them no JSON, so
// every refused request ended with "an after hook failed too: EOF". Each
// answer without data x each way a command is run x with and without
// NeedsSecrets: the hook gets null, and the error is the one without a hook.
func TestAnAfterHookGetsJSONWithoutData(t *testing.T) {
	t.Parallel()
	const refusal = `"errors":[{"message":"locked","extensions":{"code":"BUSY"}}]`
	answers := map[string]http.HandlerFunc{
		"errors alone": says(200, `{`+refusal+`}`), "null data": says(200, `{"data":null,`+refusal+`}`),
		"HTTP 401": says(401, `{}`), "HTTP 429": says(429, `{}`), "HTTP 503": says(503, `<html>`),
		"HTTP 400 with errors": says(400, `{`+refusal+`}`),
	}
	list := saidList(t, false)
	for _, needs := range []bool{false, true} {
		for name, answer := range answers {
			for _, way := range []string{"generated", "call", "query"} {
				plain := saidRun{answer: answer}
				wantCode, want, _ := plain.run(t, list, false, way, "box")
				var saw []string
				hooked := saidRun{answer: answer, secrets: needs, after: func(h *HookCtx) error {
					saw = append(saw, string(h.Data))
					var data map[string]any
					if err := json.Unmarshal(h.Data, &data); err != nil {
						return err
					}
					if data != nil {
						return errors.New("data where the answer has none")
					}
					return nil
				}}
				code, line, all := hooked.run(t, list, false, way, "box")
				if code != wantCode || line.Message != want.Message || strings.Join(saw, " ") != "null" {
					t.Errorf("%s, %s: exit %d, the hook saw %q: %s\nwant exit %d: %s", name, way, code, saw, all, wantCode, want.Message)
				}
			}
		}
	}
}
