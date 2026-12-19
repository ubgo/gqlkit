package commands

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/store"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"golang.org/x/term"
)

// Where a token came from, for notes and whoami.
const (
	fromStdin   = "stdin"
	fromEnv     = "env"
	fromProfile = "profile"
	fromSaved   = "saved"
	fromLegacy  = "legacy"
)

// hostField is the profile field that holds the host.
const hostField = "host"

// resolveProfile picks the profile: --profile, <PREFIX>_PROFILE, the one
// `profile use` set, then profiles.default. explicit is true for the
// first two.
func (inv *invocation) resolveProfile() (name string, explicit bool, err error) {
	if inv.profileName != "" {
		return inv.profileName, inv.profileSet, nil
	}
	switch {
	case inv.g.profile != "":
		inv.profileName, inv.profileSet = inv.g.profile, true
	case inv.app.getenv(inv.list.Profiles.Env) != "":
		inv.profileName, inv.profileSet = inv.app.getenv(inv.list.Profiles.Env), true
	default:
		p, err := inv.app.store().LoadProfiles()
		if err != nil {
			return "", false, unsafeToError(err)
		}
		inv.profileName = inv.list.Profiles.Default
		if p.Current != "" {
			inv.profileName = p.Current
		}
	}
	return inv.profileName, inv.profileSet, nil
}

// profileFields is the current profile's saved fields (never the token).
func (inv *invocation) profileFields() (map[string]string, error) {
	name, _, err := inv.resolveProfile()
	if err != nil {
		return nil, err
	}
	p, err := inv.app.store().LoadProfiles()
	if err != nil {
		return nil, unsafeToError(err)
	}
	if f := p.Profiles[name]; f != nil {
		return f, nil
	}
	return map[string]string{}, nil
}

// resolveHost: --host, <PREFIX>_HOST, the profile's host, server.host.
func (inv *invocation) resolveHost() (string, error) {
	if inv.host != "" {
		return inv.host, nil
	}
	if inv.g.host != "" {
		inv.host = inv.g.host
	} else if h := inv.app.getenv(inv.app.prefixed(commandspec.EnvHost)); h != "" {
		inv.host = h
	} else {
		f, err := inv.profileFields()
		if err != nil {
			return "", err
		}
		inv.host = f[hostField]
	}
	if inv.host == "" {
		inv.host = inv.list.Server.Host
	}
	if inv.host == "" {
		if err := inv.legacyImport(); err != nil {
			return "", err
		}
	}
	if inv.host == "" {
		return "", usage("no host: pass --host, set %s, or run `%s login`", inv.app.prefixed(commandspec.EnvHost), inv.list.App.Name)
	}
	inv.host = normalizeHost(inv.host)
	return inv.host, nil
}

// normalizeHost trims spaces and a trailing slash and gives a bare name
// (api.example.com) https://, so a host saved or set without a scheme works.
func normalizeHost(h string) string {
	h = strings.TrimRight(strings.TrimSpace(h), "/")
	if h != "" && !strings.Contains(h, "://") {
		h = "https://" + h
	}
	return h
}

// sourceOn reports whether a token source is turned on.
func (inv *invocation) sourceOn(s string) bool { return slices.Contains(inv.list.Auth.Sources, s) }

// resolveToken walks the token sources in their fixed order: stdin, env,
// the named profile's login, the default profile's login, the legacy
// import. No token is not an error here; the server answers 401.
func (inv *invocation) resolveToken() (string, error) {
	if inv.tokenDone {
		return inv.token, nil
	}
	inv.tokenDone = true
	if inv.g.tokenStdin && inv.sourceOn(commandspec.SourceStdin) {
		tok, err := inv.readStdinLine(commandspec.FlagTokenStdin)
		if err != nil {
			return "", err
		}
		if tok == "" {
			return "", &Error{Code: CodeUnauthenticated, Message: "--token-stdin read an empty token", Exit: commandspec.ExitUnauthenticated}
		}
		inv.token, inv.tokenFrom = tok, fromStdin
		return tok, nil
	}
	if inv.sourceOn(commandspec.SourceEnv) {
		if tok := inv.app.getenv(inv.list.Auth.Env); tok != "" {
			if inv.g.profile != "" {
				fmt.Fprintf(inv.app.errOut, "using %s; --profile ignored\n", inv.list.Auth.Env)
			}
			inv.token, inv.tokenFrom = tok, fromEnv
			return tok, nil
		}
	}
	profile, explicit, err := inv.resolveProfile()
	if err != nil {
		return "", err
	}
	if (explicit && inv.sourceOn(commandspec.SourceProfile)) || (!explicit && inv.sourceOn(commandspec.SourceSaved)) {
		host, err := inv.resolveHost()
		if err != nil {
			return "", err
		}
		tok, _, err := inv.app.store().GetToken(profile, host)
		switch {
		case err == nil:
			inv.token, inv.tokenFrom = tok, fromSaved
			if explicit {
				inv.tokenFrom = fromProfile
			}
			return tok, nil
		case !errors.Is(err, store.ErrNotFound):
			return "", unsafeToError(err)
		case explicit:
			return "", &Error{Code: CodeUnauthenticated, Message: fmt.Sprintf("profile %q has no saved login on %s; run `%s login --profile %s`", profile, host, inv.list.App.Name, profile), Exit: commandspec.ExitUnauthenticated}
		}
		if inv.token != "" { // the legacy import, run by resolveHost
			return inv.token, nil
		}
		if err := inv.legacyImport(); err != nil {
			return "", err
		}
		return inv.token, nil
	}
	return "", nil
}

