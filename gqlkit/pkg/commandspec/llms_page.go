package commandspec

import "strings"

// llmsSignIn starts the line every generated agent page has under its
// title.
const llmsSignIn = "Sign-in, the server address and the app's own flags are described by "

// IsLlms reports whether a text is an agent page Llms wrote, whatever its
// file is called.
func IsLlms(text string) bool {
	return strings.HasPrefix(text, "# ") && strings.Contains(text, "\n"+llmsSignIn+"`")
}
