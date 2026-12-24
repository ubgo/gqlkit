package commandgen

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// outFile is one generated file as it is written: its text before, to put
// back when a later file fails.
type outFile struct {
	*os.File
	data, old []byte
	// made says it was not there before; regular that it is no device or
	// pipe, which have no text to put back.
	made, regular bool
}

// write puts the files into dir, making it when it is missing: all of them,
// or none. Each is opened before the first is changed, and put back when a
// write fails. Files are written in place, so a linked one is followed and
// modes stay. Then the files of an earlier generation that are no longer
// written go.
func (res *Result) write(dir string) (err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stale, err := staleFiles(dir, res.Files)
	if err != nil {
		return err
	}
	names := sortedKeys(res.Files)
	var files []*outFile
	defer func() {
		for _, f := range files {
			if err != nil {
				err = errors.Join(err, f.restore())
			}
			if cerr := f.Close(); cerr != nil && err == nil {
				err = cerr
			}
		}
	}()
	for _, name := range names {
		f, err := openOut(filepath.Join(dir, name), res.Files[name])
		if err != nil {
			return err
		}
		files = append(files, f)
	}
	for _, f := range files {
		if err := f.put(f.data); err != nil {
			return err
		}
	}
	for _, name := range stale {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// staleFiles are the files in dir that an earlier generation wrote and this
// one does not: Go files that start with GeneratedHeader, and beside one of
// those the two pages the generated code embeds. A file of the app's own
// stays.
func staleFiles(dir string, files map[string][]byte) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var stale []string
	ours := false
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || filepath.Ext(name) != ".go" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if !bytes.HasPrefix(b, []byte(GeneratedHeader)) {
			continue
		}
		ours = true
		if _, now := files[name]; !now {
			stale = append(stale, name)
		}
	}
	for _, name := range []string{describeFile, llmsFile} {
		_, now := files[name]
		if _, err := os.Lstat(filepath.Join(dir, name)); ours && !now && err == nil {
			stale = append(stale, name)
		}
	}
	return stale, nil
}

// openOut opens a file to write data to, and reads what it holds.
func openOut(path string, data []byte) (*outFile, error) {
	_, statErr := os.Stat(path) // follows a link
	h, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	f := &outFile{File: h, data: data, made: errors.Is(statErr, os.ErrNotExist)}
	if st, err := h.Stat(); err == nil && st.Mode().IsRegular() {
		f.regular = true
		if f.old, err = io.ReadAll(h); err != nil {
			return nil, errors.Join(err, h.Close())
		}
	}
	return f, nil
}

// put makes text what the file holds. It is cut to its length last, so a
// full disk leaves the room of the old text to put it back.
func (f *outFile) put(text []byte) error {
	if !f.regular {
		_, err := f.Write(text)
		return err
	}
	if _, err := f.WriteAt(text, 0); err != nil {
		return err
	}
	return f.Truncate(int64(len(text)))
}

// restore puts back what the file held, or takes away one that was made.
func (f *outFile) restore() error {
	switch {
	case f.made:
		path, err := filepath.EvalSymlinks(f.Name()) // a link to nothing stays one
		if err != nil {
			return err
		}
		return os.Remove(path)
	case f.regular:
		return f.put(f.old)
	}
	return nil
}
