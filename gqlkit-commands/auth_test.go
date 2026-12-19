package commands

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/store"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Spec section 4, one table per setting, one row per cell; plus login,
// device login, the legacy import and the profile commands.

const meJSON = `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`

// saveLogin stores a token and a profile's fields directly.
func (e *env) saveLogin(profile, host, token string, fields map[string]string) {
	e.t.Helper()
	st := &store.Store{Dir: e.cfgDir, Mode: commandspec.StoreAuto, Service: "acme", Keyring: e.keyring}
	if token != "" {
		if _, err := st.SetToken(profile, host, token); err != nil {
			e.t.Fatal(err)
		}
	}
	p, _ := st.LoadProfiles()
	f := map[string]string{"host": host}
	for k, v := range fields {
		f[k] = v
	}
	p.Profiles[profile] = f
	if err := st.SaveProfiles(p); err != nil {
		e.t.Fatal(err)
	}
}

// lastAuth is the Authorization header of the last request.
func (e *env) lastAuth() string {
	reqs := e.fake.requests()
	if len(reqs) == 0 {
		return "<no request>"
	}
	return reqs[len(reqs)-1].Header.Get("Authorization")
}

func TestTokenPrecedence(t *testing.T) {
	t.Parallel()
	type row struct {
		name    string
		sources string // auth.sources override; "" keeps the default
		stdin   bool
		env     bool
		profile string // --profile
		envProf string // ACME_PROFILE
		work    bool   // profile "work" has a saved login
		saved   bool   // the default profile has a saved login
		legacy  bool   // an old config.json exists
		want    string // Authorization header, or "exit N"
	}
	rows := []row{
		{name: "stdin beats all", stdin: true, env: true, profile: "work", work: true, saved: true, want: "Bearer tok_stdin"},
		{name: "env beats profile", env: true, profile: "work", work: true, saved: true, want: "Bearer tok_env"},
		{name: "env beats saved", env: true, saved: true, want: "Bearer tok_env"},
		{name: "--profile login", profile: "work", work: true, saved: true, want: "Bearer tok_work"},
		{name: "ACME_PROFILE login", envProf: "work", work: true, saved: true, want: "Bearer tok_work"},
		{name: "--profile beats ACME_PROFILE", profile: "default", envProf: "work", work: true, saved: true, want: "Bearer tok_saved"},
		{name: "named profile without login does not fall through", profile: "work", saved: true, want: "exit 3"},
		{name: "default saved login", saved: true, legacy: true, want: "Bearer tok_saved"},
		{name: "legacy import last", legacy: true, want: "Bearer tok_legacy"},
		{name: "none: no header", want: ""},
		{name: "env off by config", sources: `["stdin","profile","saved"]`, env: true, saved: true, want: "Bearer tok_saved"},
		{name: "public API sends no token", sources: `[]`, env: true, saved: true, want: ""},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			cfg := shopConfig
			if r.sources != "" {
				cfg = strings.Replace(cfg, `"auth": {`, `"auth": { "sources": `+r.sources+`,`, 1)
			}
			e := newEnv(t, genList(t, shopSDL, cfg))
			e.fake.on("me", meJSON)
			host := e.fake.srv.URL
			if r.saved {
				e.saveLogin("default", host, "tok_saved", nil)
			}
			if r.work {
				e.saveLogin("work", host, "tok_work", nil)
			}
			if r.legacy {
				if err := os.MkdirAll(e.cfgDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(e.cfgDir, "config.json"), []byte(`{"token":"tok_legacy","host":"`+host+`"}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if r.env {
				e.vars["ACME_TOKEN"] = "tok_env"
			}
			if r.envProf != "" {
				e.vars["ACME_PROFILE"] = r.envProf
			}
			args := []string{"whoami"}
			stdin := ""
			if r.stdin {
				args, stdin = append(args, "--token-stdin"), "tok_stdin\n"
			}
			if r.profile != "" {
				args = append(args, "--profile", r.profile)
			}
			res := e.run(stdin, args...)
			if strings.HasPrefix(r.want, "exit ") {
				if got := "exit " + itoa(res.code); got != r.want {
					t.Fatalf("got %s, want %s: %s", got, r.want, res.stderr)
				}
				return
			}
			if res.code != 0 {
				t.Fatalf("exit %d: %s", res.code, res.stderr)
			}
			if got := e.lastAuth(); got != r.want {
				t.Fatalf("Authorization %q, want %q", got, r.want)
			}
		})
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestProfilePrecedence(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name, flag, env, used, want string
	}{
		{name: "--profile", flag: "a", env: "b", used: "c", want: "a"},
		{name: "ACME_PROFILE", env: "b", used: "c", want: "b"},
		{name: "profile use", used: "c", want: "c"},
		{name: "profiles.default", want: "default"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, genList(t, shopSDL, shopConfig))
			for _, p := range []string{"default", "a", "b", "c"} {
				e.saveLogin(p, e.fake.srv.URL, "", map[string]string{"region": "r-" + p})
			}
			if r.used != "" {
				if res := e.run("", "profile", "use", r.used); res.code != 0 {
					t.Fatalf("use: %s", res.stderr)
				}
			}
			if r.env != "" {
				e.vars["ACME_PROFILE"] = r.env
			}
			args := []string{"profile", "show"}
			if r.flag != "" {
				args = append(args, "--profile", r.flag)
			}
			res := e.run("", args...)
			var got map[string]string
			if err := json.Unmarshal([]byte(res.stdout), &got); err != nil || got["name"] != r.want || got["region"] != "r-"+r.want {
				t.Fatalf("profile show %q %s", res.stdout, res.stderr)
			}
		})
	}
}

func TestHostPrecedence(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name                       string
		flag, env, profile, config bool
		want                       string // which server: flag, env, profile, config, or "exit 2"
	}{
		{name: "--host", flag: true, env: true, profile: true, config: true, want: "flag"},
		{name: "ACME_HOST", env: true, profile: true, config: true, want: "env"},
		{name: "profile host", profile: true, config: true, want: "profile"},
		{name: "server.host", config: true, want: "config"},
		{name: "missing", want: "exit 2"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			servers := map[string]*fakeServer{}
			for _, k := range []string{"flag", "env", "profile", "config"} {
				servers[k] = newFake(t)
				servers[k].on("me", meJSON)
			}
			cfg := shopConfig
			if r.config {
				cfg = strings.Replace(cfg, `"server": {`, `"server": { "host": "`+servers["config"].srv.URL+`",`, 1)
			}
			e := newEnv(t, genList(t, shopSDL, cfg))
			delete(e.vars, "ACME_HOST")
			args := []string{"whoami"}
			if r.flag {
				args = append(args, "--host", servers["flag"].srv.URL)
			}
			if r.env {
				e.vars["ACME_HOST"] = servers["env"].srv.URL
			}
			if r.profile {
				e.saveLogin("default", servers["profile"].srv.URL, "", nil)
			}
			res := e.run("", args...)
			if r.want == "exit 2" {
				if res.code != commandspec.ExitUsage || !strings.Contains(res.stderr, "no host") {
					t.Fatalf("exit %d %s", res.code, res.stderr)
				}
				return
			}
			if res.code != 0 {
				t.Fatalf("exit %d %s", res.code, res.stderr)
			}
			for k, s := range servers {
				if n := len(s.requests()); (k == r.want) != (n == 1) {
					t.Fatalf("server %s got %d requests, want the %s server", k, n, r.want)
				}
			}
		})
	}
}

// valuesConfig gives the project value every source.
var valuesConfig = strings.NewReplacer(
	`"project": { "flag": "project", "short": "p", "projectFile": ".project" }`,
	`"project": { "flag": "project", "short": "p", "projectFile": ".project", "profile": "proj", "default": "from-default", "fallback": { "query": "query { me { name } }", "pick": ".me.name" } }`,
	`"region": { "set": "user" }`, `"region": { "set": "user" }, "proj": { "set": "user" }`,
).Replace(shopConfig)

func TestValuePrecedence(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name                                 string
		flag, env, file, profile, def, falls bool
		want                                 string
	}{
		{name: "flag", flag: true, env: true, file: true, profile: true, def: true, want: "from-flag"},
		{name: "env", env: true, file: true, profile: true, def: true, want: "from-env"},
		{name: "project file", file: true, profile: true, def: true, want: "from-file"},
		{name: "profile", profile: true, def: true, want: "from-profile"},
		{name: "default", def: true, want: "from-default"},
		{name: "fallback query", falls: true, want: "alice"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			cfg := valuesConfig
			if !r.def {
				cfg = strings.Replace(cfg, `"default": "from-default", `, "", 1)
			}
			if !r.falls {
				cfg = strings.Replace(cfg, `, "fallback": { "query": "query { me { name } }", "pick": ".me.name" }`, "", 1)
			}
			e := newEnv(t, genList(t, shopSDL, cfg))
			e.fake.on("me", meJSON)
			e.fake.on("exportEnvironment", `{"project":"p","environment":"dev","values":[]}`)
			fields := map[string]string{"workspaceId": "ws_7"}
			if r.profile {
				fields["proj"] = "from-profile"
			}
			e.saveLogin("default", e.fake.srv.URL, "tok_123", fields)
			if r.file {
				if err := os.WriteFile(filepath.Join(e.cwd, "acme.json"), []byte(`{"project":"from-file"}`), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if r.env {
				e.vars["ACME_PROJECT"] = "from-env"
			}
			args := []string{"export", "--format", "json"}
			if r.flag {
				args = append(args, "-p", "from-flag")
			}
			res := e.run("", args...)
			if res.code != 0 {
				t.Fatalf("exit %d %s", res.code, res.stderr)
			}
			reqs := e.fake.requests()
			if got := reqs[len(reqs)-1].Variables["project"]; got != r.want {
				t.Fatalf("project = %v, want %s", got, r.want)
			}
		})
	}
	// Nothing gives a required value: exit 2 naming every source tried.
	cfg := strings.Replace(strings.Replace(valuesConfig, `"default": "from-default", `, "", 1), `, "fallback": { "query": "query { me { name } }", "pick": ".me.name" }`, "", 1)
	e := newEnv(t, genList(t, shopSDL, cfg))
	e.saveLogin("default", e.fake.srv.URL, "tok_123", map[string]string{"workspaceId": "ws_7"})
	res := e.run("", "export")
	msg := res.errLine(t).Message
	if res.code != commandspec.ExitUsage || !strings.Contains(msg, "--project") || !strings.Contains(msg, "ACME_PROJECT") || !strings.Contains(msg, "acme.json") {
		t.Fatalf("missing value: exit %d %q", res.code, msg)
	}
}

func TestArgumentPrecedence(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("variables", `[]`)
	// An explicit --environment-id skips the resolver (flagOverride).
	r := e.run("", "var", "list", "--environment-id", "env_99")
	reqs := e.fake.requests()
	if r.code != 0 || len(reqs) != 1 || reqs[0].Variables["environmentId"] != "env_99" {
		t.Fatalf("override: exit %d, %d requests %v", r.code, len(reqs), reqs)
	}
	// The resolver runs once per process however many commands need it
	// (one run is one process; here two lookups for two runs).
	e.run("", "var", "list")
	e.run("", "var", "list")
	lookups := 0
	for _, q := range e.fake.requests() {
		if strings.Contains(q.Query, "project(") {
			lookups++
		}
	}
	if lookups != 2 {
		t.Fatalf("lookups = %d, want one per run", lookups)
	}
	// A config default is sent; a missing required argument is exit 2.
	e.fake.on("importEnv", `3`)
	envFile := filepath.Join(e.home, ".env")
	if err := os.WriteFile(envFile, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r = e.run("", "import", envFile)
	if reqs := e.fake.requests(); r.code != 0 || reqs[len(reqs)-1].Variables["apply"] != true {
		t.Fatalf("default: exit %d %s", r.code, r.stderr)
	}
	if r = e.run("", "import"); r.code != commandspec.ExitUsage {
		t.Fatalf("missing required: exit %d %s", r.code, r.stderr)
	}
}

func TestOutputPrecedence(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("exportEnvironment", `{"project":"shop-api","environment":"dev","values":[{"key":"A","value":"1 2"}]}`)
	rows := []struct {
		name string
		env  string
		args []string
		want string
	}{
		{name: "formatFlag", env: "yaml", args: []string{"--format", "docker"}, want: "A=1 2\n"},
		{name: "-o", env: "yaml", args: []string{"-o", "json"}, want: `{"project":"shop-api","environment":"dev","values":[{"key":"A","value":"1 2"}]}` + "\n"},
		{name: "ACME_OUTPUT", env: "docker", want: "A=1 2\n"},
		{name: "command default", want: "A='1 2'\n"},
	}
	for _, r := range rows {
		if r.env != "" {
			e.vars["ACME_OUTPUT"] = r.env
		} else {
			delete(e.vars, "ACME_OUTPUT")
		}
		res := e.run("", append([]string{"export"}, r.args...)...)
		if res.stdout != r.want {
			t.Fatalf("%s: got %q want %q (%s)", r.name, res.stdout, r.want, res.stderr)
		}
	}
}

func TestPromptPrecedence(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.fake.on("deleteVariable", `true`)
	rows := []struct {
		name string
		tty  bool
		flag bool
		env  bool
		want int
	}{
		{name: "--no-input on a terminal", tty: true, flag: true, want: commandspec.ExitConfirmationRequired},
		{name: "ACME_NO_INPUT on a terminal", tty: true, env: true, want: commandspec.ExitConfirmationRequired},
		{name: "stdin not a terminal", want: commandspec.ExitConfirmationRequired},
		{name: "terminal asks", tty: true, want: 0},
	}
	for _, r := range rows {
		e.tty = [3]bool{r.tty, r.tty, r.tty}
		delete(e.vars, "ACME_NO_INPUT")
		if r.env {
			e.vars["ACME_NO_INPUT"] = "1"
		}
		args := []string{"var", "delete", "K"}
		if r.flag {
			args = append(args, "--no-input")
		}
		if res := e.run("y\n", args...); res.code != r.want {
			t.Fatalf("%s: exit %d want %d (%s)", r.name, res.code, r.want, res.stderr)
		}
	}
}

func TestLoginPaste(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, shopSDL, shopConfig))
	e.fake.handlers["me"] = func(r gqlReq) (int, string, map[string]string) {
		if r.Header.Get("Authorization") != "Bearer tok_good" {
			return 200, `{"errors":[{"message":"bad token","extensions":{"code":"auth.invalid"}}]}`, nil
		}
		return 200, `{"data":{"me":` + meJSON + `}}`, nil
	}
	// A token the server rejects saves nothing (exit 3).
	r := e.run("tok_bad\n", "login", "--token-stdin")
	if r.code != commandspec.ExitUnauthenticated || !strings.Contains(r.errLine(t).Message, "nothing saved") || strings.Contains(r.stderr, "tok_bad") {
		t.Fatalf("bad token: exit %d %s", r.code, r.stderr)
	}
	if len(e.keyring.m) != 0 {
		t.Fatal("a rejected token was saved")
	}
	// A good one is saved with the verify answer's fields.
	r = e.run("tok_good\n", "login", "--token-stdin")
	if r.code != 0 {
		t.Fatalf("login: exit %d %s", r.code, r.stderr)
	}
	var out map[string]string
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out["workspaceId"] != "ws_7" || out["store"] != store.WhereKeychain || out["profile"] != "default" {
		t.Fatalf("login output %q", r.stdout)
	}
	// On a terminal the prompt reads the pasted token.
	e.tty = [3]bool{true, true, true}
	if r = e.run("tok_good\n", "login", "--profile", "work"); r.code != 0 || !strings.Contains(r.stdout, "Signed in to") {
		t.Fatalf("prompt login: exit %d %q %s", r.code, r.stdout, r.stderr)
	}
	e.tty = [3]bool{}
	r = e.run("", "profile", "show", "--profile", "work")
	if !strings.Contains(r.stdout, `"workspaceId":"ws_7"`) || strings.Contains(r.stdout, "tok_good") {
		t.Fatalf("profile show %q", r.stdout)
	}
	// logout forgets the token; whoami then sends none.
	if r = e.run("", "logout", "--profile", "work"); r.code != 0 {
		t.Fatalf("logout: %d %s", r.code, r.stderr)
	}
	if _, err := e.keyring.Get("acme", store.Account("work", e.fake.srv.URL)); err == nil {
		t.Fatal("logout left the token")
	}
	if r = e.run("", "whoami", "--profile", "work"); r.code != commandspec.ExitUnauthenticated {
		t.Fatalf("whoami after logout: %d %s", r.code, r.stderr)
	}
}

func TestDeviceLogin(t *testing.T) {
	t.Parallel()
	cfg := strings.Replace(shopConfig, `"login": {`, `"device": { "start": "/device/code", "poll": "/device/token", "scopes": ["read"] }, "login": { "mode": "device",`, 1)
	e := newEnv(t, genList(t, shopSDL, cfg))
	e.fake.on("me", meJSON)
	var polls atomic.Int32
	e.fake.paths["/device/code"] = func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("client_id") != "acme" || r.Form.Get("scope") != "read" {
			http.Error(w, `{"error":"invalid_client"}`, 400)
			return
		}
		_, _ = w.Write([]byte(`{"device_code":"dc_1","user_code":"WXYZ-1234","verification_uri":"https://example.com/device","verification_uri_complete":"https://example.com/device?code=WXYZ-1234","interval":1,"expires_in":600}`))
	}
	e.fake.paths["/device/token"] = func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != deviceGrantType || r.Form.Get("device_code") != "dc_1" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		switch polls.Add(1) {
		case 1:
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
		case 2:
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"slow_down"}`))
		default:
			_, _ = w.Write([]byte(`{"access_token":"tok_device","token_type":"Bearer"}`))
		}
	}
	r := e.run("", "login")
	if r.code != 0 {
		t.Fatalf("device login: exit %d %s", r.code, r.stderr)
	}
	// No terminal: the URL and code as one JSON line on stderr.
	var line map[string]any
	if err := json.Unmarshal([]byte(strings.SplitN(r.stderr, "\n", 2)[0]), &line); err != nil || line["user_code"] != "WXYZ-1234" {
		t.Fatalf("stderr %q", r.stderr)
	}
	if tok, _ := e.keyring.Get("acme", store.Account("default", e.fake.srv.URL)); tok != "tok_device" {
		t.Fatalf("saved %q", tok)
	}
	// slow_down adds five seconds to the interval.
	if len(e.sleeps) != 3 || e.sleeps[0].Seconds() != 1 || e.sleeps[2].Seconds() != 6 {
		t.Fatalf("sleeps %v", e.sleeps)
	}
	// A denied grant fails with exit 3.
	e.fake.paths["/device/token"] = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"access_denied","error_description":"the user said no"}`))
	}
	if r = e.run("", "login", "--profile", "other"); r.code != commandspec.ExitUnauthenticated || !strings.Contains(r.stderr, "access_denied: the user said no") {
		t.Fatalf("denied: exit %d %s", r.code, r.stderr)
	}
}

func TestLegacyImport(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, shopSDL, shopConfig))
	e.fake.on("me", meJSON)
	if err := os.MkdirAll(e.cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(e.cfgDir, "config.json")
	if err := os.WriteFile(old, []byte(`{"token":"tok_legacy","host":"`+e.fake.srv.URL+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := e.run("", "whoami")
	if r.code != 0 || !strings.Contains(r.stderr, "imported the saved login from "+old) || e.lastAuth() != "Bearer tok_legacy" {
		t.Fatalf("import: exit %d %s", r.code, r.stderr)
	}
	// Once: the next run uses the store and says nothing; the old file stays.
	if r = e.run("", "whoami"); r.code != 0 || strings.Contains(r.stderr, "imported") || e.lastAuth() != "Bearer tok_legacy" {
		t.Fatalf("second run: %d %q", r.code, r.stderr)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("the old file was removed")
	}
	// The old file must be private too.
	e2 := newEnv(t, genList(t, shopSDL, shopConfig))
	_ = os.MkdirAll(e2.cfgDir, 0o700)
	wide := filepath.Join(e2.cfgDir, "config.json")
	_ = os.WriteFile(wide, []byte(`{"token":"tok_legacy"}`), 0o644)
	if r = e2.run("", "whoami"); r.code != commandspec.ExitUnauthenticated || !strings.Contains(r.stderr, "chmod 600 "+wide) {
		t.Fatalf("wide legacy file: %d %s", r.code, r.stderr)
	}
}

func TestProfileCommands(t *testing.T) {
	t.Parallel()
	e := newEnv(t, genList(t, shopSDL, shopConfig))
	e.saveLogin("default", e.fake.srv.URL, "tok_a", nil)
	e.saveLogin("work", "https://api.example.com", "tok_b", nil)
	r := e.run("", "profile", "list")
	want := `[{"name":"default","host":"` + e.fake.srv.URL + `","current":true},{"name":"work","host":"https://api.example.com","current":false}]` + "\n"
	if r.stdout != want {
		t.Fatalf("list %q", r.stdout)
	}
	if r = e.run("", "profile", "set", "work", "region", "eu"); r.code != 0 {
		t.Fatalf("set: %s", r.stderr)
	}
	for _, bad := range [][]string{{"work", "token", "x"}, {"work", "workspaceId", "ws_1"}, {"work", "nope", "x"}} {
		if r = e.run("", append([]string{"profile", "set"}, bad...)...); r.code != commandspec.ExitUsage {
			t.Fatalf("set %v: exit %d", bad, r.code)
		}
	}
	if r = e.run("", "profile", "delete", "work"); r.code != commandspec.ExitConfirmationRequired {
		t.Fatalf("delete without --yes: %d", r.code)
	}
	if r = e.run("", "profile", "delete", "work", "--yes"); r.code != 0 {
		t.Fatalf("delete: %d %s", r.code, r.stderr)
	}
	if _, err := e.keyring.Get("acme", store.Account("work", "https://api.example.com")); err == nil {
		t.Fatal("delete left the token")
	}
	if r = e.run("", "profile", "show", "work"); r.code != commandspec.ExitNotFound {
		t.Fatalf("show deleted: %d", r.code)
	}
}

func TestBareHostGetsHTTPS(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	e.vars["ACME_HOST"] = " api.example.com/ "
	r := e.run("", "var", "list", "--environment-id", "env_1", "--dry-run")
	var got struct{ URL string }
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got.URL != "https://api.example.com/graphql" {
		t.Fatalf("exit %d url %q err %s", r.code, got.URL, r.stderr)
	}
}

func TestFormatShort(t *testing.T) {
	t.Parallel()
	cfg := strings.Replace(shopConfig, `"formatFlag": "format",`, `"formatFlag": "format", "formatShort": "f",`, 1)
	e := newEnv(t, genList(t, shopSDL, cfg))
	e.login("tok_123", map[string]string{"workspaceId": "ws_7"})
	e.fake.on("exportEnvironment", `{"project":"p","environment":"dev","values":[{"key":"A","value":"1"}]}`)
	if r := e.run("", "export", "-p", "p", "-f", "docker"); r.stdout != "A=1\n" {
		t.Fatalf("-f docker: %q %s", r.stdout, r.stderr)
	}
	bad := strings.Replace(shopConfig, `"formatFlag": "format",`, `"formatShort": "f",`, 1)
	c, err := commandspec.ParseConfig([]byte(bad))
	if err == nil {
		commandspec.Fill(c)
		err = commandspec.Validate(c)
	}
	if err == nil || !strings.Contains(err.Error(), "formatShort needs output.formatFlag") {
		t.Fatalf("formatShort without formatFlag: %v", err)
	}
}

func TestCommandFormatDefinitions(t *testing.T) {
	t.Parallel()
	cfg := strings.Replace(shopConfig, `"formats": ["env", "docker", "json", "yaml", "table"], "from": ".values" }`,
		`"formats": ["env", "docker", "json", "yaml", "table"], "from": ".values", "define": { "json": { "kind": "keyvalue", "from": ".values", "key": "key", "value": "value", "style": "json" } } }`, 1)
	e := newEnv(t, genList(t, shopSDL, cfg))
	e.login("tok_123", map[string]string{"workspaceId": "ws_7"})
	e.fake.on("exportEnvironment", `{"project":"p","environment":"dev","values":[{"key":"A","value":"1"}]}`)
	e.fake.on("me", `{"id":"u_1","name":"alice","workspaceId":"ws_7"}`)
	// The command's own json wins for it ...
	if r := e.run("", "export", "-p", "p", "--format", "json"); r.stdout != `{"A":"1"}`+"\n" {
		t.Fatalf("defined json: %q %s", r.stdout, r.stderr)
	}
	// ... and every other command keeps the built-in json.
	if r := e.run("", "whoami", "-o", "json"); !strings.HasPrefix(r.stdout, `{"id":"u_1"`) {
		t.Fatalf("built-in json elsewhere: %q %s", r.stdout, r.stderr)
	}
	// A global format may not take a built-in's name.
	bad := strings.Replace(shopConfig, `"emails": {`, `"json": { "kind": "lines", "path": ".id" }, "emails": {`, 1)
	c, err := commandspec.ParseConfig([]byte(bad))
	if err == nil {
		commandspec.Fill(c)
		err = commandspec.Validate(c)
	}
	if err == nil || !strings.Contains(err.Error(), "output.formats.json would replace the built-in json format") {
		t.Fatalf("global json: %v", err)
	}
}

func TestCobraRefusalsAreUsage(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	for _, args := range [][]string{{"no-such-command"}, {"login", "tok_in_argv"}, {"order", "get"}, {"order", "get", "a", "b"}, {"var", "nope"}} {
		r := e.run("", args...)
		if r.code != commandspec.ExitUsage || r.errLine(t).Code != CodeUsage || strings.Contains(r.stderr, "tok_in_argv") || strings.Contains(r.stderr, "no-such-command") {
			t.Fatalf("%v: exit %d %s", args, r.code, r.stderr)
		}
	}
}

func TestNonGraphQLErrorBodies(t *testing.T) {
	t.Parallel()
	e := shopEnv(t)
	rows := []struct {
		status        int
		body          string
		exit          int
		code, message string
	}{
		{401, `{"error":{"code":"auth.key_expired","message":"This key expired."}}`, 3, "auth.key_expired", "This key expired."},
		{403, `{"error":"no access to this workspace"}`, 4, "forbidden", "no access to this workspace"},
		{404, `{"code":"record.not_found","message":"gone"}`, 5, "record.not_found", "gone"},
		{502, `<html>bad gateway</html>`, 8, "unavailable", "the server answered HTTP 502"},
	}
	for _, row := range rows {
		e.fake.handlers["order"] = func(gqlReq) (int, string, map[string]string) { return row.status, row.body, nil }
		r := e.run("", "order", "get", "o_1")
		got := r.errLine(t)
		if r.code != row.exit || got.Code != row.code || got.Message != row.message {
			t.Fatalf("%d %s: exit %d %+v", row.status, row.body, r.code, got)
		}
	}
}
