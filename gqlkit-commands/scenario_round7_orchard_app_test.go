package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round7OrchardOptions: the app looks up the signed-in worker itself; VALUE
// makes it answer for every value, SEND and STDIN break what it gives the
// runner, and FLAGS renames the runner's flags.
func round7OrchardOptions(o *Options, r *scenRun) {
	o.Value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
		var a struct {
			VaultKey struct{ Token string }
			Me       struct{ ID string }
		}
		ask := func(document string) error {
			d, err := Query(ctx, document, nil)
			if err != nil {
				return err
			}
			return json.Unmarshal(d, &a)
		}
		switch r.getenv("VALUE") {
		case "vault":
			err := ask(`query { vaultKey(id: "v1") { token } }`)
			return a.VaultKey.Token, true, err
		case "marked":
			MarkSecret(ctx, round7Marked)
			return round7Marked, true, nil
		case "exit":
			return "", false, Exit(77, "frozen", "cold settings")
		case "panic":
			panic("tok-sentinel-r7o in a panic")
		}
		if name != "me" {
			return "", false, nil
		}
		err := ask("query { me { id } }")
		return a.Me.ID, true, err
	}
	switch r.getenv("SEND") {
	case "blank":
		o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) {
			return &Response{Errors: []GraphQLError{{}}}, nil
		}
	case "blank-200":
		o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) {
			return &Response{Status: 200, Errors: []GraphQLError{{}}}, nil
		}
	case "blank-error":
		o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, errors.New("") }
	}
	if r.getenv("STDIN") == "panic" {
		o.Stdin = round7PanicReader{}
	}
	if r.getenv("FLAGS") == "renamed" {
		o.Flags = map[string]FlagName{
			commandspec.FlagOutput: {Name: "format", Short: "F"}, commandspec.FlagYes: {Name: "force"}, commandspec.FlagJSON: {Name: "js"}, commandspec.FlagLimit: {Name: "max"},
		}
	}
}

type round7PanicReader struct{}

func (round7PanicReader) Read([]byte) (int, error) { panic("reader tok-sentinel-r7o") }

func round7OrchardSetup(a *App, r *scenRun) {
	a.Hook("audit", func(h *HookCtx) error { return round7Before(h, r) })
	a.Hook("after", func(h *HookCtx) error {
		switch r.getenv("HOOK") {
		case "log":
			_, _ = fmt.Fprintf(r.stderr, "after %s %s\n", h.Command, h.Data)
		case "failafter":
			return errors.New("after says no")
		case "garbage":
			h.Data = json.RawMessage(`{"x`)
		case "nodata":
			h.Data = json.RawMessage("null")
		}
		return nil
	})
	a.Format("dump", func(w io.Writer, data any) error {
		if r.getenv("FORMAT") == "panic" {
			panic(fmt.Sprint(data))
		}
		b, err := json.Marshal(data)
		return errors.Join(err, lineTo(w, string(b)))
	})
	a.Handle("whereami", func(c *Ctx) error {
		orchard, from, err := c.Value("orchardId")
		if err != nil {
			return err
		}
		me, meFrom, err := c.Value("me")
		if err != nil {
			return err
		}
		return c.Print(map[string]any{"id": orchard, "source": from, "me": me, "meSource": meFrom})
	})
	a.Handle("report", func(c *Ctx) error {
		res, err := c.CallAll("tree list", nil)
		if err != nil || res == nil {
			return err
		}
		var trees []struct{ Species string }
		if err := res.Decode(&trees); err != nil {
			return err
		}
		n := map[string]int{}
		for _, t := range trees {
			n[t.Species]++
		}
		return errors.Join(c.Print(map[string]any{"id": "report", "counts": n}), res.Partial())
	})
	a.Handle("tree card", func(c *Ctx) error {
		res, err := c.Call("tree card", nil)
		if err != nil || res == nil {
			return err
		}
		var card map[string]any
		if err := res.Decode(&card); err != nil {
			return err
		}
		card["url"] = "https://orchard.example.com/" + c.Args[0]
		return c.Print(card)
	})
	a.Handle("exec", func(c *Ctx) error {
		orchard, err := c.RequireValue("orchardId")
		if err != nil {
			return err
		}
		return c.Print(map[string]any{"run": c.Passthrough, "orchard": orchard})
	})
	pass := func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() }
	a.Wrap("harvest delete", pass)
	a.Wrap("vault-key list", pass)
	a.Wrap("reading list", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
		res, err := next()
		switch r.getenv("WRAP") {
		case "exit":
			return res, Exit(77, "frozen", "after all")
		case "silent":
			return nil, SilentExit(5)
		case "print":
			return nil, errors.Join(err, c.Print(res))
		}
		return res, err
	})
	a.Handle("probe", round7Probe)
}

func lineTo(w io.Writer, s string) error { _, err := io.WriteString(w, s+"\n"); return err }

// round7Before is a hook without NeedsSecrets: it sees "[redacted]" where a
// secret stands.
func round7Before(h *HookCtx, r *scenRun) error {
	switch r.getenv("HOOK") {
	case "log":
		b, err := json.Marshal(h.Variables)
		_, _ = fmt.Fprintf(r.stderr, "before %s %s %s\n", h.Command, h.Document, b)
		return err
	case "write", "copy", "move", "longer", "stale":
		round7Moves(h, r.getenv("HOOK"))
	case "nospecies":
		delete(h.Variables, "species")
	case "novars":
		h.Variables = nil
	case "fail":
		return errors.New("hook says no")
	case "exit":
		return Exit(77, "frozen", "too cold")
	case "panic":
		panic("tok-sentinel-r7o in a panic")
	}
	return nil
}

