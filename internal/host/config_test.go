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

func TestThoughtConfigHelpersAndExtractors(t *testing.T) {
	opts := []any{
		map[string]any{
			"id":           "model",
			"category":     "model",
			"currentValue": "claude-sonnet-4",
			"options": []any{
				map[string]any{
					"group": "anthropic",
					"name":  "Anthropic",
					"options": []any{
						map[string]any{"value": "claude-sonnet-4", "name": "Claude Sonnet 4"},
					},
				},
			},
		},
		map[string]any{
			"id":           "reasoning_effort",
			"category":     "thought_level",
			"currentValue": "medium",
			"options": []any{
				map[string]any{"value": "low", "name": "Low"},
				map[string]any{"value": "medium", "name": "Medium"},
				map[string]any{"value": "high", "name": "High"},
			},
		},
	}

	if !isThoughtConfigOption("reasoning_effort", opts) {
		t.Fatal("expected reasoning_effort to be detected as thought config option")
	}
	if isThoughtConfigOption("model", opts) {
		t.Fatal("model must not be detected as thought config option")
	}
	if got := resolveThoughtConfigID(opts, "thought_level"); got != "reasoning_effort" {
		t.Fatalf("resolveThoughtConfigID fallback = %q, want reasoning_effort", got)
	}
	if got := resolveThoughtConfigID(opts, ""); got != "reasoning_effort" {
		t.Fatalf("resolveThoughtConfigID empty pref = %q, want reasoning_effort", got)
	}

	mv, ml := extractModelFromConfigOptions(opts, "")
	if mv != "claude-sonnet-4" || ml != "Claude Sonnet 4 · Anthropic" {
		t.Fatalf("extractModelFromConfigOptions = (%q, %q), want (claude-sonnet-4, Claude Sonnet 4 · Anthropic)", mv, ml)
	}
	tv, tl := extractThoughtFromConfigOptions(opts, "high")
	if tv != "high" || tl != "High" {
		t.Fatalf("extractThoughtFromConfigOptions = (%q, %q), want (high, High)", tv, tl)
	}
}
