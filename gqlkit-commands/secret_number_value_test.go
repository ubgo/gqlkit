package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// serverSpellings are secret numbers in every spelling a JSON writer gives
// one, all of six digits or more by their value.
var serverSpellings = map[string][]string{
	"12500000":             {"12500000", "12500000.0", "12500000.000", "1.25E7", "1.25e7", "1.25e+7", "1.25E+07", "125e5", "0.125E8", "1.2500000E7"},
	"-12500000":            {"-12500000", "-12500000.0", "-1.25E7", "-1.25e+07"},
	"150000000":            {"150000000", "1.5E8", "15e7"},
	"7000000":              {"7000000", "7E6", "7.0E6", "7e+06"},
	"36733.001":            {"36733.001", "36733.0010", "3.6733001E4", "36733001e-3"},
	"0.000123456":          {"0.000123456", "1.23456E-4", "1.23456e-04"},
	"98000000000000000000": {"98000000000000000000", "9.8E19", "9.8e+19"},
}

// goSpellings are the ways a Go program gives back a number it decoded.
func goSpellings(server string) map[string]any {
	f, _ := strconv.ParseFloat(server, 64)
	n := json.Number(server)
	out := map[string]any{
		"float64": f, "float32": float32(f), "UseNumber": n, "Sprint float64": fmt.Sprint(f), "Sprint float32": fmt.Sprint(float32(f)),
		"UseNumber as text": n.String(), "%e": fmt.Sprintf("%e", f), "plain text": strconv.FormatFloat(f, 'f', -1, 64), "quoted": struct {
			N float64 `json:"n,string"`
		}{f},
	}
	if i := int64(f); float64(i) == f && f < 1e18 {
		out["%d"], out["int64"] = strconv.FormatInt(i, 10), i
	}
	return out
}

// numberWord is a number in a text.
var numberWord = regexp.MustCompile(`-?[0-9]+(\.[0-9]+)?([eE][-+]?[0-9]+)?`)

// showsNumber is a number in text that is worth the secret, or what a
// float32 makes of it, by exact arithmetic; "" when there is none.
func showsNumber(text, secret string) string {
	want, _ := new(big.Rat).SetString(secret)
	f, _ := strconv.ParseFloat(secret, 32)
	round, _ := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 32))
	for _, w := range numberWord.FindAllString(text, -1) {
		if got, ok := new(big.Rat).SetString(w); ok && (got.Cmp(want) == 0 || got.Cmp(round) == 0) {
			return w
		}
	}
	return ""
}

// TestSecretNumberByValue (blind test 8, J71): a secret number in every
// spelling a server gives it × every spelling Go gives it once decoded ×
// every place that looks for a secret: what a handler prints (under another
// name, in a list, as a key), the variables and the document of its next
// request and an answer that repeats it as a hook sees them, an error of the
// server's and of the handler's, a question, and a dry run. None shows a
// number of that worth.
func TestSecretNumberByValue(t *testing.T) {
	t.Parallel()
	matrix(t)
	l := knownList(t)
	for worth, spellings := range serverSpellings {
		for _, server := range spellings {
			t.Run(server, func(t *testing.T) {
				t.Parallel()
				for way, v := range goSpellings(server) {
					checkNumberPlaces(t, l, worth, server, way, v)
				}
			})
		}
	}
}

