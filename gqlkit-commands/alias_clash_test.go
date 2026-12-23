package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 6 (H14): an app command whose alias was a group of the list
// mounted, and hid every command of the group: `vessel` ran the app's
// boat, `vessel get --id 1` was exit 2. Mount refuses each word two
// commands answer to, whether it is the name or an alias on either side,
// for a command, a group and one inside a group; words apart mount.
func TestMountRefusesAWordOfTwoCommands(t *testing.T) {
	t.Parallel()
	sdl := `type T { id: ID! } type Query { ping: T vesselGet(id: ID!): T vesselCount: Int }`
	send := func(context.Context, *cobra.Command, Request) (*Response, error) { return nil, errors.New("unused") }
	build := func() *commandspec.List {
		return decodeList(t, genListWith(t, sdl, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Field("ping").Aliases = []string{"pong"}
			m.Field("vesselGet").Name = "vessel get"
			m.Field("vesselCount").Name = "vessel count"
			m.Field("vesselGet").Aliases = []string{"show"}
			m.Groups = map[string][]string{"vessel": {"v"}}
			return nil
		})))
	}
	for _, word := range []string{"ping", "pong", "vessel", "v"} {
		for _, how := range []string{"name", "alias"} {
			own := &cobra.Command{Use: word, RunE: func(*cobra.Command, []string) error { return nil }}
			if how == "alias" {
				own = &cobra.Command{Use: "boat", Aliases: []string{"b", word}, RunE: own.RunE}
			}
			root := &cobra.Command{Use: "acme"}
			root.AddCommand(own)
			_, err := Mount(root, build(), Options{Send: send})
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("the app's own command %q", "acme "+own.Name())) {
				t.Errorf("app %s %q: Mount = %v, want a refusal naming the app's command", how, word, err)
			} else if n := strings.Count(err.Error(), "clashes with"); n != 1 {
				t.Errorf("app %s %q: one clash is told %d times: %v", how, word, n, err)
			}
		}
	}
	for _, free := range []string{"get", "show", "boat"} {
		root := &cobra.Command{Use: "acme"}
		root.AddCommand(&cobra.Command{Use: free, RunE: func(*cobra.Command, []string) error { return nil }})
		if _, err := Mount(root, build(), Options{Send: send}); err != nil {
			t.Errorf("app command %q: %v", free, err)
		}
	}
}
