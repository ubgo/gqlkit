package main

import (
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/agent"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/air"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/asks"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/bits"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/clinic"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/code"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/db"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/depot"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/examples"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fills"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/freight"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hand"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harbor"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/kinds"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/library"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/obs"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orbit"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orchard"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/pager"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/pages"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/probe"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/relay"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/repro"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/sprout"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/start"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/tells"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/ties"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/trap"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/two"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/upgrade"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/users"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/vault"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/wholes"
)

// apps are the scenario apps by their folder.
func apps() map[string][]harness.List {
	return map[string][]harness.List{
		"users":    users.Lists(),
		"library":  library.Lists(),
		"start":    start.Lists(),
		"freight":  freight.Lists(),
		"examples": examples.Lists(),
		"agent":    agent.Lists(),
		"upgrade":  upgrade.Lists(),
		"clinic":   clinic.Lists(),
		"orbit":    orbit.Lists(),
		"two":      two.Lists(),
		"probe":    probe.Lists(),
		"harbor":   harbor.Lists(),
		"sprout":   sprout.Lists(),
		"db":       db.Lists(),
		"hand":     hand.Lists(),
		"orchard":  orchard.Lists(),
		"relay":    relay.Lists(),
		"repro":    repro.Lists(),
		"bits":     bits.Lists(),
		"obs":      obs.Lists(),
		"pager":    pager.Lists(),
		"ties":     ties.Lists(),
		"trap":     trap.Lists(),
		"air":      air.Lists(),
		"asks":     asks.Lists(),
		"code":     code.Lists(),
		"fills":    fills.Lists(),
		"kinds":    kinds.Lists(),
		"pages":    pages.Lists(),
		"tells":    tells.Lists(),
		"wholes":   wholes.Lists(),
		"vault":    vault.Lists(),
		"depot":    depot.Lists(),
	}
}
