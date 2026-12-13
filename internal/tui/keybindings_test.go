package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	gotui "github.com/grindlemire/go-tui"
)

func TestPiCustomKeybindingsLoadAndDisable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GI_CODING_AGENT_DIR", dir)
	previous := defaultPiKeys
	t.Cleanup(func() { defaultPiKeys = previous })
	path := filepath.Join(dir, "keybindings.json")
	if err := os.WriteFile(path, []byte(`{"tui.editor.cursorLeft":["alt+h","left"],"tui.editor.undo":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reloadPiKeyBindings(); err != nil {
		t.Fatal(err)
	}
	m := newMultilineInput(30, "", func(string) {}, nil)
	m.Focus()
	m.SetText("abc")
	pressEditorKey(t, m, gotui.KeyEvent{Key: gotui.KeyRune, Rune: 'h', Mod: gotui.ModAlt})
	if m.cursorPos != 2 {
		t.Fatalf("custom left cursor=%d, want 2", m.cursorPos)
	}
	pressEditorKey(t, m, gotui.KeyEvent{Key: gotui.KeyRune, Rune: 'u', Mod: gotui.ModCtrl})
	if len(defaultPiKeys.matches("tui.editor.undo", gotui.KeyCtrlZ)) != 0 {
		t.Fatal("[] did not disable undo")
	}
	if err := os.WriteFile(path, []byte(`{"broken":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reloadPiKeyBindings(); err == nil || !strings.Contains(err.Error(), "invalid keybindings file") {
		t.Fatalf("malformed config not diagnosed: %v", err)
	}
}
