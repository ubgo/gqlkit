package harness

import (
	"sync"
	_ "unsafe" // go:linkname

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// cobra keeps the completion of every flag in one map of the process and never
// lets go of it, and so of the whole command tree. A program has one tree; the
// scenarios make thousands, which took 11 GB in one package.

//go:linkname flagCompletionFunctions github.com/spf13/cobra.flagCompletionFunctions
var flagCompletionFunctions map[*pflag.Flag]cobra.CompletionFunc

//go:linkname flagCompletionMutex github.com/spf13/cobra.flagCompletionMutex
var flagCompletionMutex *sync.RWMutex

// release forgets the completions of an app that has run.
func release(app any) {
	a, ok := app.(interface{ Root() *cobra.Command })
	if !ok {
		return
	}
	flagCompletionMutex.Lock()
	defer flagCompletionMutex.Unlock()
	var forget func(c *cobra.Command)
	forget = func(c *cobra.Command) {
		for _, set := range []*pflag.FlagSet{c.Flags(), c.PersistentFlags()} {
			set.VisitAll(func(f *pflag.Flag) { delete(flagCompletionFunctions, f) })
		}
		for _, sub := range c.Commands() {
			forget(sub)
		}
	}
	forget(a.Root())
}
