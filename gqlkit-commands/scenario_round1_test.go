package commands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 1 (2026-12-23): a users and teams app, every list-wide
// format kind, offset paging whose page size is the API's limit, both
// confirmation kinds, secrets in and out, a custom command and every
// exit code. Report: docsi/reviews/2026-12-23-blind-test-1.md (private).

// round1Flags are the shared flag settings: -n for --dry-run, --bare
// for --no-headers, in Config.Flags and Options.Flags alike.
var round1Flags = map[string]FlagName{
	commandspec.FlagDryRun:    {Short: "n"},
	commandspec.FlagNoHeaders: {Name: "bare"},
}

func round1Scenarios() []*scenario {
	return []*scenario{{
		name: "round1-users",
		app:  "acme",
		cfg: commandgen.Config{
			Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate},
			Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		},
		opts:       []commandgen.Option{commandgen.Hook(round1Hook), commandgen.RequireHelp()},
		flags:      round1Flags,
		setup:      round1Setup,
		resolve:    round1Resolve,
		inSecrets:  map[string]string{"pw": "hunter-sentinel-pw", "key": "Sentinel.Value_one"},
		outSecrets: map[string]string{"apikey": "apikey-sentinel-"},
		token:      "tok-sentinel-r1",
		probes: []scenProbe{
			{note: "B5: a flag name a hook sets that clashes fails generation", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
				return m.Edit("users", func(c *commandspec.Command) error { c.Arg("role").Flag = "offset"; return nil })
			})}},
		},
		steps: round1Steps(),
	}}
}

// round1Hook is the app's generator hook.
func round1Hook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "acme", Summary: "Users and teams"}
	m.GroupSummaries = map[string]string{
		"user": "Read and change users", "team": "Read and delete teams", "report": "Daily reports",
		"user-count": "Count users",
	}
	m.Secrets.Fields = []string{"User.apiKey"}
	m.Errors.Segment = map[string]int{"FORBIDDEN": commandspec.ExitForbidden, "NOT_FOUND": commandspec.ExitNotFound}
	m.Errors.Exact = map[string]int{"SLOW_DOWN": commandspec.ExitRateLimited}
	m.Output.Formats = map[string]*commandspec.Format{
		"keys":    {Kind: commandspec.FormatLines, Path: ".id"},
		"apikeys": {Kind: commandspec.FormatLines, Path: ".apiKey"},
		"card":    {Kind: commandspec.FormatTemplate, Text: "{{.name}} has key {{.apiKey}}"},
		"env":     {Kind: commandspec.FormatKeyValue, Key: "id", Value: "apiKey"},
	}
	m.Add(&commandspec.Command{
		Name: "user stats", Kind: commandspec.KindCustom, Summary: "Count users per role",
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"by": {Type: commandspec.CustomFlagString, Doc: "count by", Choices: []string{"role", "domain"}},
		}},
	})
	return errors.Join(
		m.Rename("setApiKey", "user set-key"),
		m.Rename("dailyReport", "report daily"),
		m.Edit("users", func(c *commandspec.Command) error {
			c.Arg("createdAfter").Flag = "since"
			return m.Page(c, commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"})
		}),
		m.Edit("user", func(c *commandspec.Command) error { return m.Positional(c, "id") }),
		m.Edit("deleteUser", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Message: "Delete user {id}?"}
			return m.Positional(c, "id")
		}),
		m.Edit("deleteTeam", func(c *commandspec.Command) error {
			c.Confirm = &commandspec.Confirm{Match: "slug"}
			return m.Positional(c, "slug")
		}),
		m.Edit("setApiKey", func(c *commandspec.Command) error { c.Arg("key").Secret = true; return nil }),
		m.Edit("createUser", func(c *commandspec.Command) error { c.Arg("input.password").Secret = true; return nil }),
	)
}

