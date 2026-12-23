// Command gen writes the shop's command list (package cmdlist) from
// schema/shop.graphqls. Run it from examples/commands/shaping with
// `go run ./gen` after changing the schema or package shape.
//
// Two flags are for the guide (docs/commands/hooks.md) and write nothing:
// -bare prints what the generator decides with the config alone (no
// filters, no hooks), and -mistake <name> makes one of shape.Mistakes and
// prints the error generation fails with.
package main

import (
	"flag"
	"fmt"
	"os"

	"examples/commands/shaping/shape"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

func main() {
	bare := flag.Bool("bare", false, "print the summary of the config alone; write nothing")
	mistake := flag.String("mistake", "", fmt.Sprintf("make one mistake and print the error; one of %v", shape.Mistakes))
	flag.Parse()
	if err := run(*bare, shape.Mistake(*mistake)); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

// run generates, or with bare or a mistake only builds and prints.
func run(bare bool, mistake shape.Mistake) error {
	cfg := shape.Config(".")
	switch {
	case bare:
		res, err := commandgen.Build(cfg)
		if err != nil {
			return err
		}
		fmt.Print(res.Summary.Text())
		return nil
	case mistake != "":
		opts, err := shape.MistakeOptions(mistake)
		if err != nil {
			return err
		}
		if _, err := commandgen.Build(cfg, opts...); err != nil {
			return err
		}
		return fmt.Errorf("mistake %s generated fine; the guide expects an error", mistake)
	}
	sum, err := commandgen.Generate(cfg, shape.Options()...)
	if err != nil {
		return err
	}
	fmt.Print(sum.Text())
	return nil
}
