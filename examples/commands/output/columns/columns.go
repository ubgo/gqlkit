// Package columns holds the Go functions acme-env's tables compute cells
// with. The generator writes a reference to each one into the command
// list, so they live in an importable package of their own: a function in
// package main, or a closure, cannot be named from generated code.
package columns

import "strings"

// Environments is the ENVIRONMENTS cell of a variable: the names of the
// environments that see it, joined with commas ("production,staging").
// row is the variable as plain JSON values (objects are map[string]any).
// ds:def id=environments-762ckzv6
func Environments(row map[string]any) string {
	envs, _ := row["environments"].([]any)
	names := make([]string, 0, len(envs))
	for _, e := range envs {
		if env, ok := e.(map[string]any); ok {
			if name, ok := env["name"].(string); ok {
				names = append(names, name)
			}
		}
	}
	return strings.Join(names, ",")
}
