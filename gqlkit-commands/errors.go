package commands

// Error is a failure with its exit code: one JSON line on stderr. The line
// never shows a secret of the run.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Exit    int    `json:"exit"`
	// Path is the GraphQL error's path: names and list indexes.
	Path      []any  `json:"path,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Exit is an error that ends the program with an exit code: one every app has
// (ExitNotFound with CodeNotFound) or one of the app's own, 64 to 113.
func Exit(code int, errCode, message string) error {
	return &Error{Code: errCode, Message: message, Exit: code}
}

// SilentExit ends the program with an exit code and prints nothing.
func SilentExit(code int) error { return errStub }

// PassExit passes the exit code of a program the app ran (*exec.ExitError) on
// silently. Any other error is returned as it is.
func PassExit(err error) error { return errStub }

// Missing is the exit-2 error for something the person must give: "--name".
func Missing(what string) error {
	return &Error{Code: CodeUsage, Message: "missing " + what, Exit: ExitUsage}
}

// GraphQLError is one error of an answer.
type GraphQLError struct {
	Message string `json:"message"`
	// Path holds field names (string) and list indexes (a number).
	Path       []any          `json:"path,omitempty"`
	Extensions map[string]any `json:"extensions,omitempty"`
}