// round1Setup registers user stats: it reads every user and counts them.
func round1Setup(a *App, _ *scenRun) {
	a.Handle("user stats", func(c *Ctx) error {
		res, err := c.CallAll("user list", nil)
		if err != nil || res == nil {
			return err
		}
		var users []struct{ Role, Email string }
		if err := res.Decode(&users); err != nil {
			return err
		}
		counts := map[string]int{}
		for _, u := range users {
			if c.Flags.String("by") == "domain" {
				counts[u.Email[strings.IndexByte(u.Email, '@')+1:]]++
			} else {
				counts[u.Role]++
			}
		}
		return c.Print(counts)
	})
}

// round1Users are the server's 25 users.
func round1Users() []obj {
	var users []obj
	for i := 1; i <= 25; i++ {
		id := fmt.Sprintf("u%d", i)
		role := []string{"MEMBER", "MEMBER", "VIEWER", "MEMBER", "ADMIN"}[i%5]
		var addr any = obj{"street": fmt.Sprintf("%d Main St", i), "city": "Springfield"}
		if i == 2 {
			addr = nil
		}
		users = append(users, obj{
			"id": id, "name": []string{"Alice", "Bob", "Carol", "Dave", "Erin"}[(i-1)%5] + fmt.Sprint(i),
			"email": fmt.Sprintf("user%d@example.com", i), "role": role, "apiKey": "apikey-sentinel-" + id,
			"address": addr, "phones": []any{obj{"kind": "home", "number": fmt.Sprintf("555-01%02d", i)}},
			"createdAt": fmt.Sprintf("2026-11-%02dT10:00:00Z", i),
		})
	}
	return users
}

func round1Resolve(c *scenCall) any {
	users := round1Users()
	switch c.Field {
	case "users":
		var picked []obj
		for _, u := range users {
			if r := argStr(c.Args, "role"); r != "" && u["role"] != r {
				continue
			}
			if after := argStr(c.Args, "createdAfter"); after != "" && u["createdAt"].(string) <= after {
				continue
			}
			picked = append(picked, u)
		}
		page := window(picked, argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 20))
		return obj{"items": anys(page), "totalCount": len(picked)}
	case "user", "setApiKey":
		id := argStr(c.Args, "id")
		switch id {
		case "u404":
			return scenErr("no user u404", "user.NOT_FOUND")
		case "u403":
			return scenErr("not yours", "user.FORBIDDEN.read")
		case "u429":
			return scenErr("slow down", "SLOW_DOWN")
		case "u-weird":
			return scenErr("something odd", "WEIRD")
		case "u503":
			return scenRaw{Status: 503, Body: "<html>down</html>", Type: "text/html"}
		case "u401":
			return scenRaw{Status: 401, Body: `{"code":"TOKEN_EXPIRED","message":"sign in again"}`}
		case "u-null":
			return nil
		case "u-partial":
			return scenPartial{Data: users[0], Errors: []map[string]any{{"message": "the address service is down", "path": []any{"user", "address"}}}}
		}
		for _, u := range users {
			if u["id"] == id {
				return u
			}
		}
		return nil
	case "userCount":
		return 25
	case "dailyReport":
		return "report of " + argStr(c.Args, "day")
	case "teams":
		return []any{obj{"slug": "core", "name": "Core"}, obj{"slug": "web", "name": "Web"}}
	case "createUser":
		in, _ := c.Args["input"].(map[string]any)
		u := users[0]
		u["id"], u["name"] = "u100", in["name"]
		return u
	case "deleteUser", "deleteTeam", "inviteUser":
		return true
	}
	return nil
}

// round1CreateJSON is a valid createUser input without the password.
const round1CreateJSON = `{"address":{"city":"X","street":"Y"},"phones":[{"number":"1"}]}`

