package commandgen

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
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
// write fails. The Go file with the list is the last: the next run reads the
// changes from it, so a run that is killed before it still says what may break.
// Files are written in place, so a linked one is followed, modes stay, and a
// folder that takes no new files is enough where they all exist.
func (res *Result) write(dir string) (err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	names := sortedKeys(res.Files)
	if i := slices.IndexFunc(names, func(name string) bool {
		_, err := readList(res.Files[name])
		return filepath.Ext(name) == ".go" && err == nil
	}); i >= 0 {
		list := names[i]
		names = append(slices.Delete(names, i, i+1), list)
	}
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
	return nil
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
