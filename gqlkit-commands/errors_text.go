package commands

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/jqx"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
)

// The error stage's translators (see errors.go for its contract): what a
// library says (pflag, cobra, gojq, net/http) and what a person typed where a name
// goes, said from parts.

// flagFailure is the usage error of pflag's refusal, from parts: pflag
// quotes the value, and so does the reason a value's Set gives. An
// unknown flag is cut at its first space, tab or `=` (a flag and its value
// passed as one word, `"--password X"`) and named only when it has a
// command name's shape; an unknown short flag only when it stands alone
// (in `-xVALUE` the rest may be a value); bad syntax and a missing value
// never quote the word; a value of the wrong kind names the flag and the
// kind it takes.
func flagFailure(c *cobra.Command, err error) *Error {
	var missing *pflag.NotExistError
	if errors.As(err, &missing) {
		return unknownFlag(c, missing)
	}
	var needs *pflag.ValueRequiredError
	if errors.As(err, &needs) {
		if f := needs.GetFlag(); f != nil {
			return usage("flag --%s needs a value", specText(f.Name))
		}
		return usage("a flag needs a value")
	}
	var syntax *pflag.InvalidSyntaxError
	if errors.As(err, &syntax) {
		return usage("bad flag syntax: a flag is --name or -x")
	}
	var bad *pflag.InvalidValueError
	if !errors.As(err, &bad) {
		return usage("a flag is not right; run --help to list the flags")
	}
	f := bad.GetFlag()
	name := "--" + specText(f.Name)
	if f.Shorthand != "" && f.ShorthandDeprecated == "" {
		name = "-" + specText(f.Shorthand) + ", " + name
	}
	if errors.As(bad, new(givenTwice)) {
		return usage(`"%s" flag is given twice; give it once`, name)
	}
	noun := flagKindNoun(f.Value.Type())
	var takes takesError
	if errors.As(bad, &takes) {
		noun = takes.noun
	}
	return usage(`invalid value for "%s" flag: it takes %s`, name, noun)
}

// takesError is a flag value's refusal that says what the flag takes (a
// pflag.Value's Set): the kind, never the value.
type takesError struct{ noun specText }

func (e takesError) Error() string { return "it takes " + string(e.noun) }

// unknownFlag names an unknown flag without what came after it.
func unknownFlag(c *cobra.Command, e *pflag.NotExistError) *Error {
	if shorts := e.GetSpecifiedShortnames(); shorts != "" {
		if len(shorts) == 1 && shortNameShape.MatchString(e.GetSpecifiedName()) {
			return usage("unknown shorthand flag%s", typedFlag{dashes: "-", name: e.GetSpecifiedName()})
		}
		return usage("unknown shorthand flag in a group of short flags (-xyz); pass a flag's value as -x VALUE")
	}
	name := e.GetSpecifiedName()
	cut := strings.IndexAny(name, " \t\n\r=")
	if cut >= 0 {
		name = name[:cut]
	}
	if !commandWordShape.MatchString(name) {
		return usage("unknown flag; run --help to list the flags")
	}
	if cut >= 0 && c != nil {
		if fl := c.Flags().Lookup(name); fl != nil {
			return usage("--%s and its value came as one word; pass them as two words or as --%s=VALUE", specText(fl.Name), specText(fl.Name))
		}
	}
	return usage("unknown flag%s", typedFlag{dashes: "--", name: name})
}

// shortNameShape is a short flag's letter that may be named back.
var shortNameShape = regexp.MustCompile(`^[a-zA-Z0-9]$`)

// typedFlag is a flag name a person typed: shown as ": --name" only when
// it has a flag name's shape (one letter, or a command name's shape) and
// the run has no value of that name (known.mayEcho), else "".
type typedFlag struct{ dashes, name string }

func (f typedFlag) partText() string {
	if !shortNameShape.MatchString(f.name) && !commandWordShape.MatchString(f.name) {
		return ""
	}
	return ": " + f.dashes + f.name
}

func (f typedFlag) typedWords() []string { return []string{f.name} }
func (f typedFlag) withheld() part       { return typedFlag{} }
func (f typedFlag) asValue() int         { return 0 }

