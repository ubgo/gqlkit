package agent_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func agentSteps() []h.Step {
	ty := "in,out,err"
	return []h.Step{
		h.Ln("E1: a handler's c.Query redacts a secret variable in a dry run", "widget rotate-key w1 --reason-stdin --dry-run").Input("«reason»\n"),
		h.Ln("E1: and sends it", "widget rotate-key w1 --reason-stdin --yes").Input("«reason»\n"),
		h.Ln("E4: --limit without --all is the server's page", "widget list --limit 3 --jq 'map(.name)'"),
		h.Ln("E4: --all --limit gives items", "widget list --all --limit 3 --jq 'map(.name)'"),
		h.Ln("E4: llms.txt says so", "describe --llms"),
		h.Ln("E4: describe too", "describe --json widget list"),
		h.Ln("E5: --all stops at MaxItems", "widget list --all --jq length"),
		h.Ln("E5: --limit above the cap", "widget list --all --limit 100 --jq length"),
		h.Ln("E6: the default selection keeps totalCount", "widget list --dry-run"),
		h.Ln("E6", "widget list --limit 2"),
		h.Ln("E15: a 600-value enum in help", "widget by-color --help"),
		h.Ln("E15: an added command's positional in llms.txt", "describe --json widget clone"),
		h.Ln("E15: an Int argument out of range", "check --big 99999999999999999999 --dry-run"),
		h.Ln("E15: a 32-bit Int", "check --big 3000000000 --dry-run"),

		h.Ln("ok: create with an enum", "widget create --name W --kind bolt"),
		h.Ln("ok: delete without a terminal", "widget delete w1"),
		h.Ln("ok: delete with --yes", "widget delete w1 --yes"),
		h.Ln("ok: --yes everywhere", "widget get w1 --yes"),
		h.Ln("ok: --yes on describe", "describe --yes --json widget get"),
		h.Ln("ok: all names", "widget list --all --limit 5 --jq 'map(.name)'"),
		h.Ln("ok: one field", "widget get w1 --jq .name"),
		h.Ln("ok: Ctx.Call", "widget clone w2"),
		h.Ln("ok: a custom command's required flag", "widget report"),
		h.Ln("ok: and its choices", "widget report --kind nut"),
		h.Ln("ok: CallAll", "widget report --kind NUT"),
		h.Ln("ok: secret prompt on a terminal", "widget rotate-key w1 --yes").Input("«reason»\n").Term(ty),
		h.Ln("ok: the generated secret argument", "widget rotate-key-raw --id w1 --reason-stdin --dry-run").Input("«reason»\n"),
		h.Ln("ok: the mask mode in json", "widget get w1 --show-secrets").With("AGENT"),
		h.Ln("ok: the mask mode in a table", "widget list --limit 2 -o table --show-secrets").With("AGENT"),
		h.Ln("ok: the mask mode with --select aliases", "widget get w1 --select 'id k: apiKey' --show-secrets").With("AGENT"),
		h.Ln("ok: the mask mode in api graphql fragments", "api graphql --query '{ widget(id:\"w1\") { ...F } } fragment F on Widget { apiKey }' --show-secrets").With("AGENT"),
		h.Ln("ok: the mask mode in c.Print", "widget rotate-key w1 --reason-stdin --yes").Input("«reason»\n").With("AGENT"),
		h.Ln("ok: --show-secrets", "widget get w1 --show-secrets").Reveal(),
		h.Ln("ok: describe --llms in the mask mode", "describe --llms").With("AGENT"),
		h.Ln("ok: an alias path", "describe --json widget ls"),
	}
}
