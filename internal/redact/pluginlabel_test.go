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
		Personal:    true,
		Kinds:       map[string]bool{cat: true},
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: cat}},
		ExtraModels: []PluginModel{{
			Kinds: map[string]PluginKind{"uscc": {Kind: "USCC", Cat: cat}},
			Model: func([]string) [][]Found {
				return [][]Found{{{Start: 3, End: 8, Label: "uscc", Score: 1}}}
			},
		}},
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

// A pack's span is read under its own labels: a label two packs share
// takes the switch of the pack that wrote it, not the other's; the local
// model's own label is never a pack's to write.
func TestPluginSpansKeepTheirLabels(t *testing.T) {
	pack := func(cat, label string, f Found) PluginModel {
		return PluginModel{
			Kinds: map[string]PluginKind{label: {Kind: label, Cat: cat}},
			Model: func([]string) [][]Found {
				return [][]Found{{f}}
			},
		}
	}
	o := Options{
		Personal: true,
		Kinds:    map[string]bool{"plugin:one:uscc": false, "plugin:two:uscc": true},
		PluginKinds: []PluginKind{
			{Kind: "USCC", Cat: "plugin:one:uscc"},
			{Kind: "USCC", Cat: "plugin:two:uscc"},
		},
		ExtraModels: []PluginModel{
			pack("plugin:one:uscc", "USCC", Found{Start: 3, End: 8, Label: "USCC", Score: 1}),
			pack("plugin:two:uscc", "USCC", Found{Start: 10, End: 13, Label: "USCC", Score: 1}),
		},
	}
	// the first pack's switch is off, the second's on: only its own span
	if out, _ := Mask("hi Alice, Bob", o); !strings.Contains(out, "Alice") || strings.Contains(out, "Bob") || !strings.Contains(out, "{{USCC_") {
		t.Fatalf("masked %q, want only the on pack's span", out)
	}
	// a pack that writes the local model's label finds nothing under it
	o.ExtraModels = []PluginModel{{
		Kinds: map[string]PluginKind{"USCC": {Kind: "USCC", Cat: "plugin:two:uscc"}},
		Model: func([]string) [][]Found {
			return [][]Found{{{Start: 3, End: 8, Label: "private_person", Score: 1}}}
		},
	}}
	if out, _ := Mask("hi Alice", o); out != "hi Alice" {
		t.Fatalf("the local model's label masked %q", out)
	}
}

// A built-in kind's own categories still apply when a plugin shares its
// label and is off: known values of it are masked as before.
func TestPluginLabelDoesNotTakeABuiltinKind(t *testing.T) {
	o := Options{
		Personal:    true,
		Kinds:       map[string]bool{"plugin:test:email": false},
		PluginKinds: []PluginKind{{Kind: "EMAIL", Cat: "plugin:test:email"}},
	}
	if !o.coversKind("EMAIL") {
		t.Fatal("a plugin's off label turned off the built-in kind")
	}
}

// A known value of a kind whose plugin is off is not a secret's: turning
// the plugin off stops re-masking it, as turning a built-in kind off does.
func TestPluginOffKindIsNotASecret(t *testing.T) {
	o := Options{
		Secrets:     true,
		Personal:    true,
		PluginKinds: []PluginKind{{Kind: "USCC", Cat: "plugin:test:uscc", Off: true}},
	}
	if o.coversKind("USCC") {
		t.Fatal("a known value of a plugin that is off is still masked")
	}
	// nor while personal data is off, with the plugin on
	o.Personal = false
	o.PluginKinds = []PluginKind{{Kind: "USCC", Cat: "plugin:test:uscc"}}
	if o.coversKind("USCC") {
		t.Fatal("a known value of a plugin is masked while personal data is off")
	}
	// a plugin that shares a secret's label can't turn secrets off
	o.Personal = true
	o.PluginKinds = []PluginKind{{Kind: "SECRET", Cat: "plugin:test:secret", Off: true}}
	if !o.coversKind("SECRET") {
		t.Fatal("a plugin's off label turned off the built-in secrets")
	}
}
