package harness

import (
	"fmt"
	"os"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Main is what an app's TestMain calls: the test binary is also the app, for
// the steps on a real terminal. Then it runs that step and exits; otherwise
// it returns.
func Main(scenarios ...*Scenario) {
	name := os.Getenv(childStep)
	if name == "" {
		return
	}
	for _, sc := range scenarios {
		for i, st := range sc.Steps {
			if name == fmt.Sprintf("%s/%d", sc.Name, i) {
				os.Exit(sc.child(st))
			}
		}
	}
	fmt.Fprintln(os.Stderr, "no step", name)
	os.Exit(1)
}

// child runs a step on the streams of the process.
func (sc *Scenario) child(st Step) int {
	run := &Run{env: st.envs, Stderr: os.Stderr, URL: sc.address(st, os.Getenv(childURL), os.TempDir())}
	o := sc.options(run)
	if sc.Options != nil {
		sc.Options(&o, run)
	}
	app, err := sc.mounted(st, o, run)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mount:", err)
		return 1
	}
	code := app.Execute(os.Args[1:])
	commands.End(code)
	return code
}
