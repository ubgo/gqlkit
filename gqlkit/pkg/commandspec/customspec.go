package commandspec

// CustomSpec is the custom part of a command entry.
type CustomSpec struct {
	Mode        string `json:"mode"`
	Passthrough bool   `json:"passthrough,omitempty"`
	// Positional names the words a new command (ModeAdd) takes, in order.
	// More words than it names are a usage error (exit 2) unless MoreArgs
	// or Passthrough is set.
	Positional []string `json:"positional,omitempty"`
	// MoreArgs lets a new command take any number of words after its
	// Positional ones (a list of ids, of files).
	MoreArgs bool `json:"moreArgs,omitempty"`
	// Select keeps --select on a replaced command (ModeReplace): its handler
	// prints whatever the answer holds. Without it the command has no
	// --select, so a handler that reads fields always gets them.
	Select bool                   `json:"select,omitempty"`
	Flags  map[string]*CustomFlag `json:"flags,omitempty"`
}

// CustomFlag is one declared flag of a custom command: the runner mounts
// it, checks it before the handler runs, and help, describe and llms.txt
// show it.
type CustomFlag struct {
	// Type is one of CustomFlagValues; a CustomFlagList value is split at
	// commas as List.Flags.Lists.Comma says (CommaEnums: when it has
	// Choices).
	Type  string `json:"type"`
	Doc   string `json:"doc,omitempty"`
	Short string `json:"short,omitempty"`
	// Required refuses a run without the flag (exit 2).
	Required bool `json:"required,omitempty"`
	// Choices are the values a string or strings flag takes; any other is
	// a usage error, and shell completion offers them.
	Choices []string `json:"choices,omitempty"`
}
