package harness

// Windows has no pseudo-terminal like the others'; the lines are skipped.
const (
	childStep = "SCENARIO_STEP"
	childURL  = "SCENARIO_URL"
)

func (p *player) onTerminal(int, []string, string) Result {
	p.t.Skip("no pseudo-terminal")
	return Result{}
}
