package commands

// Vars are the variables of a request.
type Vars map[string]any

// Has is whether something stands at path, null too.
func (v Vars) Has(path string) bool { return false }

// Check checks what stands at path, when anything does, and corrects the case
// of its enum values.
func (v Vars) Check(path string, check Check) error { return errStub }

func (v Vars) put(path string, x any, from string) error { return errStub }

// Object is an input object as the command line gives it: whole as JSON, by
// the flags of its fields, or both for different fields. A field given twice
// is exit 2.
type Object struct {
	name   string
	fields map[string]any
	given  bool
}

// NewObject is an object no flag gives whole. name is its path in the request.
func NewObject(name string) *Object { return &Object{name: name, fields: map[string]any{}} }

// Given is whether the person gave the object or a field of it.
func (o *Object) Given() bool { return o.given }

// Has is whether a field is there, null too. path is below the object.
func (o *Object) Has(path string) bool { return false }

// Map is the object.
func (o *Object) Map() map[string]any { return o.fields }

// Set puts a value of the app's own at path; exit 2 when the JSON has one there.
func (o *Object) Set(path string, x any) error { return errStub }

// Check runs the generated check of the object's type. later are the fields the
// app fills after it, so that a wrong command line never costs a lookup: they
// may still be missing.
func (o *Object) Check(check func(o map[string]any, at string) error, later ...string) error {
	return errStub
}

func (o *Object) put(path string, x any, from string) error { return errStub }

// WithDefaults is a copy of vars with the schema's defaults of what was left
// out, by path, for a condition that must see what the server acts on. The
// default of an input object's field counts only where the object is there.
func WithDefaults(vars, defaults map[string]any) map[string]any { return nil }

// Text joins the parts of a question; a value stands as a person typed it.
func Text(parts ...any) string { return "" }