// round7Moves writes over a secret argument, copies or moves it to another, puts
// it into a longer text, or leaves a mark no secret stands for.
func round7Moves(h *HookCtx, how string) {
	value, ok := h.Variables["value"]
	if !ok {
		return // the lookup's request
	}
	switch how {
	case "write":
		h.Variables["value"] = "changed"
	case "move":
		h.Variables["key"], h.Variables["value"] = value, "x"
	case "copy":
		h.Variables["key"] = value
	case "longer":
		h.Variables["key"] = fmt.Sprint("Bearer ", value)
	case "stale":
		h.Variables["key"] = "[redacted:7]"
	}
}

// round7NilError is an error type whose nil pointer has words.
type round7NilError struct{}

func (*round7NilError) Error() string { return "no error" }

// round7Probe is a handler for each case.
func round7Probe(c *Ctx) error {
	how := strings.Join(c.Args[1:], " ")
	switch c.Args[0] {
	case "err":
		return map[string]error{
			"typednil": (*round7NilError)(nil), "exit300": Exit(300, "big", "big"), "exit256": Exit(256, "big", "big"), "exit-1": Exit(-1, "neg", "neg"), "silent300": SilentExit(300),
			"exit77": Exit(77, "frozen", "too cold"), "wrapped": fmt.Errorf("saving: %w", Exit(77, "frozen", "too cold")), "silent": SilentExit(5), "plain": errors.New("plain trouble\nsecond line"),
			"struct": &Error{Code: "x", Message: "m", Exit: 6, Path: []any{"a", 1}, RequestID: "r1"}, "empty": errors.New(""),
		}[how]
	case "twocalls":
		if _, err := c.Call("harvest move", map[string]any{"id": "h1"}); err != nil {
			return err
		}
		if _, err := c.Call("tree get", map[string]any{"id": "t1"}); err != nil {
			return err
		}
		return c.Query("{ accessKeys { id } }", nil, nil)
	case "marked": // a value the app marks as a secret, in plain places
		MarkSecret(c.Context, round7Marked)
		if _, err := c.Call("tree get", map[string]any{"id": round7Marked}); err != nil {
			return err
		}
		return errors.New("with " + round7Marked)
	case "reused": // one answer's secret, in a plain argument of the next
		var key struct{ Token string }
		res, err := c.Call("vault-key get", map[string]any{"id": "v1"})
		if err != nil || res == nil {
			return err
		}
		if err := res.Decode(&key); err != nil {
			return err
		}
		_, err = c.Call("tree get", map[string]any{"id": key.Token})
		return err
	case "readkey":
		key, err := c.ReadSecret("Key:", "key-stdin")
		if err != nil {
			return err
		}
		if _, err := c.Call("tree get", map[string]any{"id": key}); err != nil {
			return err
		}
		return errors.New("bad key " + key)
	case "panic":
		panic("tok-sentinel-r7o in a panic")
	case "print":
		return round7Print(c, how)
	}
	return Exit(2, "usage", "no such case")
}

// round7Print prints a secret the run got the way how says.
func round7Print(c *Ctx, how string) error {
	var tree struct {
		Pin    string
		Sensor struct {
			Key  string
			Code int
		}
	}
	var vault struct {
		Token  string
		Parts  []string
		Serial float64
	}
	var contract struct {
		Price float64
		Codes []string
		Terms map[string]any
	}
	vaultMap := map[string]any{}
	raw := map[string]json.RawMessage{}
	for _, a := range []struct {
		name string
		into []any
	}{{"tree get", []any{&tree}}, {"vault-key get", []any{&vault, &vaultMap}}, {"contract get", []any{&contract}}} {
		res, err := c.Call(a.name, map[string]any{"id": "x1"})
		if err != nil {
			return err
		}
		raw[a.name] = res.Raw
		for _, x := range a.into {
			if err := res.Decode(x); err != nil {
				return err
			}
		}
	}
	values := map[string]any{
		"renamed": map[string]any{"door": tree.Pin}, "alone": tree.Pin, "pointer": &tree.Pin, "list": []string{"a", tree.Pin}, "struct": tree, "text": json.RawMessage(`"` + tree.Pin + `"`),
		"deep": map[string]any{"b": []any{map[string]any{"c": tree.Pin}}}, "key": map[string]int{tree.Pin: 1}, "keys": map[string]int{tree.Pin: 1, vault.Token: 2, "other": 3},
		"number": map[string]any{"n": tree.Sensor.Code}, "float": map[string]any{"n": vault.Serial}, "float32": map[string]any{"n": float32(vault.Serial)}, "float-alone": vault.Serial,
		"vault": vaultMap, "vault-in": map[string]any{"got": vaultMap}, "serial": map[string]any{"got": vaultMap["serial"]}, "parts": map[string]any{"p": vault.Parts},
		"raw-vault": raw["vault-key get"], "raw-contract": raw["contract get"], "new-result": &Result{Raw: raw["vault-key get"]},
		"price": map[string]any{"sum": contract.Price}, "price-alone": contract.Price, "codes": contract.Codes, "terms": map[string]any{"t": contract.Terms},
	}
	if how == "error" {
		return fmt.Errorf("pin %s token %s serial %v codes %v terms %v", tree.Pin, vault.Token, vaultMap["serial"], contract.Codes, contract.Terms)
	}
	return c.Print(values[how])
}
