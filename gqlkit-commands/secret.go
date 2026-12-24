package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// Secret is a secret argument or a secret field of an answer. However it is
// printed, logged or encoded it reads [redacted]; only Reveal gives its text,
// for a program or a file that needs it. Ctx.Show gives what may be printed.
type Secret struct {
	text string
	// raw says that the server knows it as other JSON than a text: a number, a
	// switch, or an object of a JSON scalar. text is that JSON then.
	raw bool
	// open: the command is made to show it. public: the field beside it (When)
	// says that it is no secret.
	open, public bool
	// failed is why it could not be read: such a one cannot be sent.
	failed error
}

// Reveal is the real text.
func (s Secret) Reveal() string { return s.text }

// String hides the secret.
func (Secret) String() string { return redacted }

// GoString hides the secret from %#v.
func (Secret) GoString() string { return redacted }

// Format hides the secret from every verb.
func (Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// MarshalJSON hides the secret.
func (Secret) MarshalJSON() ([]byte, error) { return output.Marshal(redacted) }

// MarshalText hides the secret.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// LogValue hides the secret from log/slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// sealed is how a secret of an answer is given to its Go type: with what the
// answer beside it says.
type sealed struct {
	Value  json.RawMessage `json:"$secret"`
	Open   bool            `json:"$open"`
	Public bool            `json:"$public"`
}

// UnmarshalJSON reads a text, or any other JSON as it is.
func (s *Secret) UnmarshalJSON(b []byte) error {
	var in sealed
	if json.Unmarshal(b, &in) == nil && in.Value != nil {
		b = in.Value
	}
	v, err := output.Decode(b)
	if err != nil {
		return err
	}
	switch v.(type) {
	case nil:
		*s = Secret{}
		return nil
	case []any: // of a scalar that holds a list
		list, open, public := unsealed(v)
		raw, err := output.Marshal(list)
		*s = Secret{text: string(raw), raw: true, open: open, public: public}
		return err
	case *output.Object:
		*s = Secret{text: string(b), raw: true, open: in.Open, public: in.Public}
		return nil
	}
	_, isText := v.(string)
	*s = Secret{text: output.Text(v), raw: !isText, open: in.Open, public: in.Public}
	return nil
}

// unsealed is a list whose items seal has sealed, and what was said of them.
func unsealed(v any) (plain any, open, public bool) {
	switch t := v.(type) {
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i], open, public = unsealed(x)
		}
		return out, open, public
	case *output.Object:
		if inner, ok := t.Values["$secret"]; ok {
			return inner, t.Values["$open"] == true, t.Values["$public"] == true
		}
	}
	return v, false, false
}

// Show is the text of a secret this command may print: the real one when its
// operation shows its secrets or with --show-secrets, but never in the mask
// mode; else the mask. One that the answer says is none always shows, as it does
// where the library prints it.
func (c *Ctx) Show(s Secret) string {
	if s.public || !c.MaskSecrets() && (s.open || c.flags.showSecrets.on()) {
		return s.Reveal()
	}
	return c.Mask()
}

// MarkSecret hides text in everything this run prints but answers, and gives it
// as a Secret.
func (c *Ctx) MarkSecret(text string) Secret {
	c.run.secrets.add(text)
	return Secret{text: text}
}

// sent is the value a request sends for a secret, or the error it has none for.
func (s Secret) sent() any {
	if s.failed != nil {
		return s.failed
	}
	if s.raw {
		if v, err := output.Decode([]byte(s.Reveal())); err == nil {
			return output.Plain(v)
		}
	}
	return s.Reveal()
}
