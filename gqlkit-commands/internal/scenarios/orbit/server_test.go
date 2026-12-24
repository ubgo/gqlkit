package orbit_test

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

var (
	// Shapes are the shapes of a secret the echo sweep tried.
	Shapes = map[string]string{
		"spaces": "my % pass word", "quotes": `a"%'b\c`, "unicode": "pä%ß→秘", "lines": "-----BEGIN %-----\nabc%def\n-----END-----",
		"number": "90210", "base64": "c2Vj%cmV0==", "command": "project-list", "url": "a/b?%=1&c d+e%", "html": "<b>%&amp;</b>",
		"short": "x7q", "two": "zq", "control": "a\x1b[31m%\x07", "word": "atlas-key", "json": `{"k":"%"}`, "lead": " lead % trail ",
		"null": "nullish", "long": "L%" + strings.Repeat("z", 300), "combining": "e\u0301%", "assignment": "%=value;x", "tab": "a\t%",
		"bearer": "Bearer %x",
	}
	// encodings write a value as real servers do in an error.
	encodings = map[string]func(string) string{
		"plain":  func(s string) string { return s },
		"quoted": strconv.Quote,
		"url":    func(s string) string { return url.QueryEscape(s) + " " + url.PathEscape(s) },
		"b64":    func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) },
		"hex":    func(s string) string { return hex.EncodeToString([]byte(s)) },
		"upper":  strings.ToUpper,
		"lower":  strings.ToLower,
		"html":   html.EscapeString,
		"trunc":  func(s string) string { return s[:len(s)*3/4] + "..." },
		"sq":     func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" },
		"ws":     func(s string) string { return strings.Join(strings.Fields(s), " ") },
		"lines":  func(s string) string { return strings.Split(s, "\n")[0] },
	}
)

// Secrets are the fake server's sentinels.
func Secrets() map[string]string {
	m := map[string]string{"pin": "48151623", "ratio": "0.27182818"}
	for _, n := range []string{"META", "CODE1", "CODE2", "PROJKEY", "MATRIX", "ENVKEY", "DBPASS", "SIGN", "APITOK", "SSHTOK", "PRIV", "REC1", "REC2", "MASTER", "SESSION"} {
		m[n] = harness.Sentinel("", n)
	}
	return m
}

// Resolve is the orbit server's data; every secret comes from
// harness.Call.secret, so a sweep can change its shape.
func Resolve(c *harness.Call) any {
	person := harness.Obj{"id": "u1", "name": "Alice", "email": "alice@example.com"}
	environment := func(vars ...any) harness.Obj {
		return harness.Obj{"id": "e1", "name": "production", "deployKey": c.Secret("ENVKEY"), "variables": append([]any{}, vars...)}
	}
	variable := func(k, v string, secret bool) harness.Obj {
		return harness.Obj{"key": k, "value": v, "secret": secret, "note": nil, "updatedAt": "2026-12-20T10:00:00Z", "environment": environment()}
	}
	vars := []any{
		variable("API_URL", "https://api.example.com", false), variable("DB_PIN", c.Secret("DBPASS"), true), variable("LOG_LEVEL", "info", false),
		variable("SIGNING_KEY", c.Secret("SIGN"), true), variable("REGION", "eu", false),
	}
	project := func(slug string) any {
		if slug == "nope" {
			return nil
		}
		return harness.Obj{
			"id": "p1", "slug": slug, "name": "Atlas", "pin": json.Number("48151623"), "ratio": json.Number("0.27182818"),
			"meta": harness.Obj{"inner": c.Secret("META"), "n": 5}, "codes": []any{c.Secret("CODE1"), c.Secret("CODE2")}, "deployKey": c.Secret("PROJKEY"),
			"matrix": []any{[]any{c.Secret("MATRIX")}}, "environments": []any{environment(vars...)}, "variables": vars, "owner": person,
		}
	}
	creds := []any{
		harness.Obj{"__typename": "ApiToken", "id": "c1", "label": "ci", "token": c.Secret("APITOK"), "createdAt": "2026-12-01T00:00:00Z", "scopes": []any{"read"}},
		harness.Obj{"__typename": "SshKey", "id": "c2", "label": "deploy", "token": c.Secret("SSHTOK"), "privateKey": c.Secret("PRIV"), "fingerprint": "aa:bb"},
	}
	pick := func(items []any, key, want string) any {
		for _, it := range items {
			if it.(harness.Obj)[key] == want {
				return it
			}
		}
		return nil
	}
	in, _ := c.Args["input"].(map[string]any)
	switch c.Field {
	case "me", "invitePerson":
		return person
	case "projects":
		return []any{project("atlas"), project("borealis")}
	case "project", "setPin":
		return project(fake.Str(c.Args, "slug"))
	case "variables", "exportVariables":
		return vars
	case "variable":
		return pick(vars, "key", fake.Str(c.Args, "key"))
	case "variablePage":
		from, _ := strconv.Atoi(fake.Str(c.Args, "after"))
		page := fake.Window(vars, from, fake.Int(c.Args, "first", 2))
		to := from + len(page)
		return harness.Obj{"nodes": page, "pageInfo": harness.Obj{"hasNextPage": to < len(vars), "endCursor": strconv.Itoa(to)}}
	case "credentials":
		return creds
	case "credential":
		return pick(creds, "id", fake.Str(c.Args, "id"))
	case "search":
		return append(creds, harness.Obj{"__typename": "Note", "id": "n1", "text": "hello", "value": "plain note"})
	case "recoveryCodes":
		return []any{c.Secret("REC1"), c.Secret("REC2")}
	case "masterKey":
		return c.Secret("MASTER")
	case "health":
		return harness.Obj{"status": "ok", "version": "9"}
	case "checkPin", "deleteVariable", "deleteProject":
		return true
	case "deploysWithKey":
		return []any{environment()}
	case "login":
		return harness.Obj{"id": "s1", "token": c.Secret("SESSION"), "person": person}
	case "setVariable":
		out := variable(fmt.Sprint(in["key"]), fmt.Sprint(in["value"]), true)
		out["note"] = in["note"]
		return out
	case "createConnection", "importConnection":
		return harness.Obj{"id": "k1", "name": in["name"], "url": in["url"]}
	case "importCredentials":
		return creds[:1]
	case "createToken":
		creds[0].(harness.Obj)["label"] = fake.Str(c.Args, "label")
		return creds[0]
	}
	return nil
}

