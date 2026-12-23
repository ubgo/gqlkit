package commandspec

// What llms.txt says of the JSON a command prints: on one line or indented
// (List.Output.Pretty), and with or without its root field's name
// (List.Output.Unwrap), as the runner's output stage does.

// pipedJSON says how JSON is laid out in a pipe, where that is what a
// command prints there. jsonFlag is --json as the app mounts it.
func (p *llmsPage) pipedJSON(jsonFlag string, jsonOn bool) string {
	line := "- Piped"
	if p.l.Output.Pretty == PrettyAlways {
		line += ": JSON of the answer, indented over several lines"
		if jsonOn {
			line += "; " + jsonFlag + ": on one line"
		}
		return line
	}
	if jsonOn {
		line += " (or " + jsonFlag + ")"
	}
	return line + ": compact JSON of the answer"
}

// rootField says that the answer keeps its root field's name, "" where
// Output.Unwrap takes it off.
func (p *llmsPage) rootField() string {
	if IsTrue(p.l.Output.Unwrap) {
		return ""
	}
	line := "- JSON and YAML print the answer under its API field: {\"field\": ...}"
	if all, on := p.flag(FlagAll); on {
		line += " (the items of a run with " + all + " print alone)"
	}
	if jq, on := p.flag(FlagJQ); on {
		line += "; " + jq + " reads the value inside"
	}
	return line + ".\n"
}
