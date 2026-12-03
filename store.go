package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"time"
)

// Alias is a single managed shell alias.
type Alias struct {
	Name        string    `json:"name"`
	Command     string    `json:"command"`
	Enabled     bool      `json:"enabled"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Store is the on-disk database of aliases.
type Store struct {
	Version int     `json:"version"`
	Aliases []Alias `json:"aliases"`

	path string
}

const storeVersion = 1

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+@%,-]*$`)

var reservedNames = map[string]bool{"alm": true, "command": true, "builtin": true, "alias": true, "unalias": true}

// validateName reports whether name is a safe, portable alias name.
func validateName(name string) error {
	if name == "" {
		return errors.New("alias name cannot be empty")
	}
	if !nameRe.MatchString(name) {
		return fmt.Errorf("invalid alias name %q (allowed: letters, digits and _ . + @ %% , - ; must not start with a symbol)", name)
	}
	if reservedNames[name] {
		return fmt.Errorf("%q is reserved and cannot be used as an alias name", name)
	}
	return nil
}

// storePath resolves where aliases are stored.
// Order: $ALM_FILE, $XDG_CONFIG_HOME/alm/aliases.json, then
// %APPDATA%\alm\aliases.json on Windows or ~/.config/alm/aliases.json elsewhere.
func storePath() (string, error) {
	if p := os.Getenv("ALM_FILE"); p != "" {
		return p, nil
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "alm", "aliases.json"), nil
	}
	if runtime.GOOS == "windows" {
		if d, err := os.UserConfigDir(); err == nil {
			return filepath.Join(d, "alm", "aliases.json"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "alm", "aliases.json"), nil
}

func loadStore() (*Store, error) {
	p, err := storePath()
	if err != nil {
		return nil, err
	}
	s := &Store{Version: storeVersion, path: p}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("corrupt store %s: %w", p, err)
	}
	s.path = p
	return s, nil
}

// Save writes the store atomically.
func (s *Store) Save() error {
	sort.Slice(s.Aliases, func(i, j int) bool { return s.Aliases[i].Name < s.Aliases[j].Name })
	s.Version = storeVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".aliases-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

func (s *Store) index(name string) int {
	for i := range s.Aliases {
		if s.Aliases[i].Name == name {
			return i
		}
	}
	return -1
}

// Get returns the alias with the given name, or nil.
func (s *Store) Get(name string) *Alias {
	if i := s.index(name); i >= 0 {
		return &s.Aliases[i]
	}
	return nil
}

// Set creates or updates an alias and enables it. It reports whether it was newly created.
func (s *Store) Set(name, command, desc string) (created bool, err error) {
	if err := validateName(name); err != nil {
		return false, err
	}
	if command == "" {
		return false, errors.New("alias command cannot be empty")
	}
	now := time.Now().UTC().Truncate(time.Second)
	if a := s.Get(name); a != nil {
		a.Command = command
		a.Enabled = true
		if desc != "" {
			a.Description = desc
		}
		a.UpdatedAt = now
		return false, nil
	}
	s.Aliases = append(s.Aliases, Alias{
		Name: name, Command: command, Enabled: true, Description: desc,
		CreatedAt: now, UpdatedAt: now,
	})
	return true, nil
}

// Remove deletes an alias entirely.
func (s *Store) Remove(name string) bool {
	i := s.index(name)
	if i < 0 {
		return false
	}
	s.Aliases = append(s.Aliases[:i], s.Aliases[i+1:]...)
	return true
}

// Rename moves an alias to a new name.
func (s *Store) Rename(from, to string) error {
	if err := validateName(to); err != nil {
		return err
	}
	a := s.Get(from)
	if a == nil {
		return fmt.Errorf("no alias named %q", from)
	}
	if s.Get(to) != nil {
		return fmt.Errorf("alias %q already exists", to)
	}
	a.Name = to
	a.UpdatedAt = time.Now().UTC().Truncate(time.Second)
	return nil
}

// Filter returns aliases matching the given state (sorted by name).
func (s *Store) Filter(f func(Alias) bool) []Alias {
	out := make([]Alias, 0, len(s.Aliases))
	for _, a := range s.Aliases {
		if f == nil || f(a) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func isEnabled(a Alias) bool  { return a.Enabled }
func isDisabled(a Alias) bool { return !a.Enabled }