// thescenTexts is every value of a JSON value as text, keys in order.
func thescenTexts(v any) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, thescenTexts(x[k])...)
		}
	case harness.OrderedMap:
		for _, kv := range x {
			out = append(out, thescenTexts(kv.Value)...)
		}
	case []any:
		for _, e := range x {
			out = append(out, thescenTexts(e)...)
		}
	case nil:
	default:
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// Bend is how the orbit server misbehaves. An error without
// data quotes the values it was given only: the run cannot know a value
// of the server's it never received (the report's "Not findings").
func Bend(c *harness.Call, data harness.OrderedMap) any {
	given, all := thescenTexts(c.Vars), append(thescenTexts(c.Vars), thescenTexts(data)...)
	join := func(vals []string, f func(string) string) string {
		out := make([]string, len(vals))
		for i, s := range vals {
			out[i] = f(s)
		}
		return strings.Join(out, " | ")
	}
	plain := encodings["plain"]
	last, first := "", ""
	if len(given) > 0 {
		first, last = given[0], given[len(given)-1]
	}
	body := func(v any) string {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v)
		return b.String()
	}
	fail := func(msg string, ext harness.Obj, data any) harness.Raw {
		return harness.Raw{Body: body(harness.OrderedMap{{Key: "errors", Value: []any{harness.Obj{"message": msg, "path": []any{"x"}, "extensions": ext}}}, {Key: "data", Value: data}})}
	}
	each := func(f func(v any) any) harness.Raw {
		out := harness.OrderedMap{}
		for _, kv := range data {
			out.Set(kv.Key, f(kv.Value))
		}
		return harness.Raw{Body: body(harness.Obj{"data": out})}
	}
	vars, _ := json.Marshal(c.Vars)
	if name, ok := strings.CutPrefix(c.Mode, "echo-"); ok && encodings[name] != nil {
		return fail("refused: "+join(given, encodings[name]), nil, nil)
	}
	switch c.Mode {
	case "echo-vars":
		return fail("could not handle "+string(vars), harness.Obj{"code": "bad"}, nil)
	case "echo-body":
		return fail("could not handle "+c.Body, nil, nil)
	case "echo-jj":
		b, _ := json.Marshal(string(vars))
		return fail("refused: "+string(b), nil, nil)
	case "code":
		return fail("no", harness.Obj{"code": join(given, plain)}, nil)
	case "path":
		return harness.Raw{Body: body(harness.Obj{"errors": []any{harness.Obj{"message": "no", "path": []any{last, 3, first}}}, "data": nil})}
	case "reqid":
		raw := fail("no", nil, nil)
		raw.Header = map[string]string{"X-Request-Id": last}
		return raw
	case "auth":
		return fail("token "+c.Header.Get("Authorization")+" is expired", harness.Obj{"code": "auth"}, nil)
	case "locked":
		return fail("row has "+join(given, plain), harness.Obj{"code": "var.LOCKED"}, nil)
	case "partial":
		return fail("a row holds "+join(all, plain), harness.Obj{"code": "row"}, data)
	case "partial-num":
		return fail("pin 48151623 ratio 0.27182818 vars "+string(vars), harness.Obj{"code": "row"}, data)
	case "http-html":
		return harness.Raw{Status: http.StatusBadGateway, Type: "text/html", Body: "<html>bad gateway " + c.Body + " " + c.Header.Get("Authorization") + "</html>"}
	case "http-json":
		return harness.Raw{Status: http.StatusBadRequest, Body: body(harness.Obj{"error": harness.Obj{"code": "bad", "message": "cannot read " + join(given, plain)}})}
	case "http-str":
		return harness.Raw{Status: http.StatusConflict, Body: body(harness.Obj{"error": "conflict on " + join(given, plain)})}
	case "http-text":
		return harness.Raw{Status: http.StatusInternalServerError, Type: "text/plain", Body: join(all, plain)}
	case "text200":
		return harness.Raw{Type: "text/plain", Body: join(all, plain)}
	case "cut":
		return harness.Raw{Body: `{"data":{"x":"` + join(all, plain)}
	case "badchar":
		return harness.Raw{Body: join(all, plain) + `{"data":`}
	case "wrongtype":
		return harness.Raw{Body: body(harness.Obj{"data": join(all, plain)})}
	case "strroot":
		return each(func(v any) any { b, _ := json.Marshal(v); return string(b) })
	case "list":
		return each(func(v any) any { return []any{v} })
	case "extra":
		data.Set("extra", harness.Obj{"value": c.Secret("MASTER")})
		return harness.Raw{Body: body(harness.Obj{"data": data})}
	case "redirect":
		return harness.Raw{Status: http.StatusFound, Header: map[string]string{"Location": "/else?k=" + url.QueryEscape(last)}}
	case "hang":
		return harness.Raw{HangUp: true}
	}
	return nil
}
