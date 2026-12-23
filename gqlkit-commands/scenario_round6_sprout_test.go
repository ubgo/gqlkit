package commands

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The greenhouse's hidden values: what a secret setting holds, a device's
// pairing code, and the phrase a person pairs a device with.
const (
	round6Door  = "maple-river"
	round6Pair  = "birch-lantern"
	round6Heron = "copper-heron"
)

// round6SproutScenarios are sprout: cursor and offset pages, a conditional
// secret, an export in every key-value style, both kinds of confirmation.
func round6SproutScenarios() []*scenario {
	app := func(name string, steps []step) *scenario {
		return &scenario{
			name: "round6-sprout" + name, dir: "round6-sprout", app: "sprout",
			cfg: commandgen.Config{
				Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "Long": commandspec.ArgInt, "JSON": commandspec.ArgJSON},
				Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
			},
			opts:       []commandgen.Option{commandgen.Hook(round6SproutHook)},
			setup:      round6SproutSetup,
			options:    round6SproutOptions,
			resolve:    round6SproutResolve,
			inSecrets:  map[string]string{"heron": round6Heron},
			outSecrets: map[string]string{"door": round6Door, "pair": round6Pair},
			token:      "tok-sentinel-r6s",
			steps:      steps,
		}
	}
	return []*scenario{
		app("", round6SproutFindings()),
		app("-values", round6SproutValues()),
		app("-runs", round6SproutRuns()),
	}
}

