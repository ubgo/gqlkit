package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/output"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// ErrDryRun is what Do, Run and Lookup return on a dry run, which sends
// nothing. Return it as it is: the program then ends with exit 0.
var ErrDryRun = errors.New("a dry run sends nothing")

// answer is the value of an operation's root field.
type answer struct {
	v any
	// secrets are its secret fields: the operation's, or --select's.
	secrets []SecretField
	// partial is the exit-11 error of an answer that came with errors.
	partial *Error
	// mayBeNull is Operation.NullAnswer.
	mayBeNull bool
}

// ask sends an operation. selectable says that --select applies to it.
func (c *Ctx) ask(op *operation, vars map[string]any, selectable bool) (*answer, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	if no := c.run.declined.Load(); op.Kind == KindMutation && no != nil && *no != nil {
		return nil, *no
	}
	raw, err := output.Marshal(vars)
	if err != nil {
		return nil, internal("the variables are no JSON: %v", err)
	}
	req := Request{Command: op.Command, Operation: op.Field, Kind: op.Kind, Document: op.Document, Variables: raw}
	fields := op.Secrets
	if selectable && c.flags.sel.given {
		if req.Document, err = selecting(op, c.flags.sel.text); err != nil {
			return nil, err
		}
		if fields, err = c.app.set.secretsOf(req.Document); err != nil {
			return nil, usage("--%s: %v", c.flags.sel.name, err)
		}
		fields = below(fields, op.Field)
	}
	req.Sensitive = op.Sensitive || len(fields) > 0
	if c.DryRun() {
		if err := c.run.printRequest(req); err != nil {
			return nil, err
		}
		return nil, ErrDryRun
	}
	c.run.change.CompareAndSwap(changeNone, asked)
	c.run.change.CompareAndSwap(lookedUp, asked)
	resp, err := c.send(req)
	if err != nil {
		return nil, err
	}
	return c.answerOf(op, resp, fields)
}

func (c *Ctx) answerOf(op *operation, resp *Response, fields []SecretField) (*answer, error) {
	raw, partial, err := c.app.rootValue(op, resp)
	if err != nil {
		return nil, err
	}
	v, err := output.Decode(raw)
	if err != nil {
		return nil, wrongAnswer("its data is no JSON")
	}
	c.run.secrets.keepSecrets(v, fields)
	if err := c.run.ctx.Err(); err != nil {
		return nil, err // before every secret was known
	}
	if partial != nil {
		c.run.holes.Store(partial)
	}
	return &answer{v: v, secrets: fields, partial: partial, mayBeNull: op.NullAnswer}, nil
}

// lookup is ask for a query that is sent once a run.
func (c *Ctx) lookup(op *operation, vars map[string]any) (*answer, error) {
	if op.Kind != KindQuery {
		return nil, internal("a lookup only reads, and %s is a %s", op.Command, op.Kind)
	}
	raw, err := output.Marshal(vars)
	if err != nil {
		return nil, internal("the variables are no JSON: %v", err)
	}
	line, _ := output.Marshal(struct { // raw is JSON, so this is
		Document  string          `json:"document"`
		Variables json.RawMessage `json:"variables"`
	}{op.Document, raw})
	key := string(line)
	if c.DryRun() {
		c.run.planning.Lock()
		defer c.run.planning.Unlock()
		if !slices.Contains(c.run.planned, key) {
			c.run.planned = append(c.run.planned, key)
		}
		return nil, ErrDryRun
	}
	c.run.looking.Lock()
	defer c.run.looking.Unlock()
	got, known := c.run.lookups[key]
	if !known {
		got.resp, got.err = c.send(Request{Command: "lookup", Operation: op.Field, Kind: op.Kind, Document: op.Document, Variables: raw, Sensitive: len(op.Secrets) > 0})
		c.run.lookups[key] = got
	}
	if got.err != nil {
		return nil, got.err
	}
	return c.answerOf(op, got.resp, op.Secrets)
}

