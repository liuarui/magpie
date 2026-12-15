package pii

import (
	"crypto/sha256"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
)

const rulesStamp = "rules"

// ruleLabel is a valid placeholder kind: what goes in {{...}}.
var ruleLabel = lazyre.New(`^[A-Z][A-Z0-9_]{0,23}$`)

// RuleCategory is one switch a plugin's rule pack adds under
// Settings › Privacy, with the id its setting is saved under.
type RuleCategory struct {
	ID      string
	Name    plugin.Localized
	Summary plugin.Localized
	// Label is the span label the launcher writes, and the placeholder
	// kind it becomes.
	Label string
	On    bool
}

// RulePack is a plugin's own rules: a launcher whose spans go under its
// categories' switches, beside magpie's own, without being picked as the
// local model.
type RulePack struct {
	ID         string
	Name       plugin.Localized
	Categories []RuleCategory
	// Off is a pack whose plugin is turned off: its groups are hidden and
	// none of its categories is on.
	Off   bool
	model *externalModel
}

// Model is the pack's launcher as the masking pipeline asks it.
func (p *RulePack) Model() Model { return p.model }

// Generation is which build of the pack this is.
func (p *RulePack) Generation() string { return p.model.Generation() }

// Covers says any of the pack's categories is on.
func (p *RulePack) Covers(kinds map[string]bool) bool {
	if p.Off {
		return false
	}
	for _, c := range p.Categories {
		if on, ok := kinds[c.ID]; ok && on || !ok && c.On {
			return true
		}
	}
	return false
}

var rulePacks struct {
	sync.Mutex
	stamp string
	list  []*RulePack
}

func init() {
	// a pack turned off, updated or removed stops now, not at the next
	// request, as a local model's does (pluginmodels.go)
	plugin.OnChange(func() { RulePacks() })
}

// RulePacks are the rule packs the installed plugins declare, read again
// when the plugin store changes. One whose plugin is off stays listed
// (Off) so its kinds are still known, but it starts nothing and covers
// none of its categories.
func RulePacks() []*RulePack {
	rulePacks.Lock()
	stamp := plugin.ListStamp()
	if rulePacks.stamp == stamp {
		list := rulePacks.list
		rulePacks.Unlock()
		return list
	}
	previous := make(map[string]*RulePack, len(rulePacks.list))
	for _, p := range rulePacks.list {
		previous[p.ID] = p
	}
	var list []*RulePack
	for _, entry := range plugin.Load().Plugins {
		if p := rulesFromPlugin(entry); p != nil {
			p.Off = entry.Off
			if old := previous[p.ID]; old != nil && !p.Off && old.Generation() == p.Generation() {
				p.model = old.model
			}
			list = append(list, p)
		}
	}
	var stopped []*externalModel
	for id, old := range previous {
		kept := false
		for _, p := range list {
			if p.ID == id && p.model == old.model {
				kept = true
				break
			}
		}
		if !kept {
			old.model.retired.Store(true)
			stopped = append(stopped, old.model)
		}
	}
	rulePacks.stamp, rulePacks.list = stamp, list
	rulePacks.Unlock()
	for _, old := range stopped {
		old.Stop()
	}
	return list
}

func rulesFromPlugin(entry plugin.Entry) *RulePack {
	dir := plugin.Target(entry.Spec)
	rules, _ := plugin.PrivacyRules(dir)
	if rules == nil {
		return nil
	}
	command := rules.Command
	if !filepath.IsAbs(command) && strings.ContainsAny(command, `/\`) {
		var ok bool
		if command, ok = plugin.FileIn(dir, filepath.ToSlash(command)); !ok {
			log.Printf("privacy rules from %s: launcher must be a file in the plugin", entry.Spec)
			return nil
		}
	}
	pkg := plugin.Name(entry.Spec)
	var categories []RuleCategory
	seenID := map[string]bool{}
	seenLabel := map[string]bool{}
	for _, c := range rules.Categories {
		id := strings.TrimSpace(c.ID)
		label := strings.TrimSpace(c.Label)
		if !ruleLabel.MatchString(label) {
			log.Printf("privacy rules from %s: category %q's label is not a placeholder kind", entry.Spec, c.ID)
			continue
		}
		name := c.Name
		if name.Pick("en") == "" {
			name = plugin.Localized{Text: map[string]string{"en": label}}
		}
		if !privacyID.MatchString(id) || seenID[id] || seenLabel[label] {
			log.Printf("privacy rules from %s: invalid or duplicate category %q", entry.Spec, c.ID)
			continue
		}
		seenID[id], seenLabel[label] = true, true
		categories = append(categories, RuleCategory{
			ID: fmt.Sprintf("plugin:%s:%s", pkg, id), Name: name, Summary: c.Summary,
			Label: label, On: c.On,
		})
	}
	if len(categories) == 0 {
		return nil
	}
	owner := sha256.Sum256([]byte(pkg))
	packageRevision := rules.Version
	if plugin.IsGit(entry.Spec) {
		packageRevision += "@" + plugin.GitCommit(entry.Spec)
	}
	id := fmt.Sprintf("%s%x/rules", pluginModelPrefix, owner[:8])
	launch := externalLaunch{
		Command: command, Args: rules.Args, Dir: dir, WeightsStamp: rulesStamp,
		PackageRevision: packageRevision, Weightless: true,
	}
	m := newExternalModel(id, launch.generation(id), launch)
	name := rules.Name
	if name.Pick("en") == "" {
		name = plugin.Localized{Text: map[string]string{"en": pkg}}
	}
	m.setMetadata(name.Pick("en"), Floor)
	return &RulePack{ID: "plugin:" + pkg, Name: name, Categories: categories, model: m}
}
