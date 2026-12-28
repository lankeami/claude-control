package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Issue #391: the virtual keyboard + textarea scroll behaviour has regressed
// repeatedly across desktop, phone and tablet. The repo must carry an
// explainer of why it is hard, linked from CLAUDE.md so future changes to
// the viewport code read it first.
func TestVirtualKeyboardScrollExplainerExists(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	data, err := os.ReadFile(filepath.Join(repoRoot, "docs", "virtual-keyboard-scroll.md"))
	if err != nil {
		t.Fatal("expected docs/virtual-keyboard-scroll.md to exist:", err)
	}
	doc := string(data)
	for _, want := range []string{
		"layout viewport",
		"visual viewport",
		"visualViewport",
		"interactive-widget",
		"Android Chrome",
		"iPadOS",
		"floating",
		"scrollIntoView",
		"feedback loop",
		"emulation",
		"Testing matrix",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("expected explainer to cover %q", want)
		}
	}

	claude, err := os.ReadFile(filepath.Join(repoRoot, "CLAUDE.md"))
	if err != nil {
		t.Fatal("failed to read CLAUDE.md:", err)
	}
	if !strings.Contains(string(claude), "docs/virtual-keyboard-scroll.md") {
		t.Error("expected CLAUDE.md to link docs/virtual-keyboard-scroll.md")
	}
}
