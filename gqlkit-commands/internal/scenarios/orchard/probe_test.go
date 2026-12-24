package orchard_test

import (
	"encoding/json"
	"errors"
	"fmt"

	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/orchard/cmdlist"
)

// nilError is an error type whose nil pointer has words.
type nilError struct{}

func (*nilError) Error() string { return "nil pointer words" }

// probe is a handler for each case.
func probe(c *commands.Ctx, in cmdlist.ProbeInput) error {
	switch in.Case {
	case "err":
		return map[string]error{
			"typednil": (*nilError)(nil), "exit300": commands.Exit(300, "big", "big"), "exit256": commands.Exit(256, "big", "big"), "exit-1": commands.Exit(-1, "neg", "neg"), "silent300": commands.SilentExit(300),
			"exit77": commands.Exit(77, "frozen", "too cold"), "wrapped": fmt.Errorf("saving: %w", commands.Exit(77, "frozen", "too cold")), "silent": commands.SilentExit(5), "plain": errors.New("plain trouble\nsecond line"),
			"struct": &commands.Error{Code: "x", Message: "m", Exit: 6, Path: json.RawMessage(`["a",1]`), RequestID: "r1"}, "empty": errors.New(""),
		}[in.How]
	case "twocalls":
		return twoCalls(c)
	case "marked": // a value the app marks as a secret, in plain places
		c.MarkSecret(marked)
		if _, err := commands.Do(c, cmdlist.TreeGetOp, cmdlist.TreeGetVars{OrchardID: "o", ID: marked}); err != nil {
			return err
		}
		return errors.New("with " + marked)
	case "reused": // one answer's secret, in a plain argument of the next
		key, err := commands.Do(c, cmdlist.VaultKeyGetOp, cmdlist.VaultKeyGetVars{ID: "v1"})
		if err != nil {
			return err
		}
		return getTree(c, key.Token.Reveal())
	case "readkey":
		key, err := c.ReadSecret("Key:", in.KeyStdin)
		if err != nil {
			return err
		}
		if err := getTree(c, key.Reveal()); err != nil {
			return err
		}
		return errors.New("bad key " + key.Reveal())
	case "panic":
		panic("tok-sentinel-r7o in a panic")
	case "print":
		return prints(c, in.How)
	}
	return commands.Exit(2, "usage", "no such case")
}

// twoCalls looks the target up, moves a harvest, and asks twice more.
func twoCalls(c *commands.Ctx) error {
	target, err := commands.Lookup(c, cmdlist.OrchardBySlugOp, cmdlist.OrchardBySlugVars{Orchard: "north"})
	if err == nil || errors.Is(err, commands.ErrDryRun) {
		target, err = commands.Lookup(c, cmdlist.OrchardBySlugOp, cmdlist.OrchardBySlugVars{Orchard: "north"})
	}
	if err != nil {
		return err
	}
	if _, err := commands.Do(c, cmdlist.HarvestMoveOp, cmdlist.HarvestMoveVars{ID: "h1", ToOrchardID: target.OrchardBySlug.ID}); err != nil {
		return err
	}
	if err := getTree(c, "t1"); err != nil {
		return err
	}
	_, err = commands.Do(c, cmdlist.AccessKeyListOp, cmdlist.AccessKeyListVars{})
	return err
}

func getTree(c *commands.Ctx, id string) error {
	orchard, err := orchardID(c, "")
	if err != nil {
		return err
	}
	_, err = commands.Do(c, cmdlist.TreeGetOp, cmdlist.TreeGetVars{OrchardID: orchard, ID: commands.ID(id)})
	return err
}

type (
	obj  map[string]commands.Secret
	deep struct {
		B []obj `json:"b"`
	}
	loud struct {
		Contract cmdlist.ContractGetResult `json:"contract"`
		Tree     cmdlist.TreeGetResult     `json:"tree"`
	}
)

// prints prints a secret the run got the way how says.
func prints(c *commands.Ctx, how string) error {
	orchard, err := orchardID(c, "")
	if err != nil {
		return err
	}
	tree, err := commands.Do(c, cmdlist.TreeGetOp, cmdlist.TreeGetVars{OrchardID: orchard, ID: "x1"})
	if err != nil {
		return err
	}
	vault, err := commands.Do(c, cmdlist.VaultKeyGetOp, cmdlist.VaultKeyGetVars{ID: "x1"})
	if err != nil {
		return err
	}
	contract, err := commands.Do(c, cmdlist.ContractGetOp, cmdlist.ContractGetVars{ID: "x1"})
	if err != nil {
		return err
	}
	switch pin := tree.Pin; how {
	case "renamed":
		return commands.Print(c, obj{"door": pin})
	case "alone":
		return commands.Print(c, pin)
	case "pointer":
		return commands.Print(c, &pin)
	case "list":
		return commands.Print(c, []string{"a", c.Show(pin)})
	case "deep":
		return commands.Print(c, deep{[]obj{{"c": pin}}})
	case "key":
		return commands.Print(c, map[commands.Secret]int{pin: 1})
	case "keys":
		return commands.Print(c, map[commands.Secret]int{pin: 1, vault.Token: 2})
	case "serial":
		return commands.Print(c, obj{"got": vault.Serial})
	case "vault":
		return commands.Print(c, vault)
	case "parts":
		return commands.Print(c, vault.Parts)
	case "price":
		return commands.Print(c, obj{"sum": contract.Price})
	case "codes":
		return commands.Print(c, contract.Codes)
	case "terms":
		return commands.Print(c, contract.Terms)
	case "struct":
		return commands.Print(c, loud{contract, tree})
	}
	return fmt.Errorf("pin %s token %s serial %v codes %v terms %v", tree.Pin.Reveal(), vault.Token.Reveal(), vault.Serial.Reveal(), contract.Codes, contract.Terms)
}
