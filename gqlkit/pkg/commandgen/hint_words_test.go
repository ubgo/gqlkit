package commandgen

import (
	"strings"
	"testing"
)

// The summary hints at a mutation whose first or last word is a
// destructive verb, and at an argument whose name reads like a secret,
// and at nothing else: a table of field and argument names and whether
// each gets its hint. Blind test 3 (D25): purge, archive and cancel were
// not destructive, key, pin and apiKey not secret.
func TestHintWords(t *testing.T) {
	t.Parallel()
	confirm := map[string]bool{
		"deleteW": true, "removeW": true, "revokeW": true, "purgeWarehouse": true, "archiveW": true, "cancelShipment": true,
		"destroyW": true, "dropW": true, "eraseW": true, "wipeW": true, "truncateW": true, "terminateW": true, "resetW": true,
		"widgetPurge": true, "archiveAllWidgets": true,
		"createW": false, "updateW": false, "cancelledCount": false, "renameW": false, "archivist": false, "purgeable": false,
	}
	secret := map[string]bool{
		"password": true, "adminPassword": true, "secret": true, "clientSecret": true, "token": true, "apiToken": true,
		"pin": true, "brokerPin": true, "key": true, "apiKey": true, "api_key": true, "apikey": true, "privateKey": true,
		"signingKey": true, "accessKey": true, "passphrase": true, "passcode": true, "credentials": true,
		"sortKey": false, "idempotencyKey": false, "keyword": false, "publicKey": false, "nextToken": false, "pageToken": false,
		"pinned": false, "spinner": false, "name": false, "tokenCount": false, "keys": false,
	}
	var sdl strings.Builder
	sdl.WriteString("type Query { ping: Boolean }\ntype Mutation {\n")
	for f := range confirm {
		sdl.WriteString("  " + f + "(id: ID): Boolean\n")
	}
	sdl.WriteString("  setThing(")
	first := true
	for a := range secret {
		if !first {
			sdl.WriteString(", ")
		}
		first = false
		sdl.WriteString(a + ": String")
	}
	sdl.WriteString("): Boolean\n}\n")
	res, err := gen(t, sdl.String(), Hook(named))
	if err != nil {
		t.Fatal(err)
	}
	var hints strings.Builder
	for _, h := range res.Summary.Hints {
		hints.WriteString(h.Text + "\n")
	}
	for f, want := range confirm {
		if got := strings.Contains(hints.String(), ": "+f+" looks destructive"); got != want {
			t.Errorf("mutation %s: destructive hint %v, want %v", f, got, want)
		}
	}
	for a, want := range secret {
		if got := strings.Contains(hints.String(), "argument "+a+" may be secret"); got != want {
			t.Errorf("argument %s: secret hint %v, want %v", a, got, want)
		}
	}
}
