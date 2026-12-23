package commands

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const meterSDL = `
scalar BigInt
type Meter { id: ID! cpu: Float load: [Float] count: Int big: BigInt }
type Query { meter: Meter meters: [Meter] }
type Mutation { reset: Meter }`

// numbersTemplate asks everything a template may ask of the number at F:
// each verb, and each comparison with a whole number, with a fraction, with
// a longer number and with itself, on both sides.
const numbersTemplate = `{{F}}|{{printf "%v" F}}|{{printf "%s" F}}|{{printf "%.2f" F}}|{{printf "%8.1f" F}}|{{printf "%e" F}}|{{printf "%g" F}}|{{printf "%d" F}}` +
	`|{{eq F 3}}|{{eq F 3.0}}|{{eq F 1 3}}|{{ne F 3}}|{{lt F 3.5}}|{{le F 3}}|{{gt F 1.0}}|{{gt F 1}}|{{ge F 3.0}}|{{gt 4 F}}|{{lt 1.5 F}}|{{eq F F}}|{{if F}}set{{else}}zero{{end}}`

// numbersWant is what numbersTemplate prints of a number, from the text the
// server wrote alone.
func numbersWant(text string) string {
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		panic(text)
	}
	plain := r.FloatString(0)
	if !r.IsInt() {
		plain = strings.TrimRight(r.FloatString(40), "0")
	}
	f := new(big.Float).SetPrec(200).SetRat(r)
	near, _ := r.Float64()
	than := func(n float64) int { return r.Cmp(new(big.Rat).SetFloat64(n)) }
	// %g and %e of a number a float64 does not hold have all its digits
	// (%g) or six (%e).
	g := fmt.Sprintf("%g", near)
	if back, _ := new(big.Rat).SetString(g); back.Cmp(r) != 0 {
		g = fmt.Sprintf("%g", f)
	}
	set := "set"
	if r.Sign() == 0 {
		set = "zero"
	}
	return strings.Join([]string{
		plain, plain, plain, fmt.Sprintf("%.2f", f), fmt.Sprintf("%8.1f", f), fmt.Sprintf("%e", f), g, plain,
		fmt.Sprint(than(3) == 0), fmt.Sprint(than(3) == 0), fmt.Sprint(than(3) == 0 || than(1) == 0), fmt.Sprint(than(3) != 0),
		fmt.Sprint(than(3.5) < 0), fmt.Sprint(than(3) <= 0), fmt.Sprint(than(1) > 0), fmt.Sprint(than(1) > 0), fmt.Sprint(than(3) >= 0),
		fmt.Sprint(than(4) < 0), fmt.Sprint(than(1.5) > 0), "true", set,
	}, "|")
}

