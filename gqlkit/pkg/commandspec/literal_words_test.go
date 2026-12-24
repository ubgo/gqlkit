package commandspec

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestFaultsSayAValueOnce writes a text no run could send for each kind of
// argument, as a choice, a default and the default of a value that fills
// it, secret or not: the message says where it is, and the text at most
// once.
func TestFaultsSayAValueOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, typ, text string }{
		{ArgInt, "Int", "ten"}, {ArgInt, "Int", "77777777777"}, {ArgInt, "BigInt", "4.5"},
		{ArgFloat, "Float", "wide"}, {ArgTime, "Time", "someday"}, {ArgDate, "Date", "someday"},
		{ArgString, "ID!", " "},
	} {
		for _, secret := range []bool{false, true} {
			if secret && tc.text == "77777777777" {
				continue // the range of a secret number is left to the server
			}
			for where, set := range map[string]func(l *List, a *Arg){
				"Choices[1]": func(l *List, a *Arg) {
					a.Choices = []string{map[string]string{ArgInt: "1", ArgFloat: "1", ArgString: "w1"}[a.Kind], tc.text}
					if a.Kind == ArgTime || a.Kind == ArgDate {
						a.Choices[0] = "2030-01-02"
					}
				},
				"Default": func(_ *List, a *Arg) { a.Default, a.SendDefault = tc.text, true },
				`Values["v"].Default`: func(l *List, a *Arg) {
					l.Values, a.Source = map[string]*Value{"v": {Flag: Ptr(""), Default: Ptr(tc.text)}}, &ArgSource{Value: "v"}
				},
			} {
				a := &Arg{Name: "size", Var: "size", Flag: "size", Kind: tc.kind, Type: tc.typ, Secret: secret, Required: strings.HasSuffix(tc.typ, "!")}
				l := &List{}
				FillList(l)
				set(l, a)
				ck := &checker{list: l}
				ck.literals("command c: argument size", &Command{Name: "c", Args: []*Arg{a}}, a)
				got := fmt.Sprint(errors.Join(ck.errs...))
				if len(ck.errs) != 1 || !strings.Contains(got, where+" ") {
					t.Errorf("%s %q %s: %q", tc.kind, tc.text, where, got)
				}
				if n := strings.Count(got, tc.text); strings.TrimSpace(tc.text) != "" && (n > 1 || n == 0 && !secret) {
					t.Errorf("%s %q %s: says the text %d times: %s", tc.kind, tc.text, where, n, got)
				}
			}
		}
	}
}
