package tui

import (
	"testing"

	gotui "github.com/grindlemire/go-tui"
	"github.com/rcarmo/gi/internal/config"
)

func TestTrustSelectorPersistsPiCompatibleDecision(t *testing.T) {
	agent, workspace := t.TempDir(), t.TempDir()
	t.Setenv("GI_CODING_AGENT_DIR", agent)
	c := sessionTestChat(t)
	c.cfg.WorkspaceRoot = workspace
	c.handleCommand("/trust")
	if c.modelMenuKind != "select" || len(c.modelMenuChoices) < 3 {
		t.Fatalf("trust selector not open: kind=%s choices=%v", c.modelMenuKind, c.modelMenuChoices)
	}
	pressMenuKey(t, c.KeyMap(), gotui.KeyEvent{Key: gotui.KeyEnter})
	decision, file, err := config.ProjectTrust(workspace)
	if err != nil || decision == nil || !*decision {
		t.Fatalf("trust decision: %v file=%s err=%v", decision, file, err)
	}
	if file != config.UserConfigFile("trust.json") {
		t.Fatalf("saved file %q, want Pi/Gi resolved path %q", file, config.UserConfigFile("trust.json"))
	}
}
