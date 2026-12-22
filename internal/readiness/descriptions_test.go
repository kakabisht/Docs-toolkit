package readiness

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kakabisht/Docs-toolkit/internal/graph"
)

// A description that only puts the title into one template tells an agent
// nothing the title doesn't: when most pages have one, the check fails.
func TestTemplatedDescriptions(t *testing.T) {
	g := &graph.Graph{Source: "lumen"}
	titles := []string{"Install", "Configure", "Basics", "Operators", "Functions", "Storage"}
	for i, title := range titles {
		desc := "Lumen project documentation for " + title
		if i == 0 {
			desc = "How to install Lumen on Linux, macOS and Windows, and check that it runs."
		}
		g.Nodes = append(g.Nodes, &graph.Node{Key: fmt.Sprintf("/docs/%d", i), Title: title, Description: desc, Format: "markdown"})
	}
	g.Analyze()
	var c Check
	for _, x := range GraphChecks(g, nil, Options{}) {
		if x.ID == "page-descriptions" {
			c = x
		}
	}
	if c.Status != Fail || !strings.Contains(c.Message, "Lumen project documentation for {title}") {
		t.Errorf("page-descriptions: %s: %s", c.Status, c.Message)
	}
	if c.Score > 0.2 {
		t.Errorf("score %.2f: 5 of 6 descriptions say nothing", c.Score)
	}
}
