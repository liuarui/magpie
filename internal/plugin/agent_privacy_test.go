package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

// A plugin that only declares magpie.privacyRules has nothing for the host
// to load: its launcher runs in magpie, as a privacy model's does.
func TestPrivacyRulesAloneRunInMagpie(t *testing.T) {
	dir := t.TempDir()
	rules := `{"name":"rules-test","version":"1.0.0","magpie":{"privacyRules":{"command":"bin/detect","categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	if !InMagpieOnly(dir) {
		t.Fatal("a privacyRules-only plugin was left for the host to load")
	}
	if err := notPlugin(dir); err != nil {
		t.Fatalf("a privacyRules-only plugin was not accepted: %v", err)
	}
	// declaring privacyModels beside privacyRules keeps the rule pack, and
	// the package is still a plugin: magpie-privacy-cn declares both.
	both := t.TempDir()
	manifest := `{"name":"rules-both","version":"1.0.0","magpie":{"privacyModels":{"command":"bin/detect"},"privacyRules":{"command":"bin/detect","categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`
	if err := os.WriteFile(filepath.Join(both, "package.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if !InMagpieOnly(both) {
		t.Fatal("a package with privacyRules and privacyModels was left for the host to load")
	}
	if err := notPlugin(both); err != nil {
		t.Fatalf("a package with privacyRules and privacyModels was not accepted: %v", err)
	}
	// one with a host entry is the host's to load, its rules or not
	dir = t.TempDir()
	withMain := `{"name":"rules-with-main","version":"1.0.0","main":"index.mjs","magpie":{"privacyRules":{"command":"bin/detect","categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(withMain), 0o644); err != nil {
		t.Fatal(err)
	}
	if InMagpieOnly(dir) {
		t.Fatal("a plugin with main was left out of the host")
	}
}