// below are the paths that lead through a root field, from its value.
func below(fields []SecretField, root string) []SecretField {
	out := []SecretField{}
	for _, f := range fields {
		if rest, ok := strings.CutPrefix(f.Path+".", root+"."); ok {
			out = append(out, SecretField{Path: strings.TrimSuffix(rest, "."), When: f.When})
		}
	}
	return out
}

// selecting is an operation's document with other fields asked for.
func selecting(op *operation, selection string) (string, error) {
	doc, err := parser.ParseQuery(&ast.Source{Input: op.Document})
	if err != nil || len(doc.Operations) != 1 {
		return "", internal("the document of %s cannot be read", op.Command)
	}
	set := doc.Operations[0].SelectionSet
	for _, name := range strings.Split(strings.TrimSuffix(op.Field+"."+op.SelectAt, "."), ".") {
		var inner ast.SelectionSet
		for _, f := range fieldsOf(doc, set, nil) {
			if f.Alias == name {
				inner = f.SelectionSet
			}
		}
		set = inner
	}
	if len(set) > 0 {
		// The first field stands right after the brace.
		first := set[0].GetPosition().Start
		at := strings.LastIndex(op.Document[:min(first+len(op.Selection), len(op.Document))], op.Selection)
		if at >= 0 && op.Selection != "" {
			return op.Document[:at] + selection + op.Document[at+len(op.Selection):], nil
		}
	}
	return "", internal("the selection of %s is not in its document", op.Command)
}

// refusal is whether an exit of the app's sender says that nothing ran: no
// sign-in, no permission. Exit 1 and 8 may be a lost answer.
func refusal(exit int) bool {
	return exit > ExitAPIError && exit < ExitPartial && exit != ExitUnavailable
}

// send is the one way a request leaves.
func (c *Ctx) send(req Request) (*Response, error) {
	r := c.run
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	before := r.change.Load()
	if req.Kind == KindMutation {
		r.change.Store(changeSent)
	}
	resp, err := c.app.opts.Send(r.ctx, c.Cmd, req)
	if err == nil && resp == nil {
		err = internal("Options.Send gave no answer and no error")
	}
	var unsent *notSent
	var e *Error
	exits := errors.As(err, &e)
	switch {
	case errors.As(err, &unsent), exits && refusal(e.Exit):
		r.change.Store(before)
	case err != nil || req.Kind != KindMutation:
		r.change.CompareAndSwap(changeNone, lookedUp) // any other request is asked already
	case hasData(resp):
		r.change.Store(changeRan)
	case len(resp.Errors) > 0, noData(resp) && resp.Status >= http.StatusMultipleChoices:
		r.change.Store(before) // refused
	}
	if err != nil {
		if exits {
			said := *e
			said.own = false // about its request; the run may have sent a change before
			return nil, &said
		}
		return nil, &Error{Code: CodeUnavailable, Message: err.Error(), Exit: ExitUnavailable}
	}
	own := *resp // the sender may keep its answer and give it again
	return &own, asAsked(req.Document, &own)
}

// noData is whether an answer has no data, or null.
func noData(resp *Response) bool { return len(resp.Data) == 0 || string(resp.Data) == "null" }

// hasData is whether an answer has a root field that is not null.
func hasData(resp *Response) bool {
	var data map[string]json.RawMessage
	_ = json.Unmarshal(resp.Data, &data)
	for _, v := range data {
		if string(v) != "null" {
			return true
		}
	}
	return false
}

// answerError is the error of an answer; nil when it has none.
func (a *App) answerError(resp *Response) *Error {
	failed := resp.Status >= http.StatusMultipleChoices // whatever it says beside that
	if len(resp.Errors) == 0 && !noData(resp) && !failed {
		return nil
	}
	e := &Error{RequestID: resp.RequestID}
	if len(resp.Errors) == 0 {
		e.Message = "the answer has no data"
		if failed {
			e.Message = fmt.Sprintf("the server answered HTTP %d", resp.Status)
		}
	} else {
		first := resp.Errors[0]
		e.Message, e.Path = cmpText(first.Message, "the server gave an error without a message"), first.Path
		e.Code = first.Code
		if more := len(resp.Errors) - 1; more > 0 {
			e.Message += fmt.Sprintf(" (and %d more)", more)
		}
	}
	e.Exit = a.exitFor(e.Code, resp.Status)
	switch {
	case hasData(resp):
		e.Exit = ExitPartial
		e.Code = cmpText(e.Code, CodePartial)
	case e.Code == "":
		e.Code = a.exitName(e.Exit)
	}
	return e
}

