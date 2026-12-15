package redact

import (
	"strings"
	"testing"
)

// A rule plugin's span is masked only while its category is on, and its
// label is the placeholder kind the plugin declared.
func TestPluginCategorySwitch(t *testing.T) {
	cat := "plugin:test:uscc"
	o := Options{
		Personal: true,
		Kinds:    map[string]bool{cat: true},
		PluginKinds: map[string]PluginKind{
			"uscc": {Kind: "USCC", Cat: cat},
		},
		Model: func([]string) [][]Found {
			return [][]Found{{{Start: 3, End: 8, Label: "uscc", Score: 1}}}
		},
	}
	out, _ := Mask("hi Alice", o)
	if !strings.Contains(out, "{{USCC_") {
		t.Fatalf("masked %q, want a USCC placeholder", out)
	}
	o.Kinds[cat] = false
	out, _ = Mask("hi Alice", o)
	if out != "hi Alice" {
		t.Fatalf("the category off masked %q", out)
	}
}
