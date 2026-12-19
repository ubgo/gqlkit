package commandgen

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/ubgo/gqlkit/gqlkit/pkg/schemagql"
)

// FromFiles loads the config and the schema and generates. schemaGlobs
// wins over schema.files; relative schema.files globs are read from the
// config file's folder.
func FromFiles(configPath string, schemaGlobs []string, generatorVersion string) (*Output, error) {
	cfg, raw, err := commandspec.LoadConfig(configPath)
	if err != nil {
		return nil, err
	}
	globs := schemaGlobs
	if len(globs) == 0 {
		dir := filepath.Dir(configPath)
		for _, g := range cfg.Schema.Files {
			if !filepath.IsAbs(g) {
				g = filepath.Join(dir, g)
			}
			globs = append(globs, g)
		}
	}
	if len(globs) == 0 {
		return nil, fmt.Errorf("no schema: pass -s or set schema.files in %s", configPath)
	}
	text, err := schemaText(globs)
	if err != nil {
		return nil, err
	}
	schema, err := schemagql.GetSchema(globs)
	if err != nil {
		return nil, err
	}
	return Generate(Input{Schema: schema, SchemaText: text, Config: cfg, ConfigText: raw, Generator: generatorVersion})
}

// schemaText is every schema file's content in name order, for the hash.
func schemaText(globs []string) ([]byte, error) {
	var names []string
	for _, g := range globs {
		m, err := doublestar.FilepathGlob(g)
		if err != nil {
			return nil, fmt.Errorf("schema glob %s: %w", g, err)
		}
		if len(m) == 0 {
			return nil, fmt.Errorf("schema glob %s matches no file", g)
		}
		names = append(names, m...)
	}
	sort.Strings(names)
	var out []byte
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}
