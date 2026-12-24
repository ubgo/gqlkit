package commandspec

import (
	"strings"
	"testing"
)

// Two columns never share a title nobody wrote, and none is a piece of code.
func TestColumnTitles(t *testing.T) {
	t.Parallel()
	for specs, want := range map[string]string{
		"name;owner.name":          "NAME;OWNER NAME",
		".owner.name;.billTo.name": "OWNER NAME;BILL TO NAME",
		"id;updatedAt":             "ID;UPDATED",
		"owner.email":              "EMAIL",
		`.tags | join(",")`:        "TAGS",
		`.owner.tags[0]`:           "TAGS",
		`.name;NAME=.owner.name`:   "NAME;NAME",
		`"P_" + .key`:              "KEY",
		"créé.à;autre.à":           "CRÉÉ À;AUTRE À",
	} {
		var titles []string
		for _, c := range Columns(strings.Split(specs, ";")...) {
			titles = append(titles, c.Title)
		}
		if got := strings.Join(titles, ";"); got != want {
			t.Errorf("%s: titles %s, want %s", specs, got, want)
		}
	}
}
