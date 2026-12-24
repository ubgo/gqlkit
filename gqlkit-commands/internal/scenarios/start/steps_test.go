package start_test

import (
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

func steps() []h.Step {
	return []h.Step{
		h.Ln("guide: help", "--help"),
		h.Ln("guide: a table on a terminal", "todo list").Term("out"),
		h.Ln("guide: JSON in a pipe", "todo list"),
		h.Ln("guide: one object indented on a terminal", "todo get 1").Term("out"),
		h.Ln("guide: the client's header", "request-header User-Agent"),
		h.Ln("guide: create", `todo create --text "Buy milk" --user-id 1`),
		h.Ln("guide: delete without a terminal is exit 10", "todo delete 1"),
		h.Ln("guide: the dry run", "todo delete 1 --dry-run"),
		h.Ln("guide: --yes", "todo delete 1 --yes"),
		h.Ln("guide: a Boolean flag", "todo update 2 --done"),
		h.Ln("guide: -o table", "todo list -o table"),
		h.Ln("guide: -o yaml --limit 1", "todo list -o yaml --limit 1"),
		h.Ln("guide: --jq on a terminal", "todo list --jq '.[0].text'").Term("out"),
		h.Ln("guide: --jq in a pipe", "todo list --jq '.[].id'"),
		h.Ln("guide: --select", "todo get 1 --select 'id text'"),
		h.Ln("guide: not found is exit 5", "todo get 99"),
		h.Ln("D2: the generated command refuses an ID given twice", "todo get 1 --id 2"),
		h.Ln("D2: and extra words", "todo get 1 -- extra"),
		h.Ln("D13: -o table --jq with a scalar", "user list -o table --jq '.[0].id'"),
		h.Ln("dry run equals the request", "todo create --text 'say \"hi\" ünïcode' --user-id 1 --dry-run"),
		h.Ln("dry run equals the request", "todo create --text 'say \"hi\" ünïcode' --user-id 1"),
	}
}
