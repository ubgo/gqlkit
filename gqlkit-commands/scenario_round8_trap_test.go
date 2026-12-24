package commands

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// What the app's words and answers hide.
const (
	round8Marked = "elm-crossing"
	round8Token  = "rowan-bridge-7731"
)

// round8TrapScenarios are trap: errors, and what a handler asks, sends and
// ends with. It joins tester B's errs, whose server's answer and error maps
// were given with each line, with tester A's handlers.
func round8TrapScenarios() []*scenario {
	return []*scenario{{
		name: "round8-trap", app: "trap",
		cfg:        commandgen.Config{Scalars: map[string]string{"Json": commandspec.ArgJSON}},
		opts:       []commandgen.Option{commandgen.Hook(round8TrapHook)},
		setup:      round8TrapSetup,
		resolve:    round7Fake("round8-trap", map[string]string{"Sess.token": round8Token}),
		inSecrets:  map[string]string{"typed": round8Typed, "marked": round8Marked},
		outSecrets: map[string]string{"answer": round8Token},
		token:      "tok-sentinel-r8p",
		steps:      append(round8TrapErrors(), round8TrapHandlers()...),
	}}
}

func round8TrapHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "trap", Summary: "What goes wrong"}
	m.Errors.Exact = map[string]int{"todo.gone": 5, "todo.LIMIT.now": 70}
	m.Errors.Segment = map[string]int{"LIMIT": 7}
	m.Errors.Prefix = map[string]int{"auth.": 3, "auth.scope": 4, "todo.": 6}
	m.Errors.Exits = map[string]string{"70": "over"}
	m.Errors.Messages = map[string]string{"todo.gone": "It is gone: {message}"}
	m.Secrets.Fields = []string{"Sess.token", "Sess.speed"}
	m.Field("keep").Arg("word").Secret = true
	m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*"}}}
	key := map[string]*commandspec.CustomFlag{"key-stdin": {Type: commandspec.CustomFlagBool, Doc: "key from stdin"}}
	round8Adds(m, "ask", "Ask about secrets", commandspec.CustomSpec{Flags: key})
	round8Adds(m, "pass", "Send a secret on", commandspec.CustomSpec{})
	round8Adds(m, "show", "Print a session under other names", commandspec.CustomSpec{})
	round8Adds(m, "quit", "End in some way", commandspec.CustomSpec{Positional: []string{"way"}})
	round8Adds(m, "take", "Print the flags", commandspec.CustomSpec{MoreArgs: true, Flags: map[string]*commandspec.CustomFlag{
		"user": {Type: commandspec.CustomFlagString, Doc: "who", Short: "u"}, "mode": {Type: commandspec.CustomFlagString, Doc: "how", Choices: []string{"Red", "blue"}},
		"n": {Type: commandspec.CustomFlagInt, Doc: "how many"}, "since": {Type: commandspec.CustomFlagDuration, Doc: "how long"}, "tag": {Type: commandspec.CustomFlagList, Doc: "tags"},
	}})
	return nil
}

func round8TrapSetup(a *App, r *scenRun) {
	a.Hook("audit", round3Audit(r))
	// session is the answer that holds the secret.
	session := func(c *Ctx) (map[string]any, error) {
		res, err := c.Call("sess", map[string]any{"id": "s1"})
		if err != nil || res == nil {
			return nil, err
		}
		var s map[string]any
		return s, res.Decode(&s)
	}
	a.Handle("ask", func(c *Ctx) error {
		s, err := session(c)
		if err != nil {
			return err
		}
		typed, err := c.ReadSecret("Key:", "key-stdin")
		if err != nil {
			return err
		}
		MarkSecret(c.Context, round8Marked)
		return c.Confirm(fmt.Sprintf("Replace %v of s1 with %s and %s?", s["token"], typed, round8Marked))
	})
	a.Handle("pass", func(c *Ctx) error {
		s, err := session(c)
		if err != nil {
			return err
		}
		_, err = c.Call("put", map[string]any{"obj": map[string]any{"a": fmt.Sprint("Bearer ", s["token"])}, "list": []any{fmt.Sprint("x ", s["token"], " y"), "plain"}})
		return err
	})
	a.Handle("show", func(c *Ctx) error {
		s, err := session(c)
		if err != nil {
			return err
		}
		return c.Print(map[string]any{"other": s["token"], "keyed": map[string]any{fmt.Sprint(s["token"]): 3}, "rate": s["speed"]})
	})
	a.Handle("quit", round8Quit)
	a.Handle("take", func(c *Ctx) error {
		b, err := json.Marshal([]any{c.Args, c.Flags.String("user"), c.Flags.String("mode"), c.Flags.Int("n"), c.Flags.Duration("since").String(), c.Flags.Strings("tag")})
		_, _ = fmt.Fprintf(c.Stdout, "%s\n", b)
		return err
	})
}

// round8Quit ends a run in the way its word names.
func round8Quit(c *Ctx) error {
	switch c.Args[0] {
	case "zero":
		return Exit(0, "odd", "it failed")
	case "none":
		return &Error{Code: "odd", Message: "it failed"}
	case "silent":
		return SilentExit(0)
	case "own":
		return Exit(70, "odd", "too many")
	case "big":
		return Exit(256, "odd", "too much")
	case "panic":
		panic("oh no")
	}
	return errors.New("a plain error")
}
