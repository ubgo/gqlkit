package sprout_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// What the greenhouse hides: a secret setting and a device's pairing code.
const (
	Door = "maple-river"
	Pair = "birch-lantern"
)

// plant is a plant of the server, by its number.
func plant(i int) harness.Obj {
	return harness.Obj{
		"id": fmt.Sprintf("p%d", i), "name": fmt.Sprintf("Basil %d", i), "status": "GROWING", "organic": i%2 == 0, "height": 1.5 * float64(i),
		"price": json.Number(fmt.Sprintf("%d.10", i)), "count": json.Number(fmt.Sprintf("900719925474099%d", i)), "plantedAt": "2026-03-01T10:00:00Z", "harvestOn": "2026-06-01",
		"labels": []any{"herb", "a,b"}, "meta": harness.Obj{"k": i}, "bed": harness.Obj{"id": "b1", "name": "North"},
	}
}

// Resolve answers from seven plants and seven beds. Beside
// harness.RawMode's its modes are redirect STATUS LOCATION (HOST in it is the
// server), partial CODE, odd (a plant whose id has a line break), slow, cut,
// hangup, gzip, and quote (an error that repeats what was sent).
func Resolve(c *harness.Call) any {
	if raw, ok := harness.RawMode(c); ok {
		return raw
	}
	mode, rest, _ := strings.Cut(c.Mode, " ")
	switch mode {
	case "redirect":
		status, to, _ := strings.Cut(rest, " ")
		code, _ := strconv.Atoi(status)
		return harness.Raw{Status: code, Header: map[string]string{"Location": strings.Replace(to, "HOST", c.Host, 1)}}
	case "slow":
		time.Sleep(1300 * time.Millisecond)
	case "cut":
		return harness.Raw{Body: `{"data":{"plantCount":7`, Header: map[string]string{"Content-Length": "5000"}}
	case "hangup":
		return harness.Raw{HangUp: true}
	case "hangup@2":
		if c.N > 1 {
			return harness.Raw{HangUp: true}
		}
	case "gzip":
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write([]byte(`{"data":{"plantCount":7}}`))
		_ = z.Close()
		return harness.Raw{Body: b.String(), Header: map[string]string{"Content-Encoding": "gzip"}}
	case "quote":
		return harness.Err("could not store "+c.Body, "BROKEN")
	case "partial":
		return partial(c, rest)
	}
	return theData(c)
}

// partial is data with an error beside it: a null row where the
// answer has rows.
func partial(c *harness.Call, code string) any {
	e := map[string]any{"message": "no access to one of them"}
	if code != "" {
		e["extensions"] = map[string]any{"code": code}
	}
	data := theData(c)
	switch c.Field {
	case "plants":
		if c.N > 1 {
			return data
		}
		data.(harness.Obj)["items"].([]any)[1] = nil
		e["path"] = []any{"plants", "items", 1}
	case "exportSettings":
		data = []any{harness.Obj{"key": "DOOR", "value": Door, "secret": true}, nil}
	}
	return harness.Partial{Data: data, Errors: []map[string]any{e}}
}

func theData(c *harness.Call) any {
	id := fake.Str(c.Args, "id")
	switch c.Field {
	case "plants":
		var plants []any
		for i := range 7 {
			plants = append(plants, plant(i+1))
		}
		if c.Mode == "odd" {
			odd := plant(8)
			odd["id"] = "p1\nbed"
			plants = append(plants, odd)
		}
		start, _ := strconv.Atoi(strings.TrimPrefix(fake.Str(c.Args, "after"), "c"))
		items := fake.Window(plants, start, fake.Int(c.Args, "limit", 2))
		var next any
		if end := start + len(items); end < len(plants) {
			next = fmt.Sprint("c", end)
		}
		return harness.Obj{"items": items, "next": next, "total": len(plants)}
	case "beds":
		var beds []any
		for i := range 7 {
			beds = append(beds, harness.Obj{"id": fmt.Sprint("b", i+1), "name": fmt.Sprint("Bed ", i+1)})
		}
		return fake.Window(beds, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 5))
	case "plant", "deletePlant":
		n, _ := strconv.Atoi(strings.TrimPrefix(id, "p"))
		known := n >= 1 && n <= 7 && id == fmt.Sprint("p", n)
		switch {
		case c.Field == "deletePlant" && !known:
			return harness.Err("refused "+id, "NOT_FOUND")
		case c.Field == "deletePlant":
			return true
		case known:
			return plant(n)
		}
		return nil
	case "settings", "exportSettings":
		return []any{harness.Obj{"key": "HOST", "value": "h.example.com", "secret": false}, harness.Obj{"key": "DOOR", "value": Door, "secret": true}}
	case "devices":
		return []any{harness.Obj{"id": "d1", "name": "Probe", "pairingCode": Pair}}
	case "pairDevice":
		return harness.Obj{"id": "d2", "name": c.Args["name"], "pairingCode": Pair}
	case "readings":
		return []any{harness.Obj{"at": "2026-12-01T00:00:00Z", "celsius": json.Number("21.50")}}
	case "plantCount":
		return 7
	case "plantNames":
		return []any{"Basil 1", "Basil 2"}
	case "createPlant":
		// The variables, not the arguments: those have lost digits.
		p := harness.Obj{"id": "p8", "status": "SEEDLING", "organic": false, "count": 0, "labels": []any{}}
		in, _ := c.Vars["input"].(map[string]any)
		for k, x := range in {
			p[k] = x
		}
		return p
	case "movePlants":
		ids, _ := c.Args["ids"].([]any)
		return len(ids)
	case "setSetting":
		return harness.Obj{"key": c.Args["key"], "value": c.Args["value"], "secret": true}
	case "emptyBed":
		return 4
	}
	return nil
}