// flagKindNoun is what a flag of pflag's type takes, in words.
func flagKindNoun(typ string) specText {
	switch {
	case typ == "bool":
		return "true or false"
	case typ == "duration":
		return "a length of time"
	case strings.HasPrefix(typ, "int"), strings.HasPrefix(typ, "uint"):
		return "a whole number"
	case strings.HasPrefix(typ, "float"):
		return "a number"
	}
	return "a " + specText(typ)
}

// argsFailure is the usage error of cobra's refusal of the words after a
// command (it quotes them): an unknown command is named when it has a
// command name's shape, a wrong count gives the counts.
func argsFailure(cmd *cobra.Command, err error) *Error {
	path := specText("the command")
	if cmd != nil {
		path = specText(cmd.CommandPath())
	}
	msg := err.Error()
	switch {
	case strings.HasPrefix(msg, "unknown command"):
		if cmd != nil && cmd.HasSubCommands() {
			return unknownCommand(path, userWord(unknownWord(err)))
		}
		return usage("%s takes no arguments; run `%s --help`", path, path)
	}
	if m := cobraCounts.FindStringSubmatch(msg); m != nil {
		// Counts only (cobra's digits), never a word.
		return usage("%s %s %s arg(s), received %s", path, specText(m[1]), specText(m[2]), specText(m[3]))
	}
	return usage("invalid arguments for %s; run `%s --help`", path, path)
}

// completionRefusal is why cobra cannot complete words (the last one is
// being typed), as the runner says it of a command line: an unknown
// command, a flag of the words before that does not parse, or an unknown
// flag whose value is being typed. nil when it can. cmd is the command
// the words name, and typed the flag whose value the last word is, where
// it is given by its long name.
func completionRefusal(root *cobra.Command, words []string) (cmd *cobra.Command, typed *pflag.Flag, err error) {
	before, typing := words[:len(words)-1], words[len(words)-1]
	find := root.Find
	if root.TraverseChildren {
		find = root.Traverse
	}
	cmd, rest, err := find(before)
	switch {
	case err != nil && cmd == nil:
		return root, nil, argsFailure(root, err)
	case err != nil:
		return cmd, nil, argsFailure(cmd, err)
	case cmd.DisableFlagParsing:
		return cmd, nil, nil
	}
	cmd.InitDefaultHelpFlag()
	cmd.InitDefaultVersionFlag()
	ended := cmd.ParseFlags(append(slices.Clone(rest), "--")) == nil
	count := cmd.Flags().NArg()
	if err := cmd.ParseFlags(rest); err != nil {
		var needs *pflag.ValueRequiredError
		if errors.As(err, &needs) && !strings.HasPrefix(typing, "-") {
			if needs.GetSpecifiedShortnames() == "" {
				typed = needs.GetFlag()
			}
			return cmd, typed, nil // the flag whose value is being typed
		}
		return cmd, nil, flagFailure(cmd, err)
	}
	ended = ended && count > cmd.Flags().NArg() // after --, a word is no flag
	name, _, value := strings.Cut(typing, "=")
	if ended || !value || !strings.HasPrefix(typing, "-") {
		return cmd, nil, nil
	}
	if long, ok := strings.CutPrefix(name, "--"); ok {
		if typed = cmd.Flags().Lookup(long); typed == nil {
			return cmd, nil, usage("unknown flag%s", typedFlag{dashes: "--", name: long})
		}
		return cmd, typed, nil
	}
	short := name[len(name)-1:]
	if short == "-" || cmd.Flags().ShorthandLookup(short) == nil {
		return cmd, nil, usage("unknown shorthand flag; run --help to list the flags")
	}
	return cmd, nil, nil
}

// cobraCounts reads cobra's count errors: "accepts 1 arg(s), received 2",
// "requires at least 1 arg(s), only received 0", "accepts at most 1
// arg(s), received 2", "accepts between 1 and 2 arg(s), received 3" (the
// first number kept).
var cobraCounts = regexp.MustCompile(`^(accepts|requires at least|accepts at most|accepts between) (\d+)(?: and \d+)? arg\(s\), (?:only )?received (\d+)`)

