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

// ErrDryRun is what Ctx.Lookup returns on a dry run. Return it as it is: the
// request printed then says that the value is looked up.
var ErrDryRun = errors.New("a dry run looks nothing up")

// Do sends a generated operation. A nil Result with a nil error is a dry run,
// which printed the request. An answer that came with data and errors is a
// Result and the exit-11 error, so whoever checks err alone stops.
func (c *Ctx) Do(op *Operation, vars map[string]any) (*Result, error) {
	req := Request{Command: op.Command, Operation: op.Field, Kind: op.Kind, Document: op.Document, Variables: vars, Sensitive: op.Sensitive}
	fields := op.Secrets
	if c.flags.sel.given && c.flags.out.spec.Op == op {
		var err error
		if req.Document, err = selecting(op, c.flags.sel.text); err != nil {
			return nil, err
		}
		if fields, err = c.app.set.secretsOf(req.Document); err != nil {
			return nil, usage("--%s: %v", c.flags.sel.name, err)
		}
		fields = below(fields, op.Field)
	}
	for _, path := range op.SecretVars {
		c.run.secrets.add(textsAt(vars, path)...)
	}
	if err := c.ready(); err != nil {
		return nil, err
	}
	if err := fitsDocument(req); err != nil {
		return nil, err
	}
	if c.DryRun() {
		return nil, c.printRequest(req)
	}
	resp, err := c.send(req)
	if err != nil {
		return nil, err
	}
	raw, partial, err := c.app.rootValue(op, resp)
	if err != nil {
		return nil, err
	}
	res, err := c.newResult(op, raw, fields)
	if err != nil {
		return nil, err
	}
	if partial != nil {
		return res, partial
	}
	return res, nil
}

func (c *Ctx) newResult(op *Operation, raw json.RawMessage, fields []SecretField) (*Result, error) {
	v, err := output.Decode(raw)
	if err != nil {
		return nil, internal("the answer is no JSON: %v", err)
	}
	c.run.secrets.keepSecrets(v, fields)
	res := &Result{raw: raw, op: op, secrets: fields, shown: raw}
	if c.masks(op != nil && op.ShowSecrets, JSON) {
		if res.shown, err = output.Marshal(maskIn(v, fields, c.app.set.Mask)); err != nil {
			return nil, internal("the answer is no JSON: %v", err)
		}
	}
	return res, nil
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
func selecting(op *Operation, selection string) (string, error) {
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
	switch {
	case err != nil && errors.As(err, &unsent):
		r.change.Store(before)
	case err == nil && req.Kind == KindMutation && hasData(resp):
		r.change.Store(changeRan)
	case err == nil:
		r.change.Store(before) // refused, or a query
	}
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, &Error{Code: CodeUnavailable, Message: err.Error(), Exit: ExitUnavailable}
	}
	return resp, asAsked(req.Document, resp)
}