func checkNumberPlaces(t *testing.T, list *commandspec.List, worth, server, way string, v any) {
	t.Helper()
	text := strings.Trim(fmt.Sprint(v), "{}")
	var spied []string
	run := func(place string, args []string, do func(c *Ctx) error) {
		spied = nil
		r := runModelApp(t, list, &modelServer{}, func(a *App) {
			a.Hook("spy", func(h *HookCtx) error {
				if strings.Contains(h.Document, "note") {
					b, _ := json.Marshal(h)
					spied = append(spied, string(b)+string(h.Data)+h.Document+fmt.Sprint(h.Variables))
				}
				return nil
			})
			a.Hook("insider", func(*HookCtx) error { return nil })
			a.Handle("run", do)
		}, func(o *Options) {
			o.Send = func(ctx context.Context, cmd *cobra.Command, req Request) (*Response, error) {
				if strings.Contains(req.Document, "vault") {
					return vaultSays(server)(ctx, cmd, req)
				}
				said, _ := json.Marshal(map[string]any{"n": v, "in": "at " + text, text: 1})
				resp := &Response{Data: json.RawMessage(`{"note":{"text":"ok","data":` + string(said) + `}}`)}
				if place == "a server's error" {
					resp.Errors = []GraphQLError{{Message: "limit " + text + " passed", Extensions: map[string]any{"n": v}}}
				}
				return resp, nil
			}
		}, args...)
		if got := showsNumber(r.stdout+r.stderr+strings.Join(spied, "\n"), worth); got != "" {
			t.Errorf("%s, %s, %s: shows %s: %s%s%s", server, way, place, got, r.stdout, r.stderr, strings.Join(spied, "\n"))
		}
	}
	after := func(do func(c *Ctx) error) func(c *Ctx) error {
		return func(c *Ctx) error {
			if _, err := c.Call("vault", nil); err != nil {
				return err
			}
			return do(c)
		}
	}
	run("a print", []string{"run", "-o", "json"}, after(func(c *Ctx) error {
		return c.Print(map[string]any{"speed": v, "all": []any{v}, "uses": map[string]any{text: 1}})
	}))
	request := func(c *Ctx) error {
		return c.Query(knownDoc, map[string]any{"d": map[string]any{"n": v, "in": "Bearer " + text, text: 1}}, nil)
	}
	run("a request", []string{"run", "-o", "json"}, after(request))
	run("a document", []string{"run", "-o", "json"}, after(func(c *Ctx) error {
		return c.Query(`{ note(data: {n: `+knownLiteral(v)+`}) { text data } }`, nil, nil)
	}))
	run("a server's error", []string{"run", "-o", "json"}, after(request))
	run("the handler's error", []string{"run", "-o", "json"}, after(func(*Ctx) error { return fmt.Errorf("limit %s passed", text) }))
	run("a question", []string{"run", "-o", "json"}, after(func(c *Ctx) error { _, err := c.Stdout.Write([]byte(c.inv.shownText("Set " + text + "?"))); return err }))
	if len(server) < minSecretRun {
		return // the runner keeps no marked value that short (7E6)
	}
	run("a dry run", []string{"run", "--dry-run", "-o", "json"}, func(c *Ctx) error {
		MarkSecret(c.Context, server)
		return request(c)
	})
}

// TestOpenNumbersStay: a number the page says is not masked prints under a
// name of the app's, however the server writes the secret beside it: one of
// fewer than six digits, the few digits rounding left of a longer one, and a
// neighbour of it.
func TestOpenNumbersStay(t *testing.T) {
	t.Parallel()
	l := knownList(t)
	for server, open := range map[string][]string{
		"5.000000": {"5"}, "1.20000E1": {"12"}, "12500.0": {"12500"}, "1.25E4": {"12500", "1.25"}, "1.0000001": {"1"}, "0.30000001": {"0.3"},
		"1.25E7": {"125", "1.25", "12500001", "1250000", "7"}, "36733.9": {"3673"}, "123456.75": {"123", "12345"},
	} {
		for _, n := range open {
			r := runModelApp(t, l, &modelServer{}, func(a *App) {
				for _, h := range []string{"spy", "insider"} {
					a.Hook(h, func(*HookCtx) error { return nil })
				}
				a.Handle("run", func(c *Ctx) error {
					if _, err := c.Call("vault", nil); err != nil {
						return err
					}
					return c.Print(map[string]any{"count": json.Number(n)})
				})
			}, func(o *Options) {
				o.Send = vaultSays(server)
			}, "run", "-o", "json")
			if want := `{"count":` + n + `}`; r.code != 0 || strings.TrimSpace(r.stdout) != want {
				t.Errorf("secret %s: exit %d %q, want %s", server, r.code, r.stdout, want)
			}
		}
	}
}

// TestNumberTextsAreOneNumber holds what the masks are made of: every way to
// write a number is worth it, and Digits is one count for all of them.
func TestNumberTextsAreOneNumber(t *testing.T) {
	t.Parallel()
	for worth, spellings := range serverSpellings {
		for _, s := range spellings {
			for _, way := range output.NumberTexts(s) {
				if showsNumber(way, worth) == "" || output.Digits(way) != output.Digits(worth) {
					t.Errorf("%s written %s: %d digits, want %d", s, way, output.Digits(way), output.Digits(worth))
				}
			}
		}
	}
}
