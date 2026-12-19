package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/store"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// addBuiltins mounts the built-in commands app.builtins lists.
func (inv *invocation) addBuiltins(root *cobra.Command) {
	l := inv.list
	on := func(b string) bool { return slices.Contains(l.App.Builtins, b) }
	if on(commandspec.BuiltinLogin) && l.Auth.Login.Mode != commandspec.LoginNone && len(l.Auth.Sources) > 0 {
		root.AddCommand(&cobra.Command{
			Use:   "login",
			Short: "Sign in and save the login in the keychain (or a 0600 file)",
			Args:  cobra.NoArgs,
			RunE:  func(cc *cobra.Command, _ []string) error { return inv.login() },
		})
	}
	if on(commandspec.BuiltinLogout) && len(l.Auth.Sources) > 0 {
		root.AddCommand(&cobra.Command{
			Use:   "logout",
			Short: "Forget the saved login of the profile",
			Args:  cobra.NoArgs,
			RunE:  func(cc *cobra.Command, _ []string) error { return inv.logout() },
		})
	}
	if on(commandspec.BuiltinWhoami) && l.Auth.Whoami != nil {
		root.AddCommand(&cobra.Command{
			Use:   "whoami",
			Short: "Show who the token belongs to",
			Args:  cobra.NoArgs,
			RunE:  func(cc *cobra.Command, _ []string) error { return inv.whoami() },
		})
	}
	if on(commandspec.BuiltinProfile) {
		root.AddCommand(inv.profileCommand())
	}
	if on(commandspec.BuiltinDescribe) && commandspec.IsTrue(l.Agents.Describe) {
		root.AddCommand(inv.describeCommand(), inv.commandsAlias())
	}
	if on(commandspec.BuiltinVersion) {
		root.AddCommand(&cobra.Command{
			Use:   "version",
			Short: "Print the version",
			Args:  cobra.NoArgs,
			RunE: func(cc *cobra.Command, _ []string) error {
				_, err := fmt.Fprintln(inv.app.out, l.App.Name, inv.app.version)
				return err
			},
		})
	}
	if on(commandspec.BuiltinAPI) && commandspec.IsTrue(l.Agents.RawAPI) {
		root.AddCommand(inv.apiCommand())
	}
}

// login signs in: paste (stdin or a hidden prompt) or device flow, checks
// the token with auth.login.verify, then saves it and the profile fields.
func (inv *invocation) login() error {
	l := inv.list
	profile, _, err := inv.resolveProfile()
	if err != nil {
		return err
	}
	host, err := inv.loginHost()
	if err != nil {
		return err
	}
	var tok string
	switch l.Auth.Login.Mode {
	case commandspec.LoginDevice:
		if tok, err = inv.deviceLogin(); err != nil {
			return err
		}
	default:
		if inv.g.tokenStdin {
			tok, err = inv.readStdinLine(commandspec.FlagTokenStdin)
		} else {
			tok, err = inv.readSecretPrompt("token", "Paste your token (input hidden):", commandspec.FlagTokenStdin)
		}
		if err != nil {
			return err
		}
		if tok == "" {
			return &Error{Code: CodeUnauthenticated, Message: "no token given", Exit: commandspec.ExitUnauthenticated}
		}
	}
	fields := map[string]string{hostField: host}
	if v := l.Auth.Login.Verify; v != nil {
		ans, err := inv.send(&call{command: "login", field: v.Operation, kind: v.Kind, doc: v.Document, token: tok})
		if err != nil {
			var e *Error
			if errors.As(err, &e) {
				e.Message = "the token was not accepted, nothing saved: " + e.Message
				if e.Exit == commandspec.ExitAPIError {
					e.Exit = commandspec.ExitUnauthenticated
				}
			}
			return err
		}
		var data map[string]any
		if err := json.Unmarshal(ans.data, &data); err != nil {
			return err
		}
		root := data[v.Operation]
		if root == nil {
			return &Error{Code: CodeUnauthenticated, Message: "the token was not accepted, nothing saved", Exit: commandspec.ExitUnauthenticated}
		}
		for field, path := range l.Auth.Login.Save {
			if x, ok, _ := jqx.One(path, root, nil); ok {
				fields[field] = scalarString(x)
			}
		}
	}
	where, err := inv.app.store().SetToken(profile, host, tok)
	if err != nil {
		return err
	}
	if err := inv.saveProfile(profile, fields); err != nil {
		return err
	}
	res := &output.Object{Values: map[string]any{}}
	res.Set("profile", profile)
	res.Set("host", host)
	for _, k := range sortedKeys(fields) {
		if k != hostField {
			res.Set(k, fields[k])
		}
	}
	res.Set("store", where)
	f, err := inv.formatFor(nil, false)
	if err != nil {
		return err
	}
	if f.def.Kind == commandspec.FormatTable || (inv.app.stdoutTTY() && inv.g.output == "" && !inv.g.json) {
		_, err := fmt.Fprintf(inv.app.out, "Signed in to %s (profile %s). Saved in the %s.\n", host, profile, where)
		return err
	}
	return inv.write(nil, res, f)
}

