package vault_test

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// What the vault hides.
const (
	dbValue   = "granite pier$1"
	mailValue = "it's-a-lantern"
	newKey    = "harvest-moon-key"
)

func variable(key, value string, secret bool) h.Obj {
	return h.Obj{"key": key, "value": value, "secret": secret}
}

var stored = []any{variable("API_URL", "https://api.example.com", false), variable("DB_WORD", dbValue, true), variable("LOG_LEVEL", "info", false), variable("MAIL_WORD", mailValue, true)}

func environments() []any {
	return []any{h.Obj{"id": "e1", "name": "dev", "color": "GRAY"}, h.Obj{"id": "e2", "name": "prod", "color": "PURPLE"}}
}

func project(slug string) any {
	names, all := map[string]string{"web": "Web shop", "ops": "Tools"}, environments()
	if strings.HasPrefix(slug, "swept") { // whatever the sweep makes up is there
		names[slug] = slug
		for i := range 100 {
			name := "swept" + strconv.Itoa(i)
			all = append(all, h.Obj{"id": "e_" + name, "name": name, "color": "GRAY"})
		}
	}
	if names[slug] == "" {
		return nil
	}
	return h.Obj{"id": "p_" + slug, "slug": slug, "name": names[slug], "archived": false, "environments": all}
}

// resolve is the vault's server. Its modes: denied, conflict,
// partial and "raw STATUS BODY" of the lookup of a project.
func resolve(c *h.Call) any {
	str := func(name string) string { return fake.Str(c.Args, name) }
	if raw, ok := h.RawMode(c); ok && c.Field == "projectBySlug" {
		return raw
	}
	if c.Field != "projectBySlug" {
		switch c.Mode {
		case "denied":
			return h.Err("not yours", "FORBIDDEN")
		case "quotes":
			return h.Err("cannot store "+str("value"), "BAD_VALUE")
		case "partial":
			return h.Partial{Data: stored, Errors: []map[string]any{{"message": "one is locked"}}}
		}
	}
	switch c.Field {
	case "viewer":
		return h.Obj{"id": "u1", "name": "Alice"}
	case "renameViewer":
		return h.Obj{"id": "u1", "name": str("name")}
	case "projects":
		return []any{project("web"), project("ops")}
	case "projectBySlug":
		return project(str("slug"))
	case "createProject":
		in, _ := c.Args["input"].(map[string]any)
		return h.Obj{"id": "p_new", "slug": in["slug"], "name": fake.Str(in, "name"), "archived": false, "environments": []any{h.Obj{"id": "e9", "name": "dev", "color": cmp.Or(fake.Str(in, "color"), "GRAY")}}}
	case "archiveProject":
		return h.Obj{"id": str("projectId"), "slug": "web", "name": "Web shop", "archived": c.Args["archived"], "environments": environments()}
	case "environments":
		return environments()
	case "deleteEnvironment", "revokeAccessKey":
		return true
	case "variables", "exportVariables":
		var out []any
		if strings.HasPrefix(str("projectId"), "p_swept") && c.Field == "exportVariables" {
			for i := range 100 {
				out = append(out, variable("swept"+strconv.Itoa(i), "1", false))
			}
		}
		for _, v := range stored {
			if strings.HasPrefix(v.(h.Obj)["key"].(string), str("prefix")) {
				out = append(out, v)
			}
		}
		return out
	case "variable":
		for _, v := range stored {
			if v.(h.Obj)["key"] == str("key") {
				return v
			}
		}
		if strings.HasPrefix(str("key"), "swept") {
			return variable(str("key"), "1", false)
		}
		return nil
	case "setVariable":
		return variable(str("key"), str("value"), c.Args["secret"] == true)
	case "unsetVariables":
		keys, _ := c.Args["keys"].([]any)
		return len(keys)
	case "importVariables":
		return h.Obj{"added": strings.Count(str("text"), "="), "removed": 0}
	case "changes":
		return []any{h.Obj{"id": "c1", "key": "LOG_LEVEL", "value": "from debug to info", "at": "2026-12-01T10:00:00Z"}}
	case "accessKeys":
		return []any{h.Obj{"id": "k1", "name": "ci", "role": "READER", "token": nil}}
	case "createAccessKey":
		return h.Obj{"id": "k2", "name": str("name"), "role": str("role"), "token": newKey}
	}
	return nil
}