// hasData is whether an answer has a root field that is not null.
func hasData(resp *Response) bool {
	if resp == nil {
		return false
	}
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
	if len(resp.Errors) == 0 && (len(resp.Data) > 0 && string(resp.Data) != "null") {
		return nil
	}
	e := &Error{RequestID: resp.RequestID}
	if len(resp.Errors) == 0 {
		e.Message = "the answer has no data"
		if resp.Status >= http.StatusMultipleChoices {
			e.Message = fmt.Sprintf("the server answered HTTP %d", resp.Status)
		}
	} else {
		first := resp.Errors[0]
		e.Message, e.Path = first.Message, first.Path
		e.Code, _ = first.Extensions["code"].(string)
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
func (a *App) rootValue(op *Operation, resp *Response) (raw json.RawMessage, partial *Error, err error) {
	failed := a.answerError(resp)
	if failed != nil && !hasData(resp) {
		return nil, nil, failed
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

// Query sends a document of the app's own and decodes the answer's data into
// out (when not nil), with every digit and with the fields that are secret by
// their name masked, unless --show-secrets was given. A dry run prints the request and leaves out as it is.
func (c *Ctx) Query(doc string, vars map[string]any, out any) error {
	req, err := c.ownRequest(doc, vars)
	if err != nil {
		return err
	}
	if err := c.ready(); err != nil {
		return err
	}
	req.Command = c.app.nameOf(c.Cmd)
	if c.DryRun() {
		return c.printRequest(req)
	}
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	return c.decode(req, resp, out, c.masks(false, JSON))
}

// Lookup is Query for a value a command needs, with real values: one query, sent once a run for
// the same document and variables. A dry run lists it and returns ErrDryRun.
func (c *Ctx) Lookup(doc string, vars map[string]any, out any) error {
	req, err := c.ownRequest(doc, vars)
	if err != nil {
		return err
	}
	if req.Kind != KindQuery {
		return internal("a lookup only reads, and this document holds a mutation")
	}
	req.Command = "lookup"
	if vars == nil {
		vars = map[string]any{}
	}
	key, err := output.Marshal(map[string]any{"document": doc, "variables": vars})
	if err != nil {
		return internal("the variables of a lookup are no JSON: %v", err)
	}
	if c.DryRun() {
		c.run.planning.Lock()
		defer c.run.planning.Unlock()
		if !slices.Contains(c.run.planned, string(key)) {
			c.run.planned = append(c.run.planned, string(key))
		}
		return ErrDryRun
	}
	c.run.looking.Lock()
	defer c.run.looking.Unlock()
	resp, known := c.run.lookups[string(key)]
	if !known {
		if resp, err = c.send(req); err != nil {
			return err
		}
		c.run.lookups[string(key)] = resp
	}
	return c.decode(req, resp, out, false)
}

// ownRequest is a request with a document of the app's own.
func (c *Ctx) ownRequest(doc string, vars map[string]any) (Request, error) {
	q, err := parser.ParseQuery(&ast.Source{Input: doc})
	if err != nil {
		return Request{}, internal("a document of the app cannot be read: %v", err)
	}
	if len(q.Operations) != 1 {
		return Request{}, internal("a document of the app holds %d operations, and a request is one", len(q.Operations))
	}
	req := Request{Kind: string(q.Operations[0].Operation), Document: doc, Variables: vars}
	return req, fitsDocument(req)
}

// decode reads the data of an answer into out, its secret fields as the mask
// when masked. They are secrets of the run either way.
func (c *Ctx) decode(req Request, resp *Response, out any, masked bool) error {
	failed := c.app.answerError(resp)
	if failed != nil && !hasData(resp) {
		return failed
	}
	fields, err := c.app.set.secretsOf(req.Document)
	if err != nil {
		return internal("a document of the app cannot be read: %v", err)
	}
	v, err := output.Decode(resp.Data)
	if err != nil {
		return internal("the answer is no JSON: %v", err)
	}
	c.run.secrets.keepSecrets(v, fields)
	raw := resp.Data
	if masked && len(fields) > 0 {
		if raw, err = output.Marshal(maskIn(v, fields, c.app.set.Mask)); err != nil {
			return internal("the answer is no JSON: %v", err)
		}
	}
	if out != nil {
		if err := decodeInto(raw, out); err != nil {
			return err
		}
	}
	if failed != nil {
		return failed
	}
	return nil
}

// printRequest is a dry run: the request as one line of JSON, its secrets
// hidden.
func (c *Ctx) printRequest(req Request) error {
	vars := req.Variables
	if vars == nil {
		vars = map[string]any{}
	}
	line := &output.Object{}
	c.run.planning.Lock()
	if len(c.run.planned) > 0 {
		lookups := make([]json.RawMessage, len(c.run.planned))
		for i, p := range c.run.planned {
			lookups[i] = json.RawMessage(p)
		}
		line.Set("lookups", lookups)
	}
	if req.Operation != "" {
		line.Set("operation", req.Operation)
	}
	line.Set("kind", req.Kind)
	line.Set("document", req.Document)
	line.Set("variables", vars)
	if c.run.question != "" {
		line.Set("confirm", c.run.question)
	}
	if c.run.unsure {
		line.Set("confirmUnsure", true)
	}
	c.run.planning.Unlock()
	raw, err := output.Marshal(line)
	if err != nil {
		return internal("the variables are no JSON: %v", err)
	}
	plain, err := output.Decode(raw)
	if err != nil {
		return internal("the variables are no JSON: %v", err)
	}
	return JSON.f.Write(c.run.out, c.run.secrets.hideIn(plain), output.Options{})
}
