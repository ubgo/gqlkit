package commandspec

import "reflect"

// Clone returns a deep copy of a command list: every struct, map, slice
// and pointer is new, so changing or filling the copy never changes l.
// Go functions (a column's Func, a confirm's If) are shared, as they
// cannot be copied; a pointer the list holds twice is copied once and
// held twice by the copy. commands.Mount works on its own Clone, so one
// list may be mounted any number of times, at once too.
func Clone(l *List) *List {
	if l == nil {
		return nil
	}
	c := cloneValue(reflect.ValueOf(l), map[uintptr]reflect.Value{})
	return c.Interface().(*List)
}

// cloneValue deep-copies v; seen maps a pointer already copied to its
// copy.
func cloneValue(v reflect.Value, seen map[uintptr]reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		if c, ok := seen[v.Pointer()]; ok && c.Type() == v.Type() {
			return c
		}
		c := reflect.New(v.Type().Elem())
		seen[v.Pointer()] = c
		c.Elem().Set(cloneValue(v.Elem(), seen))
		return c
	case reflect.Interface:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		c := reflect.New(v.Type()).Elem()
		c.Set(cloneValue(v.Elem(), seen))
		return c
	case reflect.Struct:
		// A copy of the whole value keeps the unexported fields of a
		// value a list may hold as data (a time.Time default); the
		// exported ones are then copied deep.
		c := reflect.New(v.Type()).Elem()
		c.Set(v)
		for i := 0; i < v.NumField(); i++ {
			if !v.Type().Field(i).IsExported() {
				continue
			}
			c.Field(i).Set(cloneValue(v.Field(i), seen))
		}
		return c
	case reflect.Slice:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			c.Index(i).Set(cloneValue(v.Index(i), seen))
		}
		return c
	case reflect.Map:
		if v.IsNil() {
			return reflect.Zero(v.Type())
		}
		c := reflect.MakeMapWithSize(v.Type(), v.Len())
		iter := v.MapRange()
		for iter.Next() {
			c.SetMapIndex(iter.Key(), cloneValue(iter.Value(), seen))
		}
		return c
	}
	return v // a function, or a plain value
}
