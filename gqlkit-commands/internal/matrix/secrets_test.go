package matrix

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
)

// forms are the ways a server or a proxy may write a secret into an error.
func forms() []string {
	return []string{
		secretMark, url.QueryEscape(secretMark), url.PathEscape(secretMark), hex.EncodeToString([]byte(secretMark)),
		base64.StdEncoding.EncodeToString([]byte(secretMark)), base64.URLEncoding.EncodeToString([]byte(secretMark)), fmt.Sprintf("%q", secretMark),
	}
}

func broken(field, data, message string) json.RawMessage {
	text, _ := json.Marshal(message)
	return json.RawMessage(fmt.Sprintf(`{"Data":{%q:%s},"Errors":[{"message":%s,"path":[%q],"code":"BROKEN"}]}`, field, data, text, field))
}

// failures are answers with an error beside them that repeats the secret. The
// secret of the answer may be printed when it was asked for; the error never
// holds it.
func (o printed) failures() []viewing {
	if o.public {
		return nil // the run knows no secret
	}
	var out []viewing
	for _, form := range forms() {
		for _, more := range [][]string{nil, {"--json"}, {"-o", "yaml"}, {"--jq", "error"}, {"--jq", ".|tojson|error"}} {
			for _, mask := range []bool{false, true} {
				out = append(out, viewing{
					hook:  o.field,
					run:   run{App: "output", Command: o.field, Args: append(append([]string{}, o.args...), more...), Mask: mask, Answers: []json.RawMessage{broken(o.field, o.answer, "no: "+form)}},
					fails: true, visible: o.shows && !mask,
				})
			}
		}
	}
	return out
}

// typedSecrets are the ways a person may give a secret, and an answer that
// repeats it.
func typedSecrets() []viewing {
	var out []viewing
	add := func(v viewing, args ...string) {
		v.hook, v.fails = "save: Secret on key", true
		v.run.App, v.run.Command, v.run.Args = "output", "save", args
		out = append(out, v)
	}
	for _, args := range [][]string{{"--key", secretMark}, {"--key=" + secretMark}, {"--kye", secretMark}, {"--kye=" + secretMark}, {secretMark}, {"--key-stdin=" + secretMark}, {"--key-stdin", secretMark}} {
		add(viewing{run: run{Stdin: "x"}, refused: true}, args...)
	}
	for _, form := range forms() {
		for _, more := range [][]string{nil, {"--dry-run"}, {"--json"}, {"--show-secrets"}, {"--id", ""}} {
			add(viewing{run: run{Stdin: secretMark + "\n", Answers: []json.RawMessage{broken("save", "null", "bad key "+form)}}}, append([]string{"--key-stdin"}, more...)...)
		}
	}
	return out
}
