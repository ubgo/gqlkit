package commandgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The files the generator writes beside one for each top-level group.
const (
	mountFile     = "mount_gen.go"
	inputsFile    = "inputs_gen.go"
	documentsFile = "documents_gen.go"
	rootFile      = "root_gen.go"
	describeFile  = "describe.json"
	llmsFile      = commandspec.LlmsFile
)

// render writes the package: every file by name.
func (g *generator) render(*Model) (map[string][]byte, error) {
	p := g.settled
	written := map[string]*goFile{mountFile: p.mountFile(), typesFile: p.typesFile()}
	if len(p.objects)+len(p.enums) > 0 {
		written[inputsFile] = p.inputsFile()
	}
	if len(g.documents) > 0 {
		written[documentsFile] = p.documentsFile()
	}
	for _, group := range g.groupPaths() {
		p.group(p.fileOf(written, group+" "), group)
	}
	for _, c := range g.list.Commands {
		p.command(p.fileOf(written, c.Name), c)
	}
	files := map[string][]byte{}
	for _, name := range sortedKeys(written) {
		b, err := written[name].source()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		files[name] = b
	}
	about := p.describe()
	if commandspec.On(g.list.Agents.Describe) {
		files[describeFile] = about.json()
		if commandspec.On(g.list.Agents.LlmsTxt) {
			files[llmsFile] = []byte(about.llms())
		}
	}
	return files, nil
}

// fileOf is the file of a command: its top-level group's, or rootFile for one
// without a group.
func (p *plan) fileOf(files map[string]*goFile, command string) *goFile {
	name := rootFile
	if top, _, grouped := strings.Cut(command, " "); grouped {
		name = groupFile(top)
	}
	if files[name] == nil {
		files[name] = newGoFile(p.m.Package)
	}
	return files[name]
}

// groupFile is the file name of a top-level group. Go reads a name's start
// ("_") and capitals in its own way, so those go.
func groupFile(top string) string {
	name := strings.Trim(strings.NewReplacer("-", "_", ".", "_").Replace(strings.ToLower(top)), "_")
	file := name + "_gen.go"
	if name == "" || slices.Contains([]string{rootFile, mountFile, inputsFile, typesFile, documentsFile}, file) {
		return "group_" + name + "_gen.go"
	}
	return file
}
