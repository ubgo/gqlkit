// Package rules holds the conditions of the sample app's confirmations.
package rules

import "strings"

// IsLive says that a delete touches a live widget and is worth a question: one
// that is not a draft, or any with --force.
func IsLive(vars map[string]any) bool {
	id, _ := vars["id"].(string)
	force, _ := vars["force"].(bool)
	return force || !strings.HasPrefix(id, "draft-")
}
