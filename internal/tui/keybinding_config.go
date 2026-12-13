package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	gotui "github.com/grindlemire/go-tui"
	"github.com/rcarmo/gi/internal/config"
)

type piKeyBindings struct {
	keys    map[string][]gotui.KeyMatcher
	loadErr error
}

func (k piKeys) matches(action string, fallback ...gotui.KeyMatcher) []gotui.KeyMatcher {
	if k.custom != nil {
		if keys, ok := k.custom.keys[action]; ok {
			return keys
		}
	}
	return fallback
}

func (k piKeys) primary(action string, fallback gotui.KeyMatcher) gotui.KeyMatcher {
	if keys := k.matches(action, fallback); len(keys) > 0 {
		return keys[0]
	}
	return fallback // A consumer with a singular Pi hint still needs a displayable default.
}

func (k piKeys) displayAction(action, fallback string) string {
	if k.custom == nil {
		return fallback
	}
	keys, ok := k.custom.keys[action]
	if !ok {
		return fallback
	}
	out := make([]string, 0, len(keys))
	for _, value := range keyBindingSource(k.customPath, action) {
		out = append(out, k.display(value))
	}
	return strings.Join(out, "/")
}

func (k piKeys) actionBindings(action string, handler func(gotui.KeyEvent), fallback ...gotui.KeyMatcher) []gotui.KeyBinding {
	keys := k.matches(action, fallback...)
	out := make([]gotui.KeyBinding, 0, len(keys))
	for _, key := range keys {
		out = append(out, gotui.OnFocused(key, handler))
	}
	return out
}

func (k piKeys) preemptBindings(action string, handler func(gotui.KeyEvent), fallback ...gotui.KeyMatcher) []gotui.KeyBinding {
	keys := k.matches(action, fallback...)
	out := make([]gotui.KeyBinding, 0, len(keys))
	for _, key := range keys {
		out = append(out, gotui.OnPreemptStop(key, handler))
	}
	return out
}

func (k piKeys) stopBindings(action string, handler func(gotui.KeyEvent), fallback ...gotui.KeyMatcher) []gotui.KeyBinding {
	keys := k.matches(action, fallback...)
	out := make([]gotui.KeyBinding, 0, len(keys))
	for _, key := range keys {
		out = append(out, gotui.OnStop(key, handler))
	}
	return out
}

func keyBindingSource(path, action string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	return decodePiKeyNames(values[action])
}

func decodePiKeyNames(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	return nil
}

func loadPiKeyBindings() piKeyBindings {
	path := config.UserConfigFile("keybindings.json")
	result := piKeyBindings{keys: map[string][]gotui.KeyMatcher{}}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			result.loadErr = err
		}
		return result
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		result.loadErr = fmt.Errorf("invalid keybindings file %s: %w", path, err)
		return result
	}
	for action, raw := range document {
		if action == "$schema" || !strings.HasPrefix(action, "tui.") && !strings.HasPrefix(action, "app.") {
			continue
		}
		names := decodePiKeyNames(raw)
		if names == nil && string(raw) != "null" {
			continue
		}
		matchers := make([]gotui.KeyMatcher, 0, len(names))
		for _, name := range names {
			matcher, err := parsePiKey(name)
			if err != nil {
				result.loadErr = fmt.Errorf("invalid keybindings file %s: %s: %w", path, action, err)
				return result
			}
			matchers = append(matchers, matcher)
		}
		result.keys[action] = matchers
	}
	return result
}

func reloadPiKeyBindings() error {
	loaded := loadPiKeyBindings()
	if loaded.loadErr != nil {
		defaultPiKeys.custom = nil
		defaultPiKeys.customPath = ""
		return loaded.loadErr
	}
	defaultPiKeys.custom = &loaded
	defaultPiKeys.customPath = config.UserConfigFile("keybindings.json")
	return nil
}

func parsePiKey(value string) (gotui.KeyMatcher, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(value)), "+")
	if len(parts) == 0 || parts[len(parts)-1] == "" {
		return nil, fmt.Errorf("invalid key %q", value)
	}
	name := parts[len(parts)-1]
	ctrl, alt, shift := false, false, false
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "ctrl":
			ctrl = true
		case "alt", "option":
			alt = true
		case "shift":
			shift = true
		default:
			return nil, fmt.Errorf("unknown modifier %q", part)
		}
	}
	apply := func(base gotui.Key) gotui.KeyMatcher {
		if ctrl && alt && shift {
			return base.Ctrl().Alt().Shift()
		}
		if ctrl && alt {
			return base.Ctrl().Alt()
		}
		if ctrl && shift {
			return base.Ctrl().Shift()
		}
		if alt && shift {
			return base.Alt().Shift()
		}
		if ctrl {
			return base.Ctrl()
		}
		if alt {
			return base.Alt()
		}
		if shift {
			return base.Shift()
		}
		return base
	}
	applyRune := func(spec gotui.RuneSpec) gotui.RuneSpec {
		if ctrl {
			spec = spec.Ctrl()
		}
		if alt {
			spec = spec.Alt()
		}
		if shift {
			spec = spec.Shift()
		}
		return spec
	}
	var key gotui.Key
	switch name {
	case "enter", "return":
		key = gotui.KeyEnter
	case "escape", "esc":
		key = gotui.KeyEscape
	case "tab":
		key = gotui.KeyTab
	case "backspace":
		key = gotui.KeyBackspace
	case "delete":
		key = gotui.KeyDelete
	case "left":
		key = gotui.KeyLeft
	case "right":
		key = gotui.KeyRight
	case "up":
		key = gotui.KeyUp
	case "down":
		key = gotui.KeyDown
	case "home":
		key = gotui.KeyHome
	case "end":
		key = gotui.KeyEnd
	case "pageup":
		key = gotui.KeyPageUp
	case "pagedown":
		key = gotui.KeyPageDown
	case "space":
		return applyRune(gotui.Rune(' ')), nil
	case "f1":
		key = gotui.KeyF1
	case "f2":
		key = gotui.KeyF2
	case "f3":
		key = gotui.KeyF3
	case "f4":
		key = gotui.KeyF4
	case "f5":
		key = gotui.KeyF5
	case "f6":
		key = gotui.KeyF6
	case "f7":
		key = gotui.KeyF7
	case "f8":
		key = gotui.KeyF8
	case "f9":
		key = gotui.KeyF9
	case "f10":
		key = gotui.KeyF10
	case "f11":
		key = gotui.KeyF11
	case "f12":
		key = gotui.KeyF12
	default:
		if utf8.RuneCountInString(name) != 1 {
			return nil, fmt.Errorf("invalid key %q", value)
		}
		r, _ := utf8.DecodeRuneInString(name)
		return applyRune(gotui.Rune(r)), nil
	}
	return apply(key), nil
}
