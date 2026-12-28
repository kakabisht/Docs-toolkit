package crawl

import (
	"github.com/kakabisht/Docs-toolkit/internal/finding"
	"github.com/kakabisht/Docs-toolkit/internal/model"
)

// splitScripted takes the pages that have no content until a script runs out
// of pages. docsbot doesn't run JavaScript, so it knows no more about them
// than that they exist: they become link targets that aren't checked (D24),
// and are listed in s.Scripted. It returns the pages that are left, in order.
func (s *Site) splitScripted(pages []*model.Page) []*model.Page {
	var rest []*model.Page
	for _, p := range pages {
		if !p.NeedsScript || p.Err != "" {
			rest = append(rest, p)
			continue
		}
		p.NotChecked = "has no content without JavaScript"
		s.Scripted = append(s.Scripted, p.URL)
		s.targets = append(s.targets, p)
	}
	return rest
}

// ScriptedNote says how many pages have no content without JavaScript and so
// aren't scored, with the first few, or "" when none do.
func (s *Site) ScriptedNote() string { return finding.ScriptedNote(s.Scripted) }