// unsafeToError turns a refused credentials file into exit 3.
func unsafeToError(err error) error {
	var ue *store.UnsafeError
	if errors.As(err, &ue) {
		return &Error{Code: CodeUnauthenticated, Message: ue.Error(), Exit: commandspec.ExitUnauthenticated}
	}
	return err
}

// legacyImport reads an older app's saved login once (auth.legacy), saves
// it in the store for the default profile, and leaves the old file in
// place with a note.
func (inv *invocation) legacyImport() error {
	leg := inv.list.Auth.Legacy
	if leg == nil || !inv.sourceOn(commandspec.SourceSaved) {
		return nil
	}
	path := expandHome(strings.ReplaceAll(leg.File, "{configDir}", inv.app.dir()), inv.app.getenv("HOME"))
	var doc map[string]any
	if err := store.ReadJSON(path, &doc); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return unsafeToError(err)
	}
	tokV, ok, _ := jqx.One(leg.Token, doc, nil)
	tok, _ := tokV.(string)
	if !ok || tok == "" {
		return nil
	}
	host := inv.host
	if leg.Host != "" {
		if h, ok, _ := jqx.One(leg.Host, doc, nil); ok {
			if hs, _ := h.(string); hs != "" && host == "" {
				host = strings.TrimRight(hs, "/")
			}
		}
	}
	if host == "" {
		host = inv.list.Server.Host
	}
	if host == "" {
		return nil
	}
	profile, _, err := inv.resolveProfile()
	if err != nil {
		return err
	}
	st := inv.app.store()
	if _, _, err := st.GetToken(profile, host); err == nil {
		return nil // already imported
	}
	where, err := st.SetToken(profile, host, tok)
	if err != nil {
		return err
	}
	if err := inv.saveProfile(profile, map[string]string{hostField: host}); err != nil {
		return err
	}
	fmt.Fprintf(inv.app.errOut, "imported the saved login from %s into the %s (profile %s); the old file is left in place, remove it when you no longer need it\n", path, where, profile)
	inv.host, inv.token, inv.tokenFrom, inv.tokenDone = host, tok, fromLegacy, true
	return nil
}

// saveProfile merges fields into a profile.
func (inv *invocation) saveProfile(name string, fields map[string]string) error {
	st := inv.app.store()
	p, err := st.LoadProfiles()
	if err != nil {
		return unsafeToError(err)
	}
	cur := p.Profiles[name]
	if cur == nil {
		cur = map[string]string{}
	}
	for k, v := range fields {
		cur[k] = v
	}
	p.Profiles[name] = cur
	return st.SaveProfiles(p)
}

// noInput reports whether prompting is off: --no-input, <PREFIX>_NO_INPUT,
// or stdin not a terminal.
func (inv *invocation) noInput() bool {
	return inv.g.noInput || inv.app.getenv(inv.app.prefixed(commandspec.EnvNoInput)) == "1" || !inv.app.stdinTTY()
}

// readStdinLine reads the first line of stdin, trimmed. Only one flag may
// read stdin per run.
func (inv *invocation) readStdinLine(flag string) (string, error) {
	s, err := inv.readStdin(flag)
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(line), nil
}

// readStdin reads all of stdin for one flag.
func (inv *invocation) readStdin(flag string) (string, error) {
	if inv.stdinTaken != "" && inv.stdinTaken != flag {
		return "", usage("--%s and --%s both read stdin; pass one of them another way", inv.stdinTaken, flag)
	}
	inv.stdinTaken = flag
	b, err := io.ReadAll(inv.app.in)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// readSecretPrompt asks for a secret without echo on a terminal; without a
// terminal it fails naming the flag to use.
func (inv *invocation) readSecretPrompt(prompt, stdinFlag string) (string, error) {
	if inv.noInput() {
		return "", usage("%s needs input; pass it with --%s (no prompt without a terminal)", strings.TrimSuffix(prompt, ":"), stdinFlag)
	}
	fmt.Fprint(inv.app.errOut, prompt+" ")
	if f, ok := inv.app.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(inv.app.errOut)
		return strings.TrimSpace(string(b)), err
	}
	line, err := bufio.NewReader(inv.app.in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// promptLine asks for one line of plain input on a terminal.
func (inv *invocation) promptLine(prompt string) (string, error) {
	fmt.Fprint(inv.app.errOut, prompt+" ")
	line, err := bufio.NewReader(inv.app.in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}
