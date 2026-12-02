package host

import (
	"errors"
	"testing"
)

func TestConfigSwitchApplied(t *testing.T) {
	opts := func(current any) []any {
		return []any{map[string]any{"id": "model", "currentValue": current}}
	}
	internal := &RPCError{Message: "Internal error: boom", Code: "internal_error"}

	cases := []struct {
		name      string
		err       error
		before    string
		requested string
		opts      []any
		want      bool
	}{
		{"applied before the error", internal, "old", "new", opts("new"), true},
		{"agent kept the old value", internal, "old", "new", opts("old"), false},
		{"already selected is not a switch", internal, "new", "new", opts("new"), false},
		{"other rpc code", &RPCError{Message: "Internal error", Code: "unknown"}, "old", "new", opts("new"), false},
		{"plain error", errors.New("Internal error"), "old", "new", opts("new"), false},
		{"empty requested value", internal, "old", "", opts(""), false},
		{"boolean option", internal, "false", "true", opts(true), true},
		{"numeric option", internal, "1", "3", opts(float64(3)), true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := configSwitchApplied(c.err, "model", c.before, c.requested, c.opts); got != c.want {
				t.Fatalf("configSwitchApplied() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestCurrentConfigOptionValueRendersScalars(t *testing.T) {
	opts := []any{
		map[string]any{"id": "model", "currentValue": "gpt-5"},
		map[string]any{"id": "thinking", "currentValue": true},
		map[string]any{"id": "budget", "currentValue": float64(3)},
		map[string]any{"id": "empty", "currentValue": nil},
	}
	for _, c := range []struct{ id, want string }{
		{"model", "gpt-5"},
		{"thinking", "true"},
		{"budget", "3"},
		{"empty", ""},
		{"missing", ""},
	} {
		if got := currentConfigOptionValue(c.id, opts); got != c.want {
			t.Fatalf("currentConfigOptionValue(%q) = %q, want %q", c.id, got, c.want)
		}
	}
}
