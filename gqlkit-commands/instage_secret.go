package commands

import "strings"

// admitReadSecret is Ctx.ReadSecret's way in: the secret from stdin when
// its stdin flag is set, else from the no-echo prompt, where an empty
// answer ends the run (emptyAnswer). Either way the run knows the value
// as secret.
func (inv *invocation) admitReadSecret(prompt, stdinFlag string, fromStdin bool) (string, error) {
	if fromStdin {
		s, err := inv.readStdin(codeName("--"+stdinFlag), inv.app.limits.text)
		inv.seen.secret(s)
		return trimNewline(s), err
	}
	what := codeName(strings.TrimSuffix(strings.TrimSpace(prompt), ":"))
	s, err := inv.readSecretPrompt(what, prompt, codeName(stdinFlag))
	if err != nil {
		return "", err
	}
	return s, emptyAnswer(what, s)
}

// emptyAnswer refuses an empty answer at Ctx.ReadSecret's prompt (Enter,
// Ctrl-D, only spaces) in the generated prompt's words (emptySecret):
// the run ends there, exit 2.
func emptyAnswer(what part, s string) error {
	if strings.TrimSpace(s) != "" {
		return nil
	}
	return usage("nothing typed for the %s (or only spaces); it is required", what)
}