// loginHost is the host to sign in to: --host, env, the profile's,
// server.host, else a prompt on a terminal.
func (inv *invocation) loginHost() (string, error) {
	h, err := inv.resolveHost()
	if err == nil {
		return h, nil
	}
	if !commandspec.IsTrue(inv.list.Auth.Login.HostPrompt) || inv.noInput() {
		return "", err
	}
	s, perr := inv.promptLine("Host (https://...):")
	if perr != nil || s == "" {
		return "", err
	}
	inv.host = normalizeHost(s)
	if _, err := inv.endpoint(); err != nil {
		return "", err
	}
	return inv.host, nil
}

// deviceAnswer is the device authorization answer (RFC 8628 section 3.2).
type deviceAnswer struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	Interval                int    `json:"interval"`
	ExpiresIn               int    `json:"expires_in"`
}

// tokenAnswer is the token endpoint's answer (RFC 8628 section 3.5).
type tokenAnswer struct {
	AccessToken string `json:"access_token"`
	Error       string `json:"error"`
	Description string `json:"error_description"`
}

// Device flow error codes (RFC 8628 section 3.5).
const (
	deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"
	errPending      = "authorization_pending"
	errSlowDown     = "slow_down"
)

// deviceLogin runs the OAuth 2.0 device authorization grant. On a terminal
// it prints a line and opens the browser; without one it prints the URL
// and code as one JSON line on stderr, then polls.
func (inv *invocation) deviceLogin() (string, error) {
	d := inv.list.Auth.Device
	host, err := inv.resolveHost()
	if err != nil {
		return "", err
	}
	form := url.Values{"client_id": {d.ClientID}}
	if len(d.Scopes) > 0 {
		form.Set("scope", strings.Join(d.Scopes, " "))
	}
	var da deviceAnswer
	if err := inv.postForm(host+d.Start, form, &da); err != nil {
		return "", err
	}
	if da.DeviceCode == "" || da.VerificationURI == "" {
		return "", &Error{Code: CodeUnauthenticated, Message: "the device authorization answer has no device_code or verification_uri", Exit: commandspec.ExitUnauthenticated}
	}
	open := da.VerificationURIComplete
	if open == "" {
		open = da.VerificationURI
	}
	if inv.app.stderrTTY() && !inv.noInput() {
		opened := ""
		if commandspec.IsTrue(d.OpenBrowser) && inv.app.openURL(open) == nil {
			opened = " (opened in your browser)"
		}
		fmt.Fprintf(inv.app.errOut, "Open %s and enter %s%s.\n", da.VerificationURI, da.UserCode, opened)
	} else {
		_ = output.WriteJSONLine(inv.app.errOut, map[string]any{"verification_uri": da.VerificationURI, "verification_uri_complete": da.VerificationURIComplete, "user_code": da.UserCode, "expires_in": da.ExpiresIn})
	}
	interval := time.Duration(da.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	deadline := inv.app.now().Add(time.Duration(da.ExpiresIn) * time.Second)
	if da.ExpiresIn <= 0 {
		deadline = inv.app.now().Add(15 * time.Minute)
	}
	for inv.app.now().Before(deadline) {
		if err := inv.app.sleep(inv.ctx, interval); err != nil {
			return "", err
		}
		var ta tokenAnswer
		poll := url.Values{"grant_type": {deviceGrantType}, "device_code": {da.DeviceCode}, "client_id": {d.ClientID}}
		if err := inv.postForm(host+d.Poll, poll, &ta); err != nil {
			var e *Error
			if !errors.As(err, &e) || ta.Error == "" {
				return "", err
			}
		}
		switch {
		case ta.AccessToken != "":
			return ta.AccessToken, nil
		case ta.Error == errPending:
		case ta.Error == errSlowDown:
			interval += 5 * time.Second
		default:
			msg := ta.Error
			if ta.Description != "" {
				msg += ": " + ta.Description
			}
			return "", &Error{Code: CodeUnauthenticated, Message: "device login failed: " + msg, Exit: commandspec.ExitUnauthenticated}
		}
	}
	return "", &Error{Code: CodeUnauthenticated, Message: "device login expired; run login again", Exit: commandspec.ExitUnauthenticated}
}

// postForm posts a form and decodes a JSON answer (also on 4xx, where the
// device flow puts its error codes).
func (inv *invocation) postForm(u string, form url.Values, out any) error {
	if _, err := url.Parse(u); err != nil {
		return usage("bad URL %s", u)
	}
	req, err := http.NewRequestWithContext(inv.ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := inv.app.client().Do(req)
	if err != nil {
		return &Error{Code: CodeUnavailable, Message: "the server could not be reached", Exit: commandspec.ExitUnavailable}
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return &Error{Code: CodeUnauthenticated, Message: fmt.Sprintf("%s answered HTTP %d without JSON", u, resp.StatusCode), Exit: commandspec.ExitUnauthenticated}
	}
	if resp.StatusCode >= 300 {
		return &Error{Code: CodeUnauthenticated, Message: fmt.Sprintf("%s answered HTTP %d", u, resp.StatusCode), Exit: commandspec.ExitUnauthenticated}
	}
	return nil
}

// logout runs auth.logout.revoke (if set) and forgets the saved login.
func (inv *invocation) logout() error {
	profile, _, err := inv.resolveProfile()
	if err != nil {
		return err
	}
	host, err := inv.resolveHost()
	if err != nil {
		return err
	}
	if r := inv.list.Auth.Logout.Revoke; r != nil {
		if _, err := inv.send(&call{command: "logout", field: r.Operation, kind: r.Kind, doc: r.Document}); err != nil {
			return err
		}
	}
	if err := inv.app.store().DeleteToken(profile, host); err != nil {
		return unsafeToError(err)
	}
	fmt.Fprintf(inv.app.errOut, "Signed out of %s (profile %s).\n", host, profile)
	return nil
}

// whoami runs auth.whoami and prints the answer.
func (inv *invocation) whoami() error {
	w := inv.list.Auth.Whoami
	cl := &call{command: "whoami", field: w.Operation, kind: w.Kind, doc: w.Document}
	if inv.g.dryRun {
		return inv.printDryRun(&commandspec.Command{Field: w.Operation}, cl)
	}
	ans, err := inv.send(cl)
	if err != nil {
		return err
	}
	data, err := inv.unwrap(cl, ans)
	if err != nil {
		return err
	}
	return inv.print(inv.list.Command(commandByField(inv.list, w.Operation)), data, false)
}

func commandByField(l *commandspec.List, field string) string {
	for _, c := range l.Commands {
		if c.Field == field {
			return c.Name
		}
	}
	return ""
}

// profileCommand is `profile list|show|use|set|delete`.
func (inv *invocation) profileCommand() *cobra.Command {
	p := &cobra.Command{Use: "profile", Short: "List, show, choose and edit saved profiles", Args: cobra.NoArgs}
	st := func() *store.Store { return inv.app.store() }
	p.AddCommand(&cobra.Command{
		Use: "list", Short: "List profiles", Args: cobra.NoArgs,
		RunE: func(cc *cobra.Command, _ []string) error {
			ps, err := st().LoadProfiles()
			if err != nil {
				return unsafeToError(err)
			}
			cur, _, _ := inv.resolveProfile()
			var rows []any
			for _, name := range sortedKeys(ps.Profiles) {
				o := &output.Object{Values: map[string]any{}}
				o.Set("name", name)
				o.Set("host", ps.Profiles[name][hostField])
				o.Set("current", name == cur)
				rows = append(rows, o)
			}
			if rows == nil {
				rows = []any{}
			}
			return inv.print(nil, rows, true)
		},
	})
	p.AddCommand(&cobra.Command{
		Use: "show [NAME]", Short: "Show a profile's fields (never the token)", Args: cobra.MaximumNArgs(1),
		RunE: func(cc *cobra.Command, args []string) error {
			name, _, err := inv.resolveProfile()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				name = args[0]
			}
			ps, err := st().LoadProfiles()
			if err != nil {
				return unsafeToError(err)
			}
			f, ok := ps.Profiles[name]
			if !ok {
				return &Error{Code: CodeNotFound, Message: fmt.Sprintf("no profile %q", name), Exit: commandspec.ExitNotFound}
			}
			o := &output.Object{Values: map[string]any{}}
			o.Set("name", name)
			for _, k := range sortedKeys(f) {
				o.Set(k, f[k])
			}
			return inv.print(nil, o, false)
		},
	})
	p.AddCommand(&cobra.Command{
		Use: "use NAME", Short: "Make a profile the default", Args: cobra.ExactArgs(1),
		RunE: func(cc *cobra.Command, args []string) error {
			ps, err := st().LoadProfiles()
			if err != nil {
				return unsafeToError(err)
			}
			ps.Current = args[0]
			if ps.Profiles[args[0]] == nil {
				ps.Profiles[args[0]] = map[string]string{}
			}
			return st().SaveProfiles(ps)
		},
	})
	p.AddCommand(&cobra.Command{
		Use: "set NAME FIELD VALUE", Short: "Set a profile field (host or a field the app allows)", Args: cobra.ExactArgs(3),
		RunE: func(cc *cobra.Command, args []string) error {
			name, field, value := args[0], args[1], args[2]
			lower := strings.ToLower(field)
			if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") {
				return usage("profile set never stores a token; use `%s login`", inv.list.App.Name)
			}
			if field != hostField {
				pf := inv.list.Profiles.Fields[field]
				if pf == nil {
					return usage("%q is not a profile field; fields: host, %s", field, strings.Join(sortedKeys(inv.list.Profiles.Fields), ", "))
				}
				if pf.Set == commandspec.FieldSetLogin {
					return usage("%q is written by login only", field)
				}
			}
			return inv.saveProfile(name, map[string]string{field: value})
		},
	})
	del := &cobra.Command{
		Use: "delete NAME", Short: "Delete a profile and its saved login", Args: cobra.ExactArgs(1),
		RunE: func(cc *cobra.Command, args []string) error {
			name := args[0]
			ps, err := st().LoadProfiles()
			if err != nil {
				return unsafeToError(err)
			}
			f, ok := ps.Profiles[name]
			if !ok {
				return &Error{Code: CodeNotFound, Message: fmt.Sprintf("no profile %q", name), Exit: commandspec.ExitNotFound}
			}
			if err := inv.askYes(fmt.Sprintf("Delete profile %s and its saved login?", name), "profile delete removes data; pass --yes to run it without a terminal."); err != nil {
				return err
			}
			if h := f[hostField]; h != "" {
				if err := st().DeleteToken(name, h); err != nil {
					return unsafeToError(err)
				}
			}
			delete(ps.Profiles, name)
			if ps.Current == name {
				ps.Current = ""
			}
			return st().SaveProfiles(ps)
		},
	}
	p.AddCommand(del)
	return p
}

