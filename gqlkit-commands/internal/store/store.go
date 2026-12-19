// Package store keeps saved logins and profiles: the token in the OS
// keychain (or a 0600 credentials file), profiles in profiles.json. Files
// are written by atomic rename with mode 0600 in a 0700 folder and refused
// on read when they are wider, owned by someone else, or a symlink.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/zalando/go-keyring"
)

// File names inside the config folder.
const (
	CredentialsFile = "credentials.json"
	ProfilesFile    = "profiles.json"
)

// Where a token was saved, for messages.
const (
	WhereKeychain = "keychain"
	WhereFile     = "file"
)

// ErrNotFound is returned when nothing is saved.
var ErrNotFound = errors.New("not found")

// UnsafeError is a credentials or profiles file that may not be read: a
// mode wider than 0600, another owner, or a symlink.
type UnsafeError struct {
	Path, Reason, Fix string
}

func (e *UnsafeError) Error() string {
	return fmt.Sprintf("%s %s; refusing to read it (%s)", e.Path, e.Reason, e.Fix)
}

// Keyring is the OS keychain, or a stand-in in tests.
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

// SystemKeyring is the OS keychain through go-keyring.
type SystemKeyring struct{}

// Get reads a secret; ErrNotFound when there is none.
func (SystemKeyring) Get(service, user string) (string, error) {
	s, err := keyring.Get(service, user)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	return s, err
}

// Set saves a secret.
func (SystemKeyring) Set(service, user, secret string) error {
	return keyring.Set(service, user, secret)
}

// Delete forgets a secret; ErrNotFound when there is none.
func (SystemKeyring) Delete(service, user string) error {
	err := keyring.Delete(service, user)
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// Store reads and writes saved logins and profiles.
type Store struct {
	Dir     string
	Mode    string // auth.store: auto, keychain, file
	Service string
	Keyring Keyring
}

// Account is the keychain account of a profile's login.
func Account(profile, host string) string { return profile + "@" + host }

// GetToken returns the saved token of a profile on a host and where it was.
func (s *Store) GetToken(profile, host string) (string, string, error) {
	acct := Account(profile, host)
	if s.Mode != commandspec.StoreFile && s.Keyring != nil {
		tok, err := s.Keyring.Get(s.Service, acct)
		if err == nil && tok != "" {
			return tok, WhereKeychain, nil
		}
		if s.Mode == commandspec.StoreKeychain {
			if err == nil || errors.Is(err, ErrNotFound) {
				return "", "", ErrNotFound
			}
			return "", "", err
		}
	}
	creds := map[string]string{}
	if err := ReadJSON(filepath.Join(s.Dir, CredentialsFile), &creds); err != nil {
		return "", "", err
	}
	if tok, ok := creds[acct]; ok && tok != "" {
		return tok, WhereFile, nil
	}
	return "", "", ErrNotFound
}

// SetToken saves a token: the keychain first (auto), else the file.
func (s *Store) SetToken(profile, host, token string) (string, error) {
	acct := Account(profile, host)
	if s.Mode != commandspec.StoreFile && s.Keyring != nil {
		err := s.Keyring.Set(s.Service, acct, token)
		if err == nil {
			return WhereKeychain, nil
		}
		if s.Mode == commandspec.StoreKeychain {
			return "", fmt.Errorf("save to the keychain: %w", err)
		}
	}
	if s.Mode == commandspec.StoreKeychain {
		return "", errors.New("no keychain on this machine (auth.store is \"keychain\")")
	}
	path := filepath.Join(s.Dir, CredentialsFile)
	creds := map[string]string{}
	if err := ReadJSON(path, &creds); err != nil && !errors.Is(err, ErrNotFound) {
		return "", err
	}
	creds[acct] = token
	return WhereFile, WriteJSON(path, creds)
}

// DeleteToken forgets a profile's token in both places.
func (s *Store) DeleteToken(profile, host string) error {
	acct := Account(profile, host)
	if s.Keyring != nil && s.Mode != commandspec.StoreFile {
		if err := s.Keyring.Delete(s.Service, acct); err != nil && !errors.Is(err, ErrNotFound) && s.Mode == commandspec.StoreKeychain {
			return err
		}
	}
	path := filepath.Join(s.Dir, CredentialsFile)
	creds := map[string]string{}
	if err := ReadJSON(path, &creds); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if _, ok := creds[acct]; !ok {
		return nil
	}
	delete(creds, acct)
	return WriteJSON(path, creds)
}

// Profiles is profiles.json: the current profile's name and every profile's
// fields ("host" plus the app's fields). It never holds a token.
type Profiles struct {
	Current  string                       `json:"current,omitempty"`
	Profiles map[string]map[string]string `json:"profiles"`
}

// LoadProfiles reads profiles.json; an absent file is empty.
func (s *Store) LoadProfiles() (*Profiles, error) {
	p := &Profiles{Profiles: map[string]map[string]string{}}
	err := ReadJSON(filepath.Join(s.Dir, ProfilesFile), p)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if p.Profiles == nil {
		p.Profiles = map[string]map[string]string{}
	}
	return p, nil
}

// SaveProfiles writes profiles.json.
func (s *Store) SaveProfiles(p *Profiles) error {
	return WriteJSON(filepath.Join(s.Dir, ProfilesFile), p)
}

// ReadJSON reads a private JSON file after the safety checks. A missing
// file is ErrNotFound.
func ReadJSON(path string, v any) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := CheckPrivate(path, fi); err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// WriteJSON writes v to path with mode 0600 by atomic rename, creating the
// folder with mode 0700.
func WriteJSON(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
