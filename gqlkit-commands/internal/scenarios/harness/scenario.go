// Package harness replays the apps of the blind test rounds.
//
// Each app is a folder beside this one. It holds the API's schema, the
// generator settings (gen.go), the generated commands (cmdlist), the app's
// own Go, a fake server that answers from memory, and the command lines the
// round tried. Play runs every line and compares what happened (exit code,
// stdout, stderr, the requests the server got) with a transcript kept in the
// folder. go test -update rewrites the transcripts; review the diff.
//
// A transcript records what is, not what is right. So the line of a finding
// also says by hand what the report expects (Exits, Sends, Says, Never and
// the others), which -update never changes, and a finding's line without
// one fails. Apart from both, every run is searched for the app's secrets.
//
// The --help of every command and group is kept in help.golden, in the same way.
//
// After its lines the app is swept: every flag of every command is typed alone
// and beside each other flag, and must do something or be refused (Sweep). The
// package shipped does the same with the examples of the repository.
//
// Nothing leaves the process but calls to a loopback server and files in a
// temporary folder; only a line for a real terminal starts another process,
// the test binary itself.
package harness

import (
	"io"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// Scenario is one app of a round, or one variant of it.
type Scenario struct {
	// Name names the transcript, <Name>.golden in the app's folder.
	Name string
	// App is the root command's name.
	App string
	// List is the generated package Mount mounts.
	List List
	// Mount adds the generated commands to the root command.
	Mount Mount
	// Root adds the app's own commands and flags.
	Root func(root *cobra.Command)
	// Options changes what the app is mounted with.
	Options func(o *commands.Options, r *Run)
	// Resolve answers a root field from memory.
	Resolve func(c *Call) any
	// Bend, for a step with a mode, replaces the whole answer, whose data is
	// resolved and selected already; nil keeps it.
	Bend func(c *Call, data OrderedMap) any
	// Shapes are other shapes of the sentinel values (quotes, line breaks),
	// "%" being the sentinel's name. A step with EachShape runs with each.
	Shapes map[string]string
	// InSecrets are given by a person or the app, OutSecrets are the
	// server's, Token is the credential of every request.
	InSecrets, OutSecrets map[string]string
	Token                 string
	// Probes run the generator with deliberate mistakes.
	Probes []Probe
	Steps  []Step
	// Unswept and Allowed are the sweep's (Sweep).
	Unswept, Allowed map[string]string
	// Complete says that every command has a line with an expectation by hand.
	Complete bool
	// swept: another scenario of the folder sweeps the same list.
	swept bool
}

// List is one generated package of an app, as its gen.go settles it.
type List struct {
	// Dir is the package's folder and name; empty means cmdlist.
	Dir string
	// Config may leave Schema (schema.graphql), Output and Package empty.
	Config commandgen.Config
	Opts   []commandgen.Option
}

// Filled is the generator's config with the paths seen from the app's
// folder.
func (l List) Filled() commandgen.Config {
	cfg := l.Config
	if len(cfg.Schema) == 0 {
		cfg.Schema = []string{"schema.graphql"}
	}
	cfg.Output = l.Dir
	if cfg.Output == "" {
		cfg.Output = "cmdlist"
	}
	cfg.Package = cfg.Output
	return cfg
}

// Mount mounts one generated command list. r is the running step.
type Mount func(root *cobra.Command, o commands.Options, r *Run) (Executor, error)

// Executor runs a command line and gives its exit code.
type Executor interface {
	Execute(args []string) int
}

// Run is one run's surroundings, for the app's Go code.
type Run struct {
	env map[string]string
	// Stderr is the run's stderr.
	Stderr io.Writer
	// URL is the server's address.
	URL string
}

// Env is the app's environment variable; none of the process's own.
func (r *Run) Env(name string) string { return r.env[name] }

// LookupEnv is Env that tells an empty variable from none.
func (r *Run) LookupEnv(name string) (string, bool) {
	v, ok := r.env[name]
	return v, ok
}

// Probe is one generator run with an extra hook.
type Probe struct {
	Note string
	Opts []commandgen.Option
	// Alone leaves the app's own options out: a hook that gives a setting of
	// theirs another value fails for that.
	Alone bool
	// Change changes the config of this run.
	Change func(c *commandgen.Config)
	// Report formats the outcome; nil prints the error or "built".
	Report func(res *commandgen.Result, err error) string
	// Builds says that the run must succeed, Fails is a text its error must
	// hold, Reports are texts the reported outcome must hold.
	Builds  bool
	Fails   string
	Reports []string
}

// Obj is a JSON object of a fake server's data.
type Obj = map[string]any
