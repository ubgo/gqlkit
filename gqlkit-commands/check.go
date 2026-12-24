package commands

// Checks of input objects and other JSON, before anything is sent. The
// generated code has one function per input object type; they correct the case
// of enum values in place.

// Check is what a value of one type must be.
type Check struct {
	required bool
	notNull  bool
	check    func(v any, at string) (any, error)
}

// Fields are the fields of an input object type.
type Fields map[string]Check

// CheckFields checks o: every field is known, of its type, and there when it
// is required. at is where o stands, "input", for the messages.
func CheckFields(o map[string]any, at string, fields Fields) error { return errStub }

// The checks of the built-in types and of custom scalars by their kind.
var (
	CheckString = Check{}
	// CheckID takes a text that is not blank, or a whole number.
	CheckID    = Check{}
	CheckInt   = Check{}
	CheckWhole = Check{}
	CheckFloat = Check{}
	CheckBool  = Check{}
	// CheckTime takes RFC 3339 or a day; ages are for flags.
	CheckTime = Check{}
	CheckDate = Check{}
	// CheckAny takes any JSON: a custom scalar nobody gave a kind.
	CheckAny = Check{}
)

// CheckEnum takes one of values, in any case.
func CheckEnum(values ...string) Check { return Check{} }

// CheckList takes a list whose items pass item, or one item alone.
func CheckList(item Check) Check { return Check{} }

// CheckObject takes an object that passes check, a generated function.
func CheckObject(check func(o map[string]any, at string) error) Check { return Check{} }

// NotNull refuses null; the value may be left out.
func NotNull(c Check) Check { c.notNull = true; return c }

// Required refuses null and a value left out.
func Required(c Check) Check { c.required, c.notNull = true, true; return c }