func round1Steps() []step {
	ty := "in,out,err"
	return []step{
		// Findings.
		ln("B1: a format that cannot fit a Boolean answer is refused before sending", "user delete u5 -y -o card"),
		ln("B1", "user delete u5 -y -o env"),
		ln("B1: the template on a list", "team list -o card"),
		ln("B1", "user list --all -o card"),
		ln("B2: paged without --all, lines format reads the items", "user list --limit 3 -o keys"),
		ln("B2", "user list --limit 3 -o card"),
		ln("B2", "user list --limit 3 -o env"),
		ln("B2", "user list --limit 3 -o table"),
		ln("B3: -o table on rows with no plain field", "user get u1 --select 'address { city }' -o table"),
		ln("B3", "user get u2 --select 'address { city }' -o table"),
		ln("B3", "user list --limit 2 --select 'address { city }' -o table"),
		ln("B3", "api graphql --query '{ users(limit:2) { items { id apiKey } } }' -o table"),
		ln("B3", "api graphql --query '{ teams { slug name } }' -o table"),
		ln("B3: a mutation through api graphql -o table", `api graphql --query 'mutation { setApiKey(id:"u1", key:"not-secret") { id } }' -o table`),
		ln("B4: required fields inside list items are checked", `user create --name Carol --password-stdin --input-json '{"address":{"city":"X","street":"Y"},"phones":[{"kind":"home"}]}'`).input("«pw»\n"),
		ln("B6: a date flag sends YYYY-MM-DD", "report daily --day 2026-12-01 -n"),
		ln("B6", "report daily --day 7d -n"),
		ln("B6", "report daily --day +1d -n"),
		ln("B7: two stdin readers whatever stdin holds", "user create --name C --password-stdin --input-json -").input("«pw»\n"),
		ln("B7", "user create --name C --password-stdin --input-json - -n").input(round1CreateJSON),
		ln("B8: a --<flag>-stdin switch is described as a switch", "describe --json user set-key"),
		ln("B8", "user set-key --id u1 --key-stdin abc").input("«key»\n"),
		ln("B9: the custom command reads every page", "user stats"),
		ln("B10: help of a page-size argument named limit", "user list --help"),
		ln("B10", "user list --jq '.items|length'"),
		ln("B10", "user list --limit 30 --all"),
		ln("B11: an unknown subcommand of completion", "completion nope"),
		ln("B11", "user nope"),
		ln("B12: api graphql runs a mutation without a confirmation", `api graphql --query 'mutation { deleteUser(id:"u1") }'`),
		ln("B12", "api graphql --help"),
		ln("B13: describe without --json", "describe user get"),
		ln("B13", "describe --json user get"),
		ln("B13", "describe --json --llms"),
		ln("B14: a bad --jq does not repeat the expression", "user get u1 --jq '.['"),
		ln("B14: an unknown command", "nope"),
		ln("B15: inline --input-json that is not an object", "user create --name C --password-stdin --input-json '[1]'").input("«pw»\n"),
		ln("B16: llms.txt", "describe --llms"),
		ln("B17: a group's describe has the command's flag objects", "describe --json user"),
		ln("B18: time forms", "user list --since 24h -n"),
		ln("B18", "user list --since 30m -n"),
		ln("B18", "user list --since 90s -n"),
		ln("B18", "user list --since 1h30m -n"),
		ln("B18", "user list --since 2w -n"),
		ln("B18", "user list --since 1.5d -n"),
		ln("B18", "user list --since 0d -n"),
		ln("B18", "user list --since 1y -n"),
		ln("B18", "user list --since 7D -n"),
		ln("B18", "user list --since ' 7d' -n"),
		ln("B18: a bare day is UTC midnight", "user list --since 2026-12-01 -n"),
		ln("B18: a date flag takes a timestamp's own day", "report daily --day 2026-12-01T23:30:00-05:00 -n"),
		ln("B18: an age is the past", "invite-user --email a@example.com --expires-at 7d -n"),
		ln("B18", "invite-user --email a@example.com --expires-at +7d -n"),
		ln("B21: a single object's table", "user get u1 -o table"),

		// Checked and right: positional and flag.
		ln("ok: positional", "user get u2"),
		ln("ok: the same as the flag", "user get --id u2"),
		ln("ok: both is exit 2", "user get u2 --id u3"),
		ln("ok: missing is exit 2", "user get"),
		ln("ok: extra words", "user get u1 u2"),
		// Ordinary confirmation.
		ln("ok: no terminal and no --yes", "user delete u5"),
		ln("ok: --yes runs", "user delete u5 --yes"),
		ln("ok: y on a terminal runs", "user delete u5").input("y\n").term(ty),
		ln("ok: n on a terminal is exit 10", "user delete u5").input("n\n").term(ty),
		ln("ok: -y on a terminal skips the prompt", "user delete u5 -y").term(ty),
		ln("ok: --dry-run shows the question", "user delete u5 -n"),
		// Typed-back confirmation.
		ln("ok: -y alone does not skip a typed-back confirmation", "team delete core -y"),
		ln("ok: a wrong --confirm", "team delete core --confirm web"),
		ln("ok: the right --confirm", "team delete core --confirm core"),
		ln("ok: by --slug", "team delete --slug core --confirm core"),
		ln("ok: case-sensitive", "team delete core --confirm CORE"),
		ln("ok: typed back on a terminal", "team delete core").input("core\n").term(ty),
		ln("ok: a wrong value typed", "team delete core").input("web\n").term(ty),
		ln("ok: -y still prompts", "team delete core -y").input("core\n").term(ty),
		ln("ok: --confirm only where it fits", "user get u1 --confirm x"),
		// Secrets in.
		ln("ok: a secret on argv is refused without echo", "user set-key --id u1 --key «key»"),
		ln("ok: --key=VALUE too", "user set-key --id u1 --key=«key»"),
		ln("ok: no terminal and no --key-stdin", "user set-key --id u1"),
		ln("ok: from stdin, newline trimmed", "user set-key --id u1 --key-stdin").input("«key»\n"),
		ln("ok: redacted in a dry run", "user set-key --id u1 --key-stdin -n").input("«key»\n"),
		ln("ok: a no-echo prompt on a terminal", "user set-key --id u1").input("«key»\n").term(ty),
		ln("ok: a secret field in inline JSON is refused", `user create --name C --input-json '{"password":"«pw»","address":{"city":"X","street":"Y"},"phones":[{"number":"1"}]}'`),
		ln("ok: from --input-json -", "user create --name C --input-json -").input(`{"password":"«pw»","address":{"city":"X","street":"Y"},"phones":[{"number":"1"}]}`),
		ln("ok: from @file", "user create --name C --input-json @«tmp»/in.json").file("in.json", `{"password":"«pw»","address":{"city":"X","street":"Y"},"phones":[{"number":"1"}]}`),
		ln("ok: from --password-stdin", "user create --name C --password-stdin --input-json '"+round1CreateJSON+"'").input("«pw»\n"),
		ln("ok: dry run of create", "user create --name C --password-stdin --input-json '"+round1CreateJSON+"' -n").input("«pw»\n"),
		// Masking.
		ln("ok: masked in json", "user get u1"),
		ln("ok: masked in yaml", "user get u1 -o yaml"),
		ln("ok: masked in a table", "user list --limit 2 -o table"),
		ln("ok: masked in lines", "user list --limit 2 -o apikeys"),
		ln("ok: masked in a template", "user get u1 -o card"),
		ln("ok: masked in key-value", "user get u1 -o env"),
		ln("ok: masked under an alias", "user get u1 --select 'id k: apiKey'"),
		ln("ok: masked in NDJSON", "user list --all --limit 2"),
		ln("ok: masked in api graphql with an alias", `api graphql --query '{ user(id:"u1") { id k: apiKey } }'`),
		ln("ok: --show-secrets unmasks", "user get u1 --show-secrets").reveal(),
		ln("ok: --show-secrets in a template", "user get u1 -o card --show-secrets").reveal(),
		ln("ok: the mask mode wins over --show-secrets", "user get u1 --show-secrets").with("AGENT"),
		ln("ok: the mask mode in a table", "user list --limit 2 -o table --show-secrets").with("AGENT"),
		ln("ok: the mask mode in api graphql", `api graphql --query '{ user(id:"u1") { apiKey } }'`).with("AGENT"),
		ln("ok: describe --llms says the mask mode is on", "describe --llms").with("AGENT"),
		// Output.
		ln("ok: a table on a terminal", "user list --limit 2").term("out"),
		ln("ok: indented JSON of one object on a terminal", "user get u1").term("out"),
		ln("ok: --json is compact on a terminal", "user get u1 --json").term("out"),
		ln("ok: --jq on a terminal prints JSON", "user get u1 --jq .name").term("out"),
		ln("ok: --jq that changes the shape with -o table", "user list --jq '.items[0].id' -o table"),
		ln("ok: --select replaces the selection", "user get u1 --select 'id email'"),
		ln("ok: --select drives the columns", "user list --limit 2 --select 'id email' -o table"),
		ln("ok: --select is absent on a scalar answer", "user-count get --select id"),
		ln("ok: --all is absent on an unpaged command", "team list --all"),
		ln("ok: --bare is absent on a scalar answer", "user-count get --bare"),
		ln("ok: --bare drops the header", "team list -o table --bare"),
		// Paging.
		ln("ok: --all", "user list --all"),
		ln("ok: --all --limit 7 is one request of 7", "user list --all --limit 7"),
		ln("ok: --all --offset 22", "user list --all --offset 22"),
		ln("ok: --limit 0 is refused", "user list --limit 0"),
		ln("ok: --limit -1 is refused", "user list --limit -1"),
		ln("ok: --all -n shows the first page", "user list --all -n"),
		// Dry run against the real request.
		ln("ok: dry run", "user list --role admin -n"),
		ln("ok: the real request", "user list --role admin"),
		ln("ok: dry run of get", "user get u1 -n"),
		// Time and enums.
		ln("ok: 7d is the past", "user list --since 7d -n"),
		ln("ok: -7d too", "user list --since -7d -n"),
		ln("ok: +7d is the future", "user list --since +7d -n"),
		ln("ok: RFC 3339", "user list --since 2026-12-01T10:00:00+02:00 -n"),
		ln("ok: garbage names the forms", "user list --since soon"),
		ln("ok: a bad enum lists the choices", "user list --role boss"),
		// Exit codes.
		ln("ok: Segment NOT_FOUND is 5", "user get u404"),
		ln("ok: Segment FORBIDDEN is 4", "user get u403"),
		ln("ok: Exact is 7", "user get u429"),
		ln("ok: HTTP 503 is 8", "user get u503"),
		ln("ok: HTTP 401 with a non-GraphQL body is 3", "user get u401"),
		ln("ok: partial data is 11, data printed", "user get u-partial"),
		ln("ok: a null object is 5", "user get u-null"),
		ln("ok: validation failed is 9", "api graphql --query '{ nope }'"),
		ln("ok: an unmapped code is 1", "user get u-weird"),
		ln("ok: connection refused is 8", "user get u1").host("http://ADDR/graphql"),
		ln("ok: on a terminal the human line comes first", "user get u404").term("err"),
		// Help and describe.
		ln("ok: help nope", "help nope"),
		ln("ok: help user nope", "help user nope"),
		ln("ok: describe of describe", "describe --json describe"),
		ln("ok: describe of api graphql", "describe --json api graphql"),
		ln("ok: describe of the custom command", "describe --json user stats"),
		ln("ok: describe --llms COMMAND is exit 2", "describe --llms user"),
		ln("ok: describe --json nope", "describe --json nope"),
		// Completion.
		ln("ok: enum values complete", "__complete user list --role ''"),
		ln("ok: formats complete", "__complete user get u1 -o ''"),
		ln("ok: custom choices complete", "__complete user stats --by ''"),
		ln("ok: subcommands complete", "__complete user ''"),
		// The custom command.
		ln("ok: choices are checked before the handler", "user stats --by team"),
		ln("ok: extra words are refused", "user stats extra"),
		ln("ok: --dry-run prints the request", "user stats -n"),
		ln("ok: c.Print through yaml", "user stats --by domain -o yaml"),
		ln("ok: c.Print through a table", "user stats -o table"),
	}
}
