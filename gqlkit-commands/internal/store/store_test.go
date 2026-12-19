package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// MemKeyring is an in-memory keyring for tests.
type memKeyring map[string]string

func (m memKeyring) Get(s, u string) (string, error) {
	if v, ok := m[s+"/"+u]; ok {
		return v, nil
	}
	return "", ErrNotFound
}
func (m memKeyring) Set(s, u, v string) error { m[s+"/"+u] = v; return nil }
func (m memKeyring) Delete(s, u string) error { delete(m, s+"/"+u); return nil }

// brokenKeyring fails every call, as on a machine with no keychain.
type brokenKeyring struct{}

func (brokenKeyring) Get(string, string) (string, error) { return "", errors.New("no keychain") }
func (brokenKeyring) Set(string, string, string) error   { return errors.New("no keychain") }
func (brokenKeyring) Delete(string, string) error        { return errors.New("no keychain") }

func TestKeychainFirst(t *testing.T) {
	t.Parallel()
	kr := memKeyring{}
	s := &Store{Dir: t.TempDir(), Mode: commandspec.StoreAuto, Service: "acme", Keyring: kr}
	where, err := s.SetToken("default", "https://api.example.com", "tok")
	if err != nil || where != WhereKeychain {
		t.Fatalf("where = %s, err = %v", where, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, CredentialsFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("credentials file written although the keychain worked")
	}
	tok, where, err := s.GetToken("default", "https://api.example.com")
	if tok != "tok" || where != WhereKeychain || err != nil {
		t.Fatalf("get = %q %q %v", tok, where, err)
	}
}

func TestFileFallback(t *testing.T) {
	t.Parallel()
	s := &Store{Dir: filepath.Join(t.TempDir(), "cfg"), Mode: commandspec.StoreAuto, Service: "acme", Keyring: brokenKeyring{}}
	where, err := s.SetToken("default", "h", "tok")
	if err != nil || where != WhereFile {
		t.Fatalf("where = %s, err = %v", where, err)
	}
	fi, err := os.Stat(filepath.Join(s.Dir, CredentialsFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, err = %v", fi.Mode(), err)
	}
	di, _ := os.Stat(s.Dir)
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode = %v", di.Mode())
	}
	tok, _, err := s.GetToken("default", "h")
	if tok != "tok" || err != nil {
		t.Fatalf("get = %q %v", tok, err)
	}
	if err := s.DeleteToken("default", "h"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.GetToken("default", "h"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err = %v", err)
	}
}

func TestKeychainModeRefusesFile(t *testing.T) {
	t.Parallel()
	s := &Store{Dir: t.TempDir(), Mode: commandspec.StoreKeychain, Service: "acme", Keyring: brokenKeyring{}}
	if _, err := s.SetToken("default", "h", "tok"); err == nil {
		t.Fatal("keychain mode fell back to the file")
	}
}

func TestUnsafeFilesRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	wide := filepath.Join(dir, "wide.json")
	if err := os.WriteFile(wide, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var v map[string]string
	var ue *UnsafeError
	if err := ReadJSON(wide, &v); !errors.As(err, &ue) || ue.Fix != "chmod 600 "+wide {
		t.Fatalf("0644: err = %v", err)
	}
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := ReadJSON(link, &v); !errors.As(err, &ue) {
		t.Fatalf("symlink: err = %v", err)
	}
	if err := ReadJSON(filepath.Join(dir, "none.json"), &v); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: err = %v", err)
	}
}