// TestANumberPrintsByWhatItIsWorth (class guard, I4 of blind test 7): a
// template asks a number every verb and every comparison, and gets the same
// kind of answer whether the server wrote a whole number, a fraction, an
// exponent or more digits than a float64 holds: never Go's %!f(int=3), an
// "incompatible types" or lost digits. Every number × a Float, an item of a
// [Float], an Int and a custom scalar × a query, a list, a mutation,
// --select, api graphql, --jq, c.Print of a Result and of the raw value,
// and a page of rows ranged over.
func TestANumberPrintsByWhatItIsWorth(t *testing.T) {
	matrix(t)
	t.Parallel()
	whole := []string{"0", "3", "1", "-2", "1200000"}
	other := []string{"3.0", "1e3", "3.5", "-0.25", "0.1", "9007199254740993", "12345678901234567890", "1234567890123456789012345678901234567890"}
	fields := []struct {
		name, read, json string
		values           []string
	}{
		{"cpu", ".cpu", `"cpu":%s`, append(whole, other...)},
		{"load", "(index .load 0)", `"load":[%s]`, append(whole, other...)},
		{"count", ".count", `"count":%s`, whole},
		{"big", ".big", `"big":%s`, append(whole, other...)},
	}
	formats := map[string]*commandspec.Format{}
	for _, f := range fields {
		one := strings.ReplaceAll(numbersTemplate, "F", f.read)
		formats[f.name] = &commandspec.Format{Kind: commandspec.FormatTemplate, Text: one}
		formats[f.name+"-rows"] = &commandspec.Format{Kind: commandspec.FormatTemplate, Text: "{{range .}}" + one + "{{end}}"}
	}
	l := decodeList(t, genListWith(t, meterSDL, commandgen.Config{Scalars: map[string]string{"BigInt": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error {
		m.App.Name, m.Output.Formats = "acme", formats
		m.Add(&commandspec.Command{Name: "show", Kind: commandspec.KindCustom, Summary: "Print a Call's result", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"how"}}})
		return nil
	})))
	for _, f := range fields {
		for _, v := range f.values {
			row := `{` + fmt.Sprintf(f.json, v) + `}`
			for _, way := range []struct {
				args []string
				rows bool
			}{
				{args: []string{"meter"}},
				{args: []string{"reset"}},
				{args: []string{"meters"}, rows: true},
				{args: []string{"meter", "--select", f.name}},
				{args: []string{"meters", "--select", f.name}, rows: true},
				{args: []string{"api", "graphql", "--query", "{ meter { " + f.name + " } }", "--jq", ".meter"}},
				{args: []string{"meter", "--jq", "."}},
				{args: []string{"meters", "--jq", "."}, rows: true},
				{args: []string{"show", "result"}},
				{args: []string{"show", "raw"}},
			} {
				format := f.name
				answer := `{"meter":` + row + `,"reset":` + row + `}`
				if way.rows {
					format, answer = f.name+"-rows", `{"meters":[`+row+`]}`
				}
				args := append(append([]string{}, way.args...), "-o", format)
				s := &modelServer{schema: modelSchema(t, meterSDL)}
				s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
					return &Response{Data: picked(req.Document, json.RawMessage(answer))}, nil
				}
				r := runModelApp(t, l, s, func(a *App) {
					a.Handle("show", func(c *Ctx) error {
						res, err := c.Call("meter", nil)
						if err != nil {
							return err
						}
						if c.Args[0] == "raw" {
							return c.Print(res.Raw)
						}
						return c.Print(res)
					})
				}, nil, args...)
				if want := numbersWant(v); r.code != 0 || strings.TrimSuffix(r.stdout, "\n") != want {
					t.Errorf("%q answered %s: exit %d %s\n got %s\nwant %s", args, v, r.code, r.stderr, r.stdout, want)
				}
			}
		}
	}
}

// TestAColumnFunctionsNumberFollowsTheSchema (class guard, I4 of blind test
// 7): the value a Go column takes for a Float or an Int field is a float64
// whatever number the server wrote, so row["cpu"].(float64) never fails.
// Under --select, which has no types, and for any other field, a whole
// number past what a float64 counts keeps its digits as an int or a
// *big.Int.
func TestAColumnFunctionsNumberFollowsTheSchema(t *testing.T) {
	t.Parallel()
	typeOf := func(field string) commandspec.Column {
		return commandspec.ColumnFromFunc(field, func(row map[string]any) string {
			v := row[field]
			if l, ok := v.([]any); ok && len(l) > 0 {
				v = l[0]
			}
			return fmt.Sprintf("%T:%v", v, v)
		})
	}
	const long = "12345678901234567890"
	for _, field := range []string{"cpu", "load", "count", "big"} {
		for _, v := range []string{"0", "3", "3.0", "1e3", "3.5", "9007199254740993", long} {
			if field == "count" && (v == "3.5" || len(v) > 10) {
				continue // no Int holds it
			}
			for _, cmd := range []string{"meter", "meters", "reset"} {
				l := decodeList(t, genListWith(t, meterSDL, commandgen.Config{Scalars: map[string]string{"BigInt": commandspec.ArgJSON}}, hook(func(m *commandgen.Model) error { m.App.Name = "acme"; return nil })))
				l.Command(cmd).Output = &commandspec.CommandOutput{Columns: []commandspec.Column{typeOf(field)}}
				held := v
				if field == "load" {
					held = "[" + v + "]"
				}
				answer := `{"` + field + `":` + held + `}`
				if cmd == "meters" {
					answer = "[" + answer + "]"
				}
				s := &modelServer{schema: modelSchema(t, meterSDL)}
				s.fail = func(_ int, req Request, _ *Response) (*Response, error) {
					return &Response{Data: picked(req.Document, json.RawMessage(`{"`+cmd+`":`+answer+`}`))}, nil
				}
				r := runModelApp(t, l, s, nil, nil, cmd, "-o", "table")
				_, cell, _ := strings.Cut(strings.TrimSpace(r.stdout), "\n")
				want := "float64:"
				if field == "big" && len(v) > 15 {
					want = map[string]string{long: "*big.Int:" + long, "9007199254740993": "int:9007199254740993"}[v]
				}
				if r.code != 0 || !strings.HasPrefix(cell, want) {
					t.Errorf("%s %s answered %s: exit %d %s: the function took %q, want %s", cmd, field, v, r.code, r.stderr, cell, want)
				}
			}
		}
	}
}