// unknownCommand is the usage error of a word a group does not know.
func unknownCommand(path specText, word userWord) *Error {
	return usage("unknown command%s for %s; run `%s --help` to list them", word, path, path)
}

// cobraUnknownWord finds the word in cobra's `unknown command "WORD" for`.
var cobraUnknownWord = regexp.MustCompile(`^unknown command ("(?:[^"\\]|\\.)*") for`)

// unknownWord is the word cobra's unknown command error names; "" when it
// names none.
func unknownWord(err error) string {
	m := cobraUnknownWord.FindStringSubmatch(err.Error())
	if m == nil {
		return ""
	}
	w, uerr := strconv.Unquote(m[1])
	if uerr != nil {
		return ""
	}
	return w
}

// jqReason is why a jq expression failed, from gojq's error but without
// its values: a parse error gives the character where it stopped, a
// raised error says only that it was raised, and any other reason is cut
// before the first value it quotes, keeping that value's kind (one of
// valueKinds), and keeps only words with a command name's shape. It
// never names the expression.
func jqReason(je *jqx.Error) specText {
	if parsed, at, token := je.Parse(); !parsed {
		if !token {
			return "not a jq expression: it ends before it is complete"
		}
		return "not a jq expression: it stops at character " + specText(strconv.Itoa(at))
	}
	if je.Raised() {
		return "the expression raised an error (not shown: it may hold a value)"
	}
	msg := je.Err.Error()
	if reason := argumentReason(msg); reason != "" {
		return reason
	}
	words, kind, cut := valueFree(msg)
	var kept []string
	for _, w := range words {
		if !commandWordShape.MatchString(strings.TrimRight(w, ":,;")) {
			kind, cut = "", true
			break
		}
		kept = append(kept, w)
	}
	if len(kept) == 0 {
		return "it failed over a value (details not shown)"
	}
	reason := strings.Join(kept, " ")
	if kind != "" {
		reason += ": " + kind
	}
	if cut {
		reason += " (details not shown)"
	}
	return specText(reason)
}

// appliedTo is between a function with its arguments and the value it does
// not take, in gojq's words.
const appliedTo = ") cannot be applied to"

// jqFunction matches a function's name before its arguments.
var jqFunction = regexp.MustCompile(`^([a-z][a-z0-9_]*)\(`)

// argumentReason says the kinds of a function's arguments beside the
// value's ("startswith(number) cannot be applied to: string"), since either
// may be the wrong one, or that a pattern or its flags are wrong, which no
// value is to blame for; "" for any other of gojq's reasons.
func argumentReason(msg string) specText {
	switch {
	case strings.HasPrefix(msg, "invalid regular expression "):
		return "a pattern is not a regular expression (not shown: it may hold a value)"
	case strings.HasPrefix(msg, "unsupported regular expression flag"):
		return "the flags of a pattern are not of g, i and m (not shown: they may hold a value)"
	}
	m, at := jqFunction.FindStringSubmatch(msg), strings.LastIndex(msg, appliedTo)
	if m == nil || at < len(m[0]) {
		return ""
	}
	args := msg[len(m[0]):at]
	kind := previewKind(args)
	if i := strings.LastIndex(args, "; "); i >= 0 && kind != "" {
		if second := previewKind(args[i+2:]); second != "" && second != "null" {
			kind += "; " + second
		}
	}
	value := strings.TrimPrefix(strings.TrimPrefix(msg[at+len(appliedTo):], ":"), " ")
	of, _, _ := strings.Cut(value, " ")
	if !valueKinds[of] {
		of = previewKind(value)
	}
	if kind == "" || of == "" {
		return ""
	}
	return specText(m[1] + "(" + kind + ") cannot be applied to: " + of + " (details not shown)")
}

// valueKinds are the kinds gojq names before a value's preview.
var valueKinds = map[string]bool{"null": true, "boolean": true, "number": true, "string": true, "array": true, "object": true}

