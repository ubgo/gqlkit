package commandspec

// CustomSpec is the app's own part of a command.
type CustomSpec struct {
	// Mode is ModeAdd, a command written in Go, or ModeWrap, Go around a
	// generated one.
	Mode string
	// Code names the field of the generated Code struct; "" makes it from
	// the command's name.
	Code string

	// OwnRequest says that a wrapper sends a request of its own instead of
	// calling next. The command then has no --select and no --show-secrets,
	// which reach the generated request alone.
	OwnRequest bool

	// The rest is for ModeAdd.

	// Positional are its words: "KEY" is required, "[KEY]" optional and
	// "KEY..." or "[KEY...]", the last, a list.
	Positional []string
	// Passthrough takes everything after -- as a command.
	Passthrough bool
	// Flags are its flags, by name.
	Flags map[string]*CustomFlag
	// DryRun gives it --dry-run, for a handler that reads Ctx.DryRun, and
	// Asks --yes, for one that calls Ctx.Confirm. The output flags come with
	// Command.Output.
	DryRun, Asks bool
	// Risky is Asks for a handler whose question needs --force beside --yes
	// (Confirm.Risky).
	Risky bool
}

// CustomFlag is one flag of an added command.
type CustomFlag struct {
	// Type is one of CustomFlagValues.
	Type  string
	Doc   string
	Short string
	// Required refuses a run without it.
	Required bool
	// Choices are the only values a string or strings flag takes.
	Choices []string
}
