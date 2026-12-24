package commands

// When asks the app whether a command needs its question. The function gets
// what the server will act on: a copy of vars in which defaults filled in what
// was left out, read into its struct. On a dry run whose variables wait for a
// lookup nobody can say: the answer is yes, and the request printed says
// "confirmUnsure".
func When[A any](c *Ctx, vars Vars, defaults func(vars map[string]any), when func(A) bool) (bool, error) {
	return false, errStub
}

// Default sets o[name] when it is missing. An explicit null stays.
func Default(o map[string]any, name string, value any) {
	if _, has := o[name]; !has {
		o[name] = value
	}
}

// EachObject calls defaults for v, an object, or for every object of the list
// v, at any depth.
func EachObject(v any, defaults func(o map[string]any)) {
	switch t := v.(type) {
	case map[string]any:
		if t != nil {
			defaults(t)
		}
	case []any:
		for _, x := range t {
			EachObject(x, defaults)
		}
	}
}