// apiCommand is `api graphql`: a raw call with the app's auth and errors.
func (inv *invocation) apiCommand() *cobra.Command {
	api := &cobra.Command{Use: "api", Short: "Raw API calls for what the commands do not cover", Args: cobra.NoArgs}
	var query, file string
	var rawVars []string
	g := &cobra.Command{
		Use:   "graphql",
		Short: "Send a GraphQL document; prints the data object",
		Args:  cobra.NoArgs,
		Example: "  " + inv.list.App.Name + " api graphql --query 'query { __typename }'\n" +
			"  " + inv.list.App.Name + " api graphql --file op.graphql --var id=42",
		RunE: func(cc *cobra.Command, _ []string) error {
			doc := query
			if file != "" {
				var b []byte
				var err error
				if file == "-" {
					s, rerr := inv.readStdin("file")
					b, err = []byte(s), rerr
				} else {
					b, err = os.ReadFile(file)
				}
				if err != nil {
					return usage("--file: cannot read %s", file)
				}
				doc = string(b)
			}
			if strings.TrimSpace(doc) == "" {
				return usage("api graphql needs --query or --file")
			}
			vars := map[string]any{}
			for _, kv := range rawVars {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return usage("--var takes NAME=VALUE (a JSON value, or text)")
				}
				var x any
				if json.Unmarshal([]byte(v), &x) != nil {
					x = v
				}
				vars[k] = x
			}
			cl := &call{command: "api graphql", kind: kindOfDoc(strings.TrimSpace(doc)), doc: doc, vars: vars}
			if inv.g.dryRun {
				return inv.printDryRun(&commandspec.Command{}, cl)
			}
			ans, err := inv.send(cl)
			var partial *Error
			if err != nil {
				e, ok := err.(*Error)
				if !ok || e.Exit != commandspec.ExitPartial || ans == nil {
					return err
				}
				partial = e
			}
			data, err := inv.unwrap(cl, ans)
			if err != nil {
				return err
			}
			if err := inv.print(nil, data, false); err != nil {
				return err
			}
			if partial != nil {
				return partial
			}
			return nil
		},
	}
	g.Flags().StringVar(&query, "query", "", "GraphQL document")
	g.Flags().StringVar(&file, "file", "", "file holding the document, or - for stdin")
	g.Flags().StringArrayVar(&rawVars, "var", nil, "variable NAME=VALUE (repeatable)")
	api.AddCommand(g)
	return api
}
