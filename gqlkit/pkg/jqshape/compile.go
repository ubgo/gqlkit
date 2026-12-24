package jqshape

import (
	"fmt"
	"reflect"

	"github.com/itchyny/gojq"
)

// formats are the names jq's strings take before them.
var formats = words("@text @json @html @uri @urid @csv @tsv @sh @base64 @base64d")

// KnownFormat reports whether jq has a format of that name ("@csv").
func KnownFormat(name string) bool { return formats[name] }

// Compile compiles a parsed expression that uses the $variables, each named
// with its $. An unknown @format is an error here, as an unknown function
// is: gojq finds it only when a run comes to it.
func Compile(q *gojq.Query, variables []string) (*gojq.Code, error) {
	code, err := gojq.Compile(q, gojq.WithVariables(variables))
	if err != nil {
		return nil, err
	}
	if name := unknownFormat(reflect.ValueOf(q)); name != "" {
		return nil, fmt.Errorf("format not defined: %s", name)
	}
	return code, nil
}

// unknownFormat is the first format of a part of a parsed expression that jq
// does not have.
func unknownFormat(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return unknownFormat(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			if name := unknownFormat(v.Index(i)); name != "" {
				return name
			}
		}
	case reflect.Struct:
		if t, is := v.Interface().(gojq.Term); is && t.Type == gojq.TermTypeFormat && !KnownFormat(t.Format) {
			return t.Format
		}
		for i := range v.NumField() {
			if name := unknownFormat(v.Field(i)); name != "" {
				return name
			}
		}
	}
	return ""
}
