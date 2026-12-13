package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// ProjectTrust reads Pi's nearest saved cwd decision. Parents may trust a
// whole tree; the first ancestor entry wins.
func ProjectTrust(cwd string) (*bool, string, error) {
	path, err := filepath.Abs(cwd)
	if err != nil {
		return nil, "", err
	}
	path = filepath.Clean(path)
	file := UserConfigFile("trust.json")
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, file, nil
	}
	if err != nil {
		return nil, file, err
	}
	values := map[string]bool{}
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, file, err
	}
	for current := path; ; current = filepath.Dir(current) {
		if decision, ok := values[current]; ok {
			v := decision
			return &v, file, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	return nil, file, nil
}

// PersistProjectTrust updates the Pi-compatible per-cwd boolean map atomically.
func PersistProjectTrust(cwd string, trusted bool) (string, error) {
	path, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	path = filepath.Clean(path)
	file := UserConfigFile("trust.json")
	values := map[string]bool{}
	if raw, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(raw, &values); err != nil {
			return file, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return file, err
	}
	values[path] = trusted
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	ordered := map[string]bool{}
	for _, key := range keys {
		ordered[key] = values[key]
	}
	raw, err := json.MarshalIndent(ordered, "", "  ")
	if err != nil {
		return file, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return file, err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return file, err
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return file, err
	}
	return file, nil
}

// EffectiveProjectTrust combines a saved path decision with the Pi default.
// Ask currently permits the workspace after the user has launched Gi explicitly;
// the /trust selector records a durable decision without silently broadening it.
func EffectiveProjectTrust(cwd string) bool {
	decision, _, err := ProjectTrust(cwd)
	if err == nil && decision != nil {
		return *decision
	}
	var settings piSettings
	if readJSON(UserConfigFile("settings.json"), &settings) == nil {
		return settings.DefaultProjectTrust != "never"
	}
	return true
}