// lookupFailed is the error of a lookup whose answer came in part.
func (a *App) lookupFailed(partial *Error, name string) error {
	e := *partial
	code := e.Code
	if code == CodePartial {
		code = ""
	}
	e.Exit = a.exitFor(code, 0)
	e.Code = cmpText(code, a.exitName(e.Exit))
	e.Message += " (the lookup " + name + " failed)"
	return &e
}

// exitName is the name of an exit code, for an error the server gave no code.
func (a *App) exitName(exit int) string {
	if name, ok := a.set.ExitNames[exit]; ok {
		return name
	}
	return cmpText(commandspec.ExitNames[exit], CodeAPIError)
}

// exitFor is the exit code of an error: the app's own rules, then those every
// app shares.
func (a *App) exitFor(code string, status int) int {
	if a.set.ExitFor != nil {
		if exit := a.set.ExitFor(code, status); exit != 0 {
			return exit
		}
	}
	switch {
	case code == "GRAPHQL_VALIDATION_FAILED":
		return ExitSchemaMismatch
	case status == http.StatusUnauthorized:
		return ExitUnauthenticated
	case status == http.StatusForbidden:
		return ExitForbidden
	case status == http.StatusNotFound:
		return ExitNotFound
	case status == http.StatusConflict:
		return ExitConflict
	case status == http.StatusTooManyRequests:
		return ExitRateLimited
	case status >= http.StatusInternalServerError:
		return ExitUnavailable
	}
	return ExitAPIError
}

// rootValue is the value of an operation's root field.
func (a *App) rootValue(op *operation, resp *Response) (raw json.RawMessage, partial *Error, err error) {
	failed := a.answerError(resp)
	if failed != nil && !hasData(resp) {
		return nil, nil, failed
	}
	if op.Field == "" {
		return resp.Data, failed, nil
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(resp.Data, &data) != nil || data[op.Field] == nil {
		return nil, nil, &Error{Code: CodeAPIError, Message: "the answer has no field " + op.Field, Exit: ExitAPIError, RequestID: resp.RequestID}
	}
	if string(data[op.Field]) == "null" && op.Nullable {
		return nil, nil, &Error{Code: CodeNotFound, Message: op.Command + " found nothing", Exit: ExitNotFound, RequestID: resp.RequestID}
	}
	return data[op.Field], failed, nil
}

// printRequest is a dry run: the request as one line of JSON, its secrets
// hidden. Without a document it is what a handler looked up before it ended.
func (r *run) printRequest(req Request) error {
	line := &output.Object{}
	r.planning.Lock()
	if len(r.planned) > 0 {
		lookups := make([]json.RawMessage, len(r.planned))
		for i, p := range r.planned {
			lookups[i] = json.RawMessage(p)
		}
		line.Set("lookups", lookups)
	}
	if req.Operation != "" {
		line.Set("operation", req.Operation)
	}
	if req.Document != "" {
		line.Set("kind", req.Kind)
		line.Set("document", req.Document)
		line.Set("variables", req.Variables)
	}
	if r.question != "" {
		line.Set("confirm", r.question)
	}
	if r.unsure {
		line.Set("confirmUnsure", true)
	}
	r.planShown = true
	r.planning.Unlock()
	raw, err := output.Marshal(line)
	if err != nil {
		return internal("the variables are no JSON: %v", err)
	}
	plain, _ := output.Decode(raw)
	return JSON.f.Write(r.out, r.secrets.hideIn(plain), output.Options{})
}

// endDryRun is the end of a run that sent nothing on purpose.
func (r *run) endDryRun(err error) error {
	if !errors.Is(err, ErrDryRun) {
		return err
	}
	if !r.dry {
		return internal("the app says that it is a dry run, and it is not")
	}
	if len(r.planned) > 0 && !r.planShown {
		return r.printRequest(Request{})
	}
	return nil
}
