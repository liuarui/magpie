package plugin

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/filememo"
)

// PrivacyLauncher is the command a plugin declares in magpie.privacyModels.
// Its model's local path is appended to Args. Only a plugin's package may
// declare the launcher; saved Options supply model versions and paths.
type PrivacyLauncher struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Version string   `json:"-"`
}

// PrivacyRuleCategory is one switch a privacyRules plugin adds under
// Settings › Privacy: its id in the plugin's list, what it is called, the
// label its launcher writes spans with, and the placeholder kind.
type PrivacyRuleCategory struct {
	ID      string    `json:"id"`
	Name    Localized `json:"name"`
	Summary Localized `json:"summary"`
	Label   string    `json:"label"`
	On      bool      `json:"on"`
}

// PrivacyRules is the rule pack a plugin declares in magpie.privacyRules:
// a launcher whose spans go under switches of its own, beside magpie's
// own categories. Its launcher reads no model files.
type PrivacyRulePack struct {
	Command    string                `json:"command"`
	Args       []string              `json:"args"`
	Name       Localized             `json:"name"`
	Categories []PrivacyRuleCategory `json:"categories"`
	Version    string                `json:"-"`
}

// Localized is a name written once or per language: "Silence", or
// {"en": "Silence", "zh": "静音"}. Pick takes the language's, then its
// base language's, then English, then the first in key order.
type Localized struct {
	Text map[string]string
}

func (l *Localized) UnmarshalJSON(b []byte) error {
	var text string
	if err := json.Unmarshal(b, &text); err == nil {
		l.Text = map[string]string{"en": text}
		return nil
	}
	return json.Unmarshal(b, &l.Text)
}

func (l Localized) Pick(lang string) string {
	if v := l.Text[lang]; v != "" {
		return v
	}
	if i := strings.IndexByte(lang, '-'); i > 0 {
		if v := l.Text[lang[:i]]; v != "" {
			return v
		}
	}
	if v := l.Text["en"]; v != "" {
		return v
	}
	keys := slices.Sorted(maps.Keys(l.Text))
	for _, k := range keys {
		if l.Text[k] != "" {
			return l.Text[k]
		}
	}
	return ""
}

// privacyManifest is the package.json fields privacy plugins declare.
type privacyManifest struct {
	Main    string          `json:"main"`
	Exports json.RawMessage `json:"exports"`
	Version string          `json:"version"`
	Magpie  struct {
		Privacy *PrivacyLauncher `json:"privacyModels"`
		Rules   *PrivacyRulePack `json:"privacyRules"`
	} `json:"magpie"`
}

func readPrivacyManifest(target, key string) (privacyManifest, error) {
	return onPath(target, key, func() (privacyManifest, error) {
		return filememo.Read(key, filepath.Join(target, "package.json"), func(data []byte) (privacyManifest, error) {
			var m privacyManifest
			err := json.Unmarshal(data, &m)
			return m, err
		})
	})
}

// PrivacyModels reads a plugin's launcher and whether it has no host entry.
// A plugin that declares privacyRules is a rule pack, not a model: its
// launcher is started for its categories, not shown in the model menu.
func PrivacyModels(target string) (*PrivacyLauncher, bool) {
	pkg, err := readPrivacyManifest(target, "privacy-models")
	if err != nil || pkg.Magpie.Privacy == nil || pkg.Magpie.Rules != nil || strings.TrimSpace(pkg.Magpie.Privacy.Command) == "" {
		return nil, false
	}
	launcher := *pkg.Magpie.Privacy
	launcher.Command = strings.TrimSpace(launcher.Command)
	launcher.Version = pkg.Version
	return &launcher, privacyOnly(pkg.Main, pkg.Exports)
}

// PrivacyRules reads the rule pack a plugin declares and whether it has no
// host entry.
func PrivacyRules(target string) (*PrivacyRulePack, bool) {
	pkg, err := readPrivacyManifest(target, "privacy-rules")
	if err != nil || pkg.Magpie.Rules == nil || strings.TrimSpace(pkg.Magpie.Rules.Command) == "" || len(pkg.Magpie.Rules.Categories) == 0 {
		return nil, false
	}
	rules := *pkg.Magpie.Rules
	rules.Command = strings.TrimSpace(rules.Command)
	rules.Version = pkg.Version
	return &rules, privacyOnly(pkg.Main, pkg.Exports)
}

func privacyOnly(main string, exports json.RawMessage) bool {
	return main == "" && (len(exports) == 0 || string(exports) == "null")
}