// valueFree splits gojq's reason before the first value it quotes: the
// words before it, the kind of that value ("" when unknown) and whether
// anything was cut. gojq writes a value after a colon ("got: string
// (\"...\")", "by: number (0)"), in parentheses ("split(1)"), quoted, or
// bare after "to" ("cannot be applied to 12: ...").
func valueFree(msg string) (kept []string, kind string, cut bool) {
	words := strings.Fields(msg)
	for i, w := range words {
		if i > 0 && words[i-1] == "to" && previewKind(w) != "" {
			return kept, previewKind(w), true
		}
		j := strings.IndexAny(w, "\"'({[:")
		if j < 0 {
			kept = append(kept, w)
			continue
		}
		if j > 0 {
			kept = append(kept, w[:j])
		}
		rest := strings.TrimSpace(strings.Join(append([]string{w[j:]}, words[i+1:]...), " "))
		if !strings.HasPrefix(rest, ":") {
			return kept, previewKind(rest), true
		}
		rest = strings.TrimSpace(rest[1:])
		if rest == "" {
			return kept, "", false
		}
		kind, _, _ := strings.Cut(rest, " ")
		if !valueKinds[kind] || len(rest) > len(kind) && !strings.HasPrefix(rest[len(kind):], " (") {
			kind = previewKind(rest)
		}
		return kept, kind, true
	}
	return kept, "", false
}

// previewKind is the kind of a value whose preview (JSON) starts s, or "".
func previewKind(s string) string {
	if s == "" {
		return ""
	}
	switch c := s[0]; {
	case c == '"':
		return "string"
	case c == '{':
		return "object"
	case c == '[':
		return "array"
	case c == '-' || c >= '0' && c <= '9':
		return "number"
	}
	for _, lit := range []string{"null", "true", "false"} {
		if s == lit || strings.HasPrefix(s, lit+":") || strings.HasPrefix(s, lit+" ") {
			if lit == "null" {
				return "null"
			}
			return "boolean"
		}
	}
	return ""
}

// typedPath is a command path a person typed (describe's words): named
// back only when every word has a command name's shape, quoted after a
// space (quoted) or bare; else otherwise.
type typedPath struct {
	words     []string
	quoted    bool
	otherwise string
}

func (p typedPath) typedWords() []string { return p.words }
func (p typedPath) withheld() part       { return typedPath{otherwise: p.otherwise} }
func (p typedPath) asValue() int         { return 1 }

func (p typedPath) partText() string {
	for _, w := range p.words {
		if !commandWordShape.MatchString(w) {
			return p.otherwise
		}
	}
	if len(p.words) == 0 {
		return p.otherwise
	}
	path := strings.Join(p.words, " ")
	if p.quoted {
		return fmt.Sprintf(" %q", path)
	}
	return path
}

// jqFailure is why a jq expression of the list or the code failed over an
// answer, in jqReason's words; any other error is not shown.
func jqFailure(err error) specText {
	var je *jqx.Error
	if errors.As(err, &je) {
		return jqReason(je)
	}
	return "it failed (details not shown)"
}

// transportError is HTTPSender's transport failure in parts: the words
// are the client's and the network's, the addresses the app's. It
// unwraps to the original error, so a deadline stays a deadline.
type transportError struct {
	said text
	err  error
}

func (e *transportError) Error() string { return e.said.String() }
func (e *transportError) Unwrap() error { return e.err }
func (e *transportError) ownText() text { return e.said }

// transportFailure is the error of a request the client could not send or
// whose answer it could not read: its own words ("failed to execute
// request: "), then the cause as netText says it. A request that reached
// endpoint and was then sent on to an address with no server in it failed
// by the redirect, not by the endpoint.
func transportFailure(endpoint string, err error) error {
	cause := errors.Unwrap(err)
	if cause == nil {
		return err
	}
	step, ok := strings.CutSuffix(err.Error(), cause.Error())
	if !ok {
		return err
	}
	said := netText(cause)
	var ue *url.Error
	if u, perr := url.Parse(endpoint); perr == nil && u.Host != "" && errors.As(cause, &ue) && noServer(ue) {
		said = text{format: "%s \"%s\": the server redirects to an address (not shown) that names no http or https server", parts: []part{specText(ue.Op), hostText(u.Host)}}
	}
	return &transportError{said: own(step).then(said), err: err}
}

