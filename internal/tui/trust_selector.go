package tui

import (
	"fmt"
	"path/filepath"

	"github.com/rcarmo/gi/internal/config"
)

func (c *chatTUI) openTrustSelector() {
	workspace := filepath.Clean(c.cfg.WorkspaceRoot)
	current, _, _ := config.ProjectTrust(workspace)
	status := "No saved decision"
	if current != nil {
		if *current {
			status = "Currently trusted"
		} else {
			status = "Currently untrusted"
		}
	}
	parent := filepath.Dir(workspace)
	options := []string{"Trust", "Do not trust"}
	if parent != workspace {
		options = append(options, fmt.Sprintf("Trust parent folder (%s)", parent))
	}
	options = append(options, "Trust (this session only)", "Do not trust (this session only)")
	c.openSelect(fmt.Sprintf("Project trust: %s\nOnly trusted project resources are eligible for reload and future Pi-equivalent configuration.", status), options, func(choice string) {
		var trusted bool
		var path = workspace
		switch choice {
		case "Trust":
			trusted = true
		case "Do not trust":
			trusted = false
		case "Trust (this session only)":
			c.projectTrust = new(true)
			c.appendTranscript("trust: this session trusts " + workspace)
			return
		case "Do not trust (this session only)":
			c.projectTrust = new(false)
			c.appendTranscript("trust: this session does not trust " + workspace)
			return
		default:
			path, trusted = parent, true
		}
		file, err := config.PersistProjectTrust(path, trusted)
		if err != nil {
			c.appendTranscript("error: could not save project trust: " + err.Error())
			return
		}
		c.projectTrust = &trusted
		c.appendTranscript(fmt.Sprintf("trust: %s saved for %s in %s", map[bool]string{true: "trusted", false: "untrusted"}[trusted], path, file))
	}, nil)
}
