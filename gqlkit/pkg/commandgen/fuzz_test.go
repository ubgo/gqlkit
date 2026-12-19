package commandgen

import (
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
)

// FuzzConfig feeds arbitrary commands.config.jsonc text to the config
// loader and, when it loads, to the generator on the shapes schema:
// neither may panic, and a list the generator writes must parse back. A
// short run (the seeds) is in the suite; run longer with:
// go test ./pkg/commandgen -run '^$' -fuzz FuzzConfig -fuzztime 2m
func FuzzConfig(f *testing.F) {
	schema, err := schemagql.GetSchema([]string{"testdata/shapes/schema.graphql"})
	if err != nil {
		f.Fatal(err)
	}
	for _, seed := range []string{
		`{}`, `{"app":{"name":"x"}}`, `// c` + "\n" + `{"app":{"name":"x",},}`, `{"app":{"name":"x"},"flags":{"inputObjects":{"prefix":"arg","flatten":3}}}`,
		`{"app":{"name":"x"},"commands":{"widgets":{"name":"w l","paging":false}}}`, `{"app":{"name":"x"},"commands":{"gadgetPage":{"paging":{"style":"cursor","cursor":"cursor","next":".nextCursor","items":".items"}}}}`,
		`{"app":{"name":"x"},"operations":{"include":["w*"],"exclude":["widget"]}}`, `{"app":{"name":"x"},"naming":{"style":"flat"}}`,
		`{"app":{"name":"x"},"commands":{"ping":{"positional":["nope"]}}}`, `{"app":{"name":"x"},"values":{"v":{"fallback":{"query":"{","pick":"."}}}}`,
		`{"unknown":1}`, `[`, `{"app":{"name":""}}`, `{"app":{"name":"x"},"output":{"formats":{"json":{"kind":"lines"}}}}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		cfg, err := commandspec.ParseConfig([]byte(text))
		if err != nil {
			return
		}
		out, err := Generate(Input{Schema: schema, SchemaText: []byte("s"), Config: cfg, ConfigText: []byte(text), Generator: "fuzz"})
		if err != nil {
			return
		}
		if _, err := commandspec.ParseList(out.Files[commandspec.ListFile]); err != nil {
			t.Fatalf("the generated list does not parse: %v", err)
		}
	})
}