// noServer reports whether a request failed because its URL names no
// server to send it to: no host, and so no scheme net/http knows either
// (localhost:8080/query is a URL of the scheme localhost).
func noServer(e *url.Error) bool {
	u, err := url.Parse(e.URL)
	if err != nil || u.Host != "" {
		return false
	}
	why := e.Err.Error()
	return e.URL == "" || strings.HasPrefix(why, "unsupported protocol scheme") || strings.Contains(why, "no Host in request URL")
}

// tooManyRedirects is net/http's reason for a redirect loop.
const tooManyRedirects = "stopped after 10 redirects"

// badLocation starts net/http's reason for a redirect whose address does
// not parse; it goes on to quote the address.
const badLocation = "failed to parse Location header "

// netText is what net/http and net say of a failed request, in parts. The
// endpoint is its host alone: the whole URL Go quotes may hold a secret in
// its user info, path (some gateways take a key there), query string and
// fragment. A URL that does not parse is not shown at all, nor is the
// address of a redirect, only its host. A cause none of
// the known kinds is foreign.
func netText(err error) text {
	var number syscall.Errno
	switch e := err.(type) { //nolint:errorlint // each layer is said on its own; a wrapped one is foreign text
	case *url.Error:
		u, perr := url.Parse(e.URL)
		if perr != nil || noServer(e) {
			// The cause quotes the part that does not parse.
			return own(e.Op + " the endpoint (not shown): it is not a URL")
		}
		said := text{format: "%s \"%s\": ", parts: []part{specText(e.Op), hostText(u.Host)}}
		if u.Host == "" {
			// net/http names the redirect it did not follow as the server
			// wrote it: a path of the same server.
			said = own(e.Op + " a path of the server (not shown): ")
		}
		if strings.HasPrefix(e.Err.Error(), badLocation) {
			return said.then(own("the server redirects to an address (not shown) that is not a URL"))
		}
		return said.then(netText(e.Err))
	case *net.OpError:
		out := own(e.Op)
		if e.Net != "" {
			out = out.then(own(" " + e.Net))
		}
		if e.Addr != nil {
			out = out.then(text{format: " %s", parts: []part{hostText(e.Addr.String())}})
		}
		return out.then(own(": ")).then(netText(e.Err))
	case *net.DNSError:
		return text{format: "lookup %s: ", parts: []part{hostText(e.Name)}}.then(own(e.Err))
	case *redirectError:
		return e.ownText()
	case *os.SyscallError:
		return own(e.Syscall + ": ").then(netText(e.Err))
	}
	if errors.As(err, &number) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || err.Error() == tooManyRedirects {
		return own(err.Error())
	}
	return theirs(err.Error())
}

// ownText is an error whose own text the runner wrote, from parts.
type ownText interface {
	error
	ownText() text
}

// errorText is an error's text in parts: the runner's own where an error
// in its chain says so (a jq failure in jqReason's words, a format's
// reason, a transport failure), foreign around it. So an app's or a
// library's words wrapped around a runner error stay foreign.
func errorText(err error) text {
	said, inner := runnerText(err)
	if inner == nil {
		return whole(err.Error())
	}
	before, after, ok := strings.Cut(err.Error(), inner.Error())
	if !ok {
		return whole(err.Error())
	}
	if before != "" {
		said = theirs(before).then(said)
	}
	if after != "" {
		said = said.then(theirs(after))
	}
	return said
}

// runnerText finds the first error of err's chain the runner wrote and
// its text in parts; nil when there is none.
func runnerText(err error) (said text, inner error) {
	var written ownText
	if errors.As(err, &written) {
		return written.ownText(), written
	}
	var reason *output.Reason
	if errors.As(err, &reason) {
		said = own(reason.Text)
		if reason.Err != nil {
			said = own(reason.Text + ": ").then(errorText(reason.Err))
		}
		return said, reason
	}
	var je *jqx.Error
	if errors.As(err, &je) {
		return text{format: "jq: %s", parts: []part{jqReason(je)}}, je
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return netText(ue), ue
	}
	return text{}, nil
}
