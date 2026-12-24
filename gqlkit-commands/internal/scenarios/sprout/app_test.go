package sprout_test

import (
	"context"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	h "github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/sprout"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/sprout/cmdlist"
	"io/fs"
)

// heron is a secret a person types.
const heron = "copper-heron"

func TestScenario(t *testing.T) {
	scenario := func(name string, steps []h.Step) *h.Scenario {
		return &h.Scenario{
			Name: "round6-sprout" + name, App: "sprout", List: sprout.Lists()[0], Mount: mount, Resolve: Resolve,
			InSecrets: map[string]string{"heron": heron}, OutSecrets: map[string]string{"door": Door, "pair": Pair}, Token: "tok-sentinel-r6s", Steps: steps,
		}
	}
	h.Play(t, scenario("", sproutFindings()), scenario("-values", sproutValues()), scenario("-runs", sproutRuns()))
}

// mount gives a run a client that waits a second at most, one that speaks TLS
// to a server that does not, a stdin that is a directory, or a sender that
// forgets the answer.
func mount(root *cobra.Command, o commands.Options, r *h.Run) (h.Executor, error) {
	if r.Env("SPROUT_TIMEOUT") != "" {
		o.Send = commands.HTTPSenderWith(&http.Client{Timeout: time.Second}, r.URL, nil)
	}
	if r.Env("TLS") == "1" {
		o.Send = commands.HTTPSender(strings.Replace(r.URL, "http:", "https:", 1), nil)
	}
	if r.Env("STDIN") == "directory" {
		o.Stdin = directory{}
	}
	if r.Env("SEND") == "empty" {
		o.Send = func(context.Context, *cobra.Command, commands.Request) (*commands.Response, error) {
			return &commands.Response{}, nil
		}
	}
	return cmdlist.Mount(root, cmdlist.Code{Hard: func(a cmdlist.BedEmptyArgs) bool { return *a.Hard }}, o)
}

// directory reads as a directory given as stdin does.
type directory struct{}

func (directory) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: "/dev/stdin", Err: syscall.EISDIR}
}
