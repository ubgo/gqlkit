package commandgen

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// vet compiles the files in a temporary folder beside dir before they take
// the place of the old ones, so that a package that does not compile never
// lands. It stands beside dir to belong to the same module.
func (res *Result) vet(dir string) (err error) {
	parent := filepath.Dir(filepath.Clean(dir))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, "gqlkit-check-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	for _, name := range sortedKeys(res.Files) {
		if err := os.WriteFile(filepath.Join(tmp, name), res.Files[name], 0o600); err != nil {
			return err
		}
	}
	cmd := exec.Command("go", "vet", ".")
	cmd.Dir = tmp
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if len(out) == 0 {
		return fmt.Errorf("go vet of the generated package: %w", err)
	}
	return vetFault(string(out))
}

// missingModule is what the go command says of a package no module of the
// app's go.mod holds.
var missingModule = regexp.MustCompile(`no required module provides package ([^\s;:]+)|missing go\.sum entry for module providing package ([^\s;:]+)`)

// vetFault is what go vet said, or what to run where a module is missing.
func vetFault(out string) error {
	if m := missingModule.FindStringSubmatch(out); m != nil {
		return fmt.Errorf("the generated package needs a module go.mod does not have; nothing was written. Run:\n  go get %s", m[1]+m[2])
	}
	const most = 20
	lines := bytes.Split(bytes.TrimSpace([]byte(out)), []byte("\n"))
	if len(lines) > most {
		lines = append(lines[:most:most], fmt.Appendf(nil, "... and %d more lines", len(lines)-most))
	}
	return fmt.Errorf("the generated package does not compile; nothing was written:\n%s", strings.TrimSpace(string(bytes.Join(lines, []byte("\n")))))
}
