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

// Map is the object; nil, which is null, when the person gave null.
func (o *Object) Map() map[string]any { return o.fields }

// Set puts a value the command fixes at path; exit 2 when the JSON has one
// there.
func (o *Object) Set(path string, x any) error { return errStub }

// Check runs the generated check of the object's type. filled are the fields
// the app gives after it, so that a wrong command line never costs a lookup:
// they may be missing, and are exit 2 when the JSON has them.
func (o *Object) Check(check func(o map[string]any, at string) error, filled ...string) error {
	return errStub
}

// MayLack says that a required field may be missing in Check without being
// refused when given: it has a flag, and the app gives it when nobody does.
func (o *Object) MayLack(path string) {}

func (o *Object) put(path string, x any, from string) error { return errStub }

// Text joins the parts of a question; a value stands as a person typed it.
func Text(parts ...any) string { return "" }
