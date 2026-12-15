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
