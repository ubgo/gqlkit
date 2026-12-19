package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// fuzzToken is the token every fuzz run sends; it must never be printed.
const fuzzToken = "tok_fuzz_never_printed"

// FuzzArgs feeds arbitrary command lines and stdin to the shop app (flags,
// positionals, values, @files, --jq, -o, --select): whatever the input, the
// app returns (no panic, no hang), exits with a documented code, ends a
// failure with one JSON error line naming that exit, and never prints the
// token. A short run is part of the suite (the seeds below); run longer
// with: go test -run '^$' -fuzz FuzzArgs -fuzztime 2m
func FuzzArgs(f *testing.F) {
	list := genList(f, shopSDL, shopConfig)
	for _, seed := range []string{
		"order list", "order list --all --limit 2 -o table", "order get 1", "order cancel 1 --yes",
		"var list -p shop -e dev", "var set K --value-stdin -p shop", "var set K --value x",
		"export --format json -p shop", "import - --replace --yes -p shop", "import @/nonexistent -p shop",
		"product create --title a --price-cents x", "product create --input-json {", "--jq .[ order list",
		"order list --select id{", "-o nope order list", "--host :// order list", "--timeout -1s ping",
		"describe --json", "describe nope", "api graphql --query {", "api graphql --var a", "profile set x",
		"--", "-", "--=x", "-pp", "order", "var", "vars list --project=", "order list --limit -5",
	} {
		f.Add(seed, "A=1\n")
	}
	documented := map[int]bool{}
	for code := range commandspec.ExitNames {
		documented[code] = true
	}
	f.Fuzz(func(t *testing.T, line, stdin string) {
		args := strings.Fields(line)
		e := newEnv(t, list)
		e.vars["ACME_TOKEN"] = fuzzToken
		e.fake.on("orders", `{"edges":[{"node":{"id":"o1","number":"1","status":"NEW","total":1,"customer":{"id":"c","email":"a@example.com","name":"A"},"createdAt":"2026-01-01T00:00:00Z"},"cursor":"c1"}],"pageInfo":{"hasNextPage":false,"endCursor":null}}`)
		r := e.run(stdin, args...)
		if !documented[r.code] {
			t.Fatalf("%q: exit %d is not documented", line, r.code)
		}
		if !strings.Contains(line+stdin, fuzzToken) && (strings.Contains(r.stdout, fuzzToken) || strings.Contains(r.stderr, fuzzToken)) {
			t.Fatalf("%q: the token was printed", line)
		}
		if r.code == 0 {
			return
		}
		lines := strings.Split(strings.TrimSpace(r.stderr), "\n")
		var el Error
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &el); err != nil || el.Exit != r.code || el.Code == "" {
			t.Fatalf("%q: exit %d without a JSON error line: %q", line, r.code, r.stderr)
		}
	})
}
