package commandgen

import "testing"

// gen is front with the names GroupVerb gives.
func gen(t *testing.T, sdl string, opts ...Option) (*Model, error) {
	t.Helper()
	return front(t, sdl, scalarless(), opts...)
}

// named names the app, as every list has it.
func named(m *Model) error { m.App.Name = "acme"; return nil }

func scalarless() Config { return Config{Naming: Naming{Command: GroupVerb()}} }