func round6SproutHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "sprout", Summary: "Plants and devices of a greenhouse"}
	m.Paging.PageSize = 3
	m.Secrets.Fields = []string{"Setting.value", "Device.pairingCode"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Output.Formats = map[string]*commandspec.Format{"ids": {Kind: commandspec.FormatLines, Path: ".id"}}
	m.Errors.Exact = map[string]int{"NOT_FOUND": 5, "RATE_LIMITED": 7, "UNAUTHENTICATED": 3, "CONFLICT": 6}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "trace", Commands: []string{"*"}}}
	errs := []error{
		m.Page(m.Field("plants"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		m.Page(m.Field("beds"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
	}
	for _, r := range [][2]string{
		{"setSetting", "setting set"}, {"exportSettings", "setting export"}, {"pairDevice", "device pair"}, {"movePlants", "plant move"},
		{"emptyBed", "bed empty"}, {"plantCount", "plant count"}, {"plantNames", "plant names"},
	} {
		errs = append(errs, m.Rename(r[0], r[1]))
	}
	for field, args := range map[string][]string{
		"plant": {"id"}, "deletePlant": {"id"}, "movePlants": {"bedId", "ids..."}, "setSetting": {"key"}, "emptyBed": {"id"}, "readings": {"deviceId"},
	} {
		errs = append(errs, m.Edit(field, func(c *commandspec.Command) error { return m.Positional(c, args...) }))
	}
	return errors.Join(append(errs,
		round5Edit(m, "deletePlant", func(c *commandspec.Command) { c.Confirm = &commandspec.Confirm{Message: "Remove plant {id}?"} }),
		round5Edit(m, "emptyBed", func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Empty bed {id} (hard: {hard})?", When: ".hard", Match: "id"}
		}),
		round5Edit(m, "pairDevice", func(c *commandspec.Command) { c.Arg("phrase").Secret = true }),
		round5Edit(m, "setSetting", func(c *commandspec.Command) { c.Arg("value").Secret = true }),
		round5Edit(m, "exportSettings", func(c *commandspec.Command) {
			styles := map[string]*commandspec.Format{}
			for name, style := range map[string]string{
				"dotenv": commandspec.KVDotenv, "shell": commandspec.KVShell, "plain": commandspec.KVPlain, "json": commandspec.KVJSON, "yaml": commandspec.KVYAML,
			} {
				styles[name] = &commandspec.Format{Kind: commandspec.FormatKeyValue, Key: "key", Value: "value", Style: style}
			}
			c.Output = &commandspec.CommandOutput{Default: "dotenv", FormatFlag: "format", FormatShort: "f", Formats: []string{"dotenv", "shell", "plain", "json", "yaml"}, Define: styles}
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
		}))...)
}

// round6SproutSetup registers the hook, unless a line forgets it.
func round6SproutSetup(a *App, r *scenRun) {
	if r.getenv("NO_HOOK") == "1" {
		return
	}
	a.Hook("trace", func(h *HookCtx) error {
		if r.getenv("SPROUT_TRACE") != "1" {
			return nil
		}
		b, err := json.Marshal(map[string]any{"command": h.Command, "variables": h.Variables})
		if err == nil {
			_, err = fmt.Fprintln(r.stderr, "trace:", string(b))
		}
		return err
	})
}

// round6SproutOptions gives a run a client that waits a second at most, one
// that speaks TLS to a server that does not, a stdin that is a directory, or
// a sender that forgets the answer.
func round6SproutOptions(o *Options, r *scenRun) {
	if r.getenv("SPROUT_TIMEOUT") != "" {
		o.Send = HTTPSenderWith(&http.Client{Timeout: time.Second}, r.url, nil)
	}
	if r.getenv("TLS") == "1" {
		o.Send = HTTPSender(strings.Replace(r.url, "http:", "https:", 1), nil)
	}
	if r.getenv("STDIN") == "directory" {
		o.Stdin = round6Directory{}
	}
	if r.getenv("SEND") == "empty" {
		o.Send = func(context.Context, *cobra.Command, Request) (*Response, error) { return &Response{}, nil }
	}
}

// round6Directory reads as a directory given as stdin does.
type round6Directory struct{}

func (round6Directory) Read([]byte) (int, error) {
	return 0, &os.PathError{Op: "read", Path: "/dev/stdin", Err: syscall.EISDIR}
}

// round6Plant is a plant of the server, by its number.
func round6Plant(i int) obj {
	return obj{
		"id": fmt.Sprintf("p%d", i), "name": fmt.Sprintf("Basil %d", i), "status": "GROWING", "organic": i%2 == 0, "height": 1.5 * float64(i),
		"price": json.Number(fmt.Sprintf("%d.10", i)), "count": json.Number(fmt.Sprintf("900719925474099%d", i)), "plantedAt": "2026-03-01T10:00:00Z", "harvestOn": "2026-06-01",
		"labels": []any{"herb", "a,b"}, "meta": obj{"k": i}, "bed": obj{"id": "b1", "name": "North"},
	}
}

// round6SproutResolve answers from seven plants and seven beds. Beside
// round6Raw's its modes are redirect STATUS LOCATION (HOST in it is the
// server), partial CODE, odd (a plant whose id has a line break), slow, cut,
// hangup, gzip, and quote (an error that repeats what was sent).
func round6SproutResolve(c *scenCall) any {
	if raw, ok := round6Raw(c); ok {
		return raw
	}
	mode, rest, _ := strings.Cut(c.Mode, " ")
	switch mode {
	case "redirect":
		status, to, _ := strings.Cut(rest, " ")
		code, _ := strconv.Atoi(status)
		return scenRaw{Status: code, Header: map[string]string{"Location": strings.Replace(to, "HOST", c.Host, 1)}}
	case "slow":
		time.Sleep(1300 * time.Millisecond)
	case "cut":
		return scenRaw{Body: `{"data":{"plantCount":7`, Header: map[string]string{"Content-Length": "5000"}}
	case "hangup":
		return scenRaw{HangUp: true}
	case "hangup@2":
		if c.N > 1 {
			return scenRaw{HangUp: true}
		}
	case "gzip":
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write([]byte(`{"data":{"plantCount":7}}`))
		_ = z.Close()
		return scenRaw{Body: b.String(), Header: map[string]string{"Content-Encoding": "gzip"}}
	case "quote":
		return scenErr("could not store "+c.Body, "BROKEN")
	case "partial":
		return round6SproutPartial(c, rest)
	}
	return round6SproutData(c)
}

// round6SproutPartial is data with an error beside it: a null row where the
// answer has rows.
func round6SproutPartial(c *scenCall, code string) any {
	e := map[string]any{"message": "no access to one of them"}
	if code != "" {
		e["extensions"] = map[string]any{"code": code}
	}
	data := round6SproutData(c)
	switch c.Field {
	case "plants":
		if c.N > 1 {
			return data
		}
		data.(obj)["items"].([]any)[1] = nil
		e["path"] = []any{"plants", "items", 1}
	case "exportSettings":
		data = []any{obj{"key": "DOOR", "value": c.secret("door"), "secret": true}, nil}
	}
	return scenPartial{Data: data, Errors: []map[string]any{e}}
}

// secret is an answer secret of the greenhouse.
func (c *scenCall) secret(name string) string {
	return map[string]string{"door": round6Door, "pair": round6Pair}[name]
}

func round6SproutData(c *scenCall) any {
	id := argStr(c.Args, "id")
	switch c.Field {
	case "plants":
		var plants []any
		for i := range 7 {
			plants = append(plants, round6Plant(i+1))
		}
		if c.Mode == "odd" {
			odd := round6Plant(8)
			odd["id"] = "p1\nbed"
			plants = append(plants, odd)
		}
		start, _ := strconv.Atoi(strings.TrimPrefix(argStr(c.Args, "after"), "c"))
		items := window(plants, start, argInt(c.Args, "limit", 2))
		var next any
		if end := start + len(items); end < len(plants) {
			next = fmt.Sprint("c", end)
		}
		return obj{"items": items, "next": next, "total": len(plants)}
	case "beds":
		var beds []any
		for i := range 7 {
			beds = append(beds, obj{"id": fmt.Sprint("b", i+1), "name": fmt.Sprint("Bed ", i+1)})
		}
		return window(beds, argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 5))
	case "plant", "deletePlant":
		n, _ := strconv.Atoi(strings.TrimPrefix(id, "p"))
		known := n >= 1 && n <= 7 && id == fmt.Sprint("p", n)
		switch {
		case c.Field == "deletePlant" && !known:
			return scenErr("refused "+id, "NOT_FOUND")
		case c.Field == "deletePlant":
			return true
		case known:
			return round6Plant(n)
		}
		return nil
	case "settings", "exportSettings":
		return []any{obj{"key": "HOST", "value": "h.example.com", "secret": false}, obj{"key": "DOOR", "value": c.secret("door"), "secret": true}}
	case "devices":
		return []any{obj{"id": "d1", "name": "Probe", "pairingCode": c.secret("pair")}}
	case "pairDevice":
		return obj{"id": "d2", "name": c.Args["name"], "pairingCode": c.secret("pair")}
	case "readings":
		return []any{obj{"at": "2026-12-01T00:00:00Z", "celsius": json.Number("21.50")}}
	case "plantCount":
		return 7
	case "plantNames":
		return []any{"Basil 1", "Basil 2"}
	case "createPlant":
		// The variables, not the arguments: those have lost digits.
		p := obj{"id": "p8", "status": "SEEDLING", "organic": false, "count": 0, "labels": []any{}}
		in, _ := c.Vars["input"].(map[string]any)
		for k, x := range in {
			p[k] = x
		}
		return p
	case "movePlants":
		ids, _ := c.Args["ids"].([]any)
		return len(ids)
	case "setSetting":
		return obj{"key": c.Args["key"], "value": c.Args["value"], "secret": true}
	case "emptyBed":
		return 4
	}
	return nil
}
