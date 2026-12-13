package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rcarmo/gi/internal/skills"
)

type RuntimeConfig struct {
	// File-backed configurations can be refreshed at a generation boundary.
	// Configurations constructed without Load remain authoritative.
	fileBacked           bool
	WorkspaceRoot        string             `json:"workspace_root"`
	JavaScriptRuntime    string             `json:"javascript_runtime,omitempty"`
	AssistantName        string             `json:"assistant_name"`
	AssistantAvatar      string             `json:"assistant_avatar"`
	UserName             string             `json:"user_name"`
	UserAvatar           string             `json:"user_avatar"`
	UserAvatarBackground string             `json:"user_avatar_background"`
	DefaultProvider      string             `json:"default_provider"`
	DefaultModel         string             `json:"default_model"`
	DefaultThinkingLevel string             `json:"default_thinking_level"`
	EnabledModels        []string           `json:"enabled_models"`
	Agents               AgentsConfig       `json:"agents"`
	Session              SessionConfig      `json:"session"`
	Routing              ModelRoutingConfig `json:"routing"`
	MaxIterations        int                `json:"max_iterations"`
	ScrollbackLimit      int                `json:"scrollback_limit"`
	TUIHistoryLimit      int                `json:"tui_history_limit"`
	TUIClipboardMode     string             `json:"tui_clipboard_mode"`
	SteeringMode         string             `json:"steering_mode,omitempty"`
	FollowUpMode         string             `json:"follow_up_mode,omitempty"`
	DoubleEscapeAction   string             `json:"double_escape_action,omitempty"`
	DefaultProjectTrust  string             `json:"default_project_trust,omitempty"`
	// EnabledModelsConfigured reports an effective model shortlist, including
	// gi's built-in defaults. An explicit empty enabledModels disables scoping.
	EnabledModelsConfigured bool `json:"-"`
	// Transport is Pi's transport preference; project settings override user settings.
	Transport string `json:"transport"`
	// TUIWheelScrollLines is Pi's fullscreenWheelScrollLines; 0 means "auto".
	TUIWheelScrollLines int `json:"tui_wheel_scroll_lines"`
	EditorPaddingX      int `json:"editor_padding_x,omitempty"`
	// DisableOutputPadding represents Pi outputPad: 0. The default is one cell.
	DisableOutputPadding   bool `json:"disable_output_padding,omitempty"`
	AutocompleteMaxVisible int  `json:"autocomplete_max_visible,omitempty"`
	// Theme is Pi's theme setting (project settings.json, else global).
	Theme string `json:"theme,omitempty"`
	// TUIMode is Pi's tuiMode setting (project, else global); the -tui-mode
	// flag overrides it.
	TUIMode                string `json:"tui_mode,omitempty"`
	FullscreenExitOutput   string `json:"fullscreen_exit_output,omitempty"`
	FullscreenCopyOnSelect bool   `json:"fullscreen_copy_on_select,omitempty"`
	FullscreenScrollbar    string `json:"fullscreen_scrollbar,omitempty"`
	ShowTerminalProgress   bool   `json:"show_terminal_progress,omitempty"`
	// ModelCatalogURL is the user setting modelCatalogUrl: the base URL of
	// Pi's model catalogue service (Pi always uses https://pi.dev); empty: gi
	// does not refresh models-store.json.
	ModelCatalogURL string `json:"model_catalog_url,omitempty"`
	// ExternalEditor is Pi's externalEditor setting (project, else user).
	ExternalEditor string `json:"external_editor,omitempty"`
	// ShellPath is Pi's shellPath setting (project, else user): the shell
	// the agent's shell tool runs instead of the detected one.
	ShellPath string `json:"shell_path,omitempty"`
	// HideThinkingBlock is Pi's hideThinkingBlock: thinking shows as a
	// "Thinking..." label (project setting, else user).
	HideThinkingBlock bool `json:"hide_thinking_block,omitempty"`
	// QuietStartup is Pi's quietStartup: "" (false: header and loaded
	// resources), "true" (neither) or "header" (header only).
	QuietStartup string `json:"quiet_startup,omitempty"`
	// TreeFilterMode is Pi's treeFilterMode: /tree's initial filter
	// (default, no-tools, user-only, labeled-only or all).
	TreeFilterMode string `json:"tree_filter_mode,omitempty"`
	// BranchSummaryReserveTokens and BranchSummarySkipPrompt are Pi's
	// branchSummary.reserveTokens and branchSummary.skipPrompt (/tree).
	BranchSummaryReserveTokens int  `json:"branch_summary_reserve_tokens,omitempty"`
	BranchSummarySkipPrompt    bool `json:"branch_summary_skip_prompt,omitempty"`
	// DefaultToolsLayers are Pi's defaultTools lists, user then project.
	DefaultToolsLayers [][]string `json:"default_tools_layers,omitempty"`
	// ExtensionsLayers are Pi's extensions lists, user then project.
	ExtensionsLayers [][]string `json:"extensions_layers,omitempty"`
	// Codemode is Pi's codemode settings (project values override user ones).
	Codemode       CodemodeSettings       `json:"codemode"`
	Compaction     CompactionSettings     `json:"compaction"`
	Retry          ProviderRetrySettings  `json:"retry"`
	Hooks          HookSettings           `json:"hooks"`
	Peering        PeeringSettings        `json:"peering"`
	Passkeys       PasskeySettings        `json:"passkeys"`
	InboundWork    InboundWorkSettings    `json:"inbound_work"`
	WorkspaceIndex WorkspaceIndexSettings `json:"workspace_index"`
	// VNC is disabled without operator-configured targets or direct opt-in.
	VNCTargets     []VNCTarget `json:"vnc_targets,omitempty"`
	VNCAllowDirect bool        `json:"vnc_allow_direct,omitempty"`
	// SystemPrompt, when set, replaces gi's default preamble, tools, rules
	// and docs sections (Pi's customPrompt).
	SystemPrompt string `json:"-"`
	// ContextFiles are the instructions files for the prompt (Pi's
	// loadProjectContextFiles).
	ContextFiles []ContextFile    `json:"-"`
	Discovery    skills.Discovery `json:"-"`
}

type VNCTarget struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

type piclawConfig struct {
	Assistant struct {
		AssistantName   string `json:"assistantName"`
		AssistantAvatar string `json:"assistantAvatar"`
	} `json:"assistant"`
	User struct {
		UserName             string `json:"userName"`
		UserAvatar           string `json:"userAvatar"`
		UserAvatarBackground string `json:"userAvatarBackground"`
	} `json:"user"`
}

type CompactionSettings struct {
	Enabled          bool   `json:"enabled"`
	ContextWindow    int    `json:"context_window"`
	ReserveTokens    int    `json:"reserve_tokens"`
	KeepRecentTokens int    `json:"keep_recent_tokens"`
	ThresholdTokens  int    `json:"threshold_tokens"`
	Strategy         string `json:"strategy"`
}

type HookSettings struct {
	TimeoutMS int    `json:"timeout_ms"`
	OnError   string `json:"on_error"`
	OnTimeout string `json:"on_timeout"`
}

type PasskeySettings struct {
	RPID    string   `json:"rp_id"`
	Origins []string `json:"origins"`
}

type PeeringSettings struct {
	Enabled         bool   `json:"enabled"`
	Hostname        string `json:"hostname"`
	StateDir        string `json:"state_dir"`
	AuthKeyEnv      string `json:"auth_key_env"`
	AuthKeyKeychain string `json:"auth_key_keychain"`
}

type InboundWorkSettings struct {
	Enabled    bool   `json:"enabled"`
	IntervalMS int    `json:"interval_ms"`
	BatchSize  int    `json:"batch_size"`
	WorkerID   string `json:"worker_id"`
	LeaseTTLMS int    `json:"lease_ttl_ms"`
}

// WorkspaceIndexSettings is startup-only. Extra roots are required unless
// listed explicitly as optional; the built-in notes and .pi/skills roots are
// always optional. Validation is performed when resolving an index scope.
type WorkspaceIndexSettings struct {
	ExtraRoots      []string `json:"extraRoots"`
	ExtraExtensions []string `json:"extraExtensions"`
	OptionalRoots   []string `json:"optionalRoots"`
}

type piSettings struct {
	DefaultTools []string          `json:"defaultTools"`
	Extensions   []string          `json:"extensions"`
	Codemode     *CodemodeSettings `json:"codemode"`
	// Theme is Pi's theme setting: a theme name ("dark", "light", custom) or
	// an auto pair "light/dark" resolved by the terminal's detected scheme.
	Theme string `json:"theme"`
	// TUIMode is Pi's tuiMode: "fullscreen" (default) or "regular".
	TUIMode                string `json:"tuiMode"`
	FullscreenExitOutput   string `json:"fullscreenExitOutput"`
	FullscreenCopyOnSelect *bool  `json:"fullscreenCopyOnSelect"`
	FullscreenScrollbar    string `json:"fullscreenScrollbar"`
	Terminal               struct {
		ShowTerminalProgress *bool `json:"showTerminalProgress"`
	} `json:"terminal"`
	// ExternalEditor is Pi's externalEditor (Ctrl+G).
	ExternalEditor string `json:"externalEditor"`
	ShellPath      string `json:"shellPath"`
	// HideThinkingBlock is Pi's hideThinkingBlock (Ctrl+T toggles it).
	HideThinkingBlock *bool `json:"hideThinkingBlock"`
	// ModelCatalogURL is gi's modelCatalogUrl (user settings only).
	ModelCatalogURL string `json:"modelCatalogUrl"`
	// QuietStartup is Pi's quietStartup: false, true or "header".
	QuietStartup json.RawMessage `json:"quietStartup"`
	// TreeFilterMode is Pi's treeFilterMode: /tree's initial filter.
	// BranchSummary is Pi's branchSummary: reserveTokens and skipPrompt.
	BranchSummary        *piBranchSummary `json:"branchSummary"`
	TreeFilterMode       string           `json:"treeFilterMode"`
	SteeringMode         string           `json:"steeringMode"`
	FollowUpMode         string           `json:"followUpMode"`
	DoubleEscapeAction   string           `json:"doubleEscapeAction"`
	DefaultProjectTrust  string           `json:"defaultProjectTrust"`
	DefaultProvider      string           `json:"defaultProvider"`
	JavaScriptRuntime    string           `json:"javascriptRuntime"`
	DefaultModel         string           `json:"defaultModel"`
	DefaultThinkingLevel string           `json:"defaultThinkingLevel"`
	Transport            string           `json:"transport"`
	Websockets           *bool            `json:"websockets"` // Pi's legacy transport setting
	EnabledModels        []string         `json:"enabledModels"`
	MaxIterations        int              `json:"maxIterations"`
	TUIScrollbackLimit   int              `json:"tuiScrollbackLimit"`
	TUIHistoryLimit      int              `json:"tuiHistoryLimit"`
	TUIClipboardMode     string           `json:"tuiClipboardMode"`
	// Pi's fullscreenWheelScrollLines: a number of lines, or "auto".
	OutputPad                  *int                   `json:"outputPad"`
	EditorPaddingX             *int                   `json:"editorPaddingX"`
	AutocompleteMaxVisible     *int                   `json:"autocompleteMaxVisible"`
	FullscreenWheelScrollLines any                    `json:"fullscreenWheelScrollLines"`
	Compaction                 CompactionSettings     `json:"compaction"`
	Retry                      ProviderRetrySettings  `json:"retry"`
	Hooks                      HookSettings           `json:"hooks"`
	Peering                    PeeringSettings        `json:"peering"`
	Passkeys                   PasskeySettings        `json:"passkeys"`
	InboundWork                *InboundWorkSettings   `json:"inboundWork"`
	WorkspaceIndex             WorkspaceIndexSettings `json:"workspaceIndex"`
	Agents                     AgentsConfig           `json:"agents"`
	Session                    SessionConfig          `json:"session"`
	Routing                    ModelRoutingConfig     `json:"routing"`
}

type piBranchSummary struct {
	ReserveTokens *int  `json:"reserveTokens"`
	SkipPrompt    *bool `json:"skipPrompt"`
}

// apply sets the branch summary settings it has (project over global).
func (b *piBranchSummary) apply(cfg *RuntimeConfig) {
	if b == nil {
		return
	}
	if b.ReserveTokens != nil {
		cfg.BranchSummaryReserveTokens = *b.ReserveTokens
	}
	if b.SkipPrompt != nil {
		cfg.BranchSummarySkipPrompt = *b.SkipPrompt
	}
}

// ForGeneration reloads a configuration produced by Load without mutating an
// engine's shared configuration. Configs constructed without Load remain static.
func (c RuntimeConfig) ForGeneration() (RuntimeConfig, error) {
	if !c.fileBacked {
		return c, nil
	}
	var readErr error
	fresh := loadRuntimeConfig(c.WorkspaceRoot, func(path string, out any) error {
		err := readJSON(path, out)
		if err != nil && !errors.Is(err, os.ErrNotExist) && readErr == nil {
			readErr = fmt.Errorf("read current generation settings %s: %w", path, err)
		}
		return err
	})
	if readErr != nil {
		return RuntimeConfig{}, readErr
	}
	return fresh, nil
}

func Load(workspaceRoot string) RuntimeConfig {
	return loadRuntimeConfig(workspaceRoot, readJSON)
}

func loadRuntimeConfig(workspaceRoot string, readSettings func(string, any) error) RuntimeConfig {
	workspaceRoot = strings.TrimSpace(workspaceRoot)
	if workspaceRoot == "" {
		workspaceRoot = DefaultWorkspaceRoot()
	}
	cfg := RuntimeConfig{fileBacked: true, WorkspaceRoot: workspaceRoot, FullscreenCopyOnSelect: true, Compaction: CompactionSettings{Enabled: true}, InboundWork: InboundWorkSettings{Enabled: true}}
	var projectTools, projectExtensions []string
	var projectCodemode *CodemodeSettings
	var projectHideThinking *bool
	var projectBranchSummary *piBranchSummary
	var pc piclawConfig
	if err := readSettings(filepath.Join(workspaceRoot, ".piclaw", "config.json"), &pc); err == nil {
		cfg.AssistantName = pc.Assistant.AssistantName
		cfg.AssistantAvatar = pc.Assistant.AssistantAvatar
		cfg.UserName = pc.User.UserName
		cfg.UserAvatar = pc.User.UserAvatar
		cfg.UserAvatarBackground = pc.User.UserAvatarBackground
	}
	var ps piSettings
	projectSettingsPath := ProjectConfigFile(workspaceRoot, "settings.json")
	projectSettingsLoaded := EffectiveProjectTrust(workspaceRoot) && readSettings(projectSettingsPath, &ps) == nil
	if projectSettingsLoaded {
		cfg.JavaScriptRuntime = strings.TrimSpace(ps.JavaScriptRuntime)
		cfg.DefaultProvider = ps.DefaultProvider
		cfg.DefaultModel = ps.DefaultModel
		cfg.DefaultThinkingLevel = ps.DefaultThinkingLevel
		cfg.Transport = piTransport(ps)
		if ps.EnabledModels != nil {
			cfg.EnabledModels = append([]string{}, ps.EnabledModels...)
		}
		cfg.MaxIterations = ps.MaxIterations
		cfg.ScrollbackLimit = ps.TUIScrollbackLimit
		cfg.TUIHistoryLimit = ps.TUIHistoryLimit
		cfg.TUIClipboardMode = normalizeClipboardMode(ps.TUIClipboardMode)
		cfg.TUIWheelScrollLines = wheelScrollLines(ps.FullscreenWheelScrollLines)
		cfg.Compaction = ps.Compaction
		cfg.Retry = ps.Retry
		cfg.Hooks = ps.Hooks
		cfg.Peering = ps.Peering
		cfg.Passkeys = ps.Passkeys
		if ps.InboundWork != nil {
			cfg.InboundWork = *ps.InboundWork
		}
		cfg.Agents = ps.Agents
		cfg.Session = ps.Session
		cfg.Routing = ps.Routing
		cfg.WorkspaceIndex = ps.WorkspaceIndex
		cfg.Theme = strings.TrimSpace(ps.Theme)
		cfg.TUIMode = strings.TrimSpace(ps.TUIMode)
		cfg.FullscreenExitOutput = normalizeFullscreenExitOutput(ps.FullscreenExitOutput)
		cfg.FullscreenScrollbar = normalizeFullscreenScrollbar(ps.FullscreenScrollbar)
		if ps.Terminal.ShowTerminalProgress != nil {
			cfg.ShowTerminalProgress = *ps.Terminal.ShowTerminalProgress
		}
		if ps.FullscreenCopyOnSelect != nil {
			cfg.FullscreenCopyOnSelect = *ps.FullscreenCopyOnSelect
		}
		cfg.ExternalEditor = strings.TrimSpace(ps.ExternalEditor)
		cfg.ShellPath = strings.TrimSpace(ps.ShellPath)
		cfg.QuietStartup = parseQuietStartup(ps.QuietStartup)
		cfg.TreeFilterMode = strings.TrimSpace(ps.TreeFilterMode)
		cfg.SteeringMode = normalizeQueueMode(ps.SteeringMode)
		cfg.FollowUpMode = normalizeQueueMode(ps.FollowUpMode)
		cfg.DoubleEscapeAction = normalizeDoubleEscape(ps.DoubleEscapeAction)
		cfg.DefaultProjectTrust = normalizeProjectTrust(ps.DefaultProjectTrust)
		projectTools, projectExtensions, projectCodemode = ps.DefaultTools, ps.Extensions, ps.Codemode
		projectHideThinking = ps.HideThinkingBlock
		projectBranchSummary = ps.BranchSummary
	}
	if raw := os.Getenv("GI_WEB_VNC_TARGETS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg.VNCTargets); err != nil {
			cfg.VNCTargets = nil
		}
	}
	cfg.VNCAllowDirect = os.Getenv("GI_WEB_VNC_ALLOW_DIRECT") == "true"
	applyGlobalPiSettings(&cfg, readSettings)
	if ps.AutocompleteMaxVisible != nil {
		cfg.AutocompleteMaxVisible = min(20, max(3, *ps.AutocompleteMaxVisible))
	}
	if ps.EditorPaddingX != nil {
		cfg.EditorPaddingX = max(0, *ps.EditorPaddingX)
	}
	if ps.OutputPad != nil {
		cfg.DisableOutputPadding = *ps.OutputPad == 0
	}
	projectBranchSummary.apply(&cfg)
	if projectHideThinking != nil {
		cfg.HideThinkingBlock = *projectHideThinking
	}
	// Project settings apply on top of the user's (Pi).
	if projectTools != nil {
		cfg.DefaultToolsLayers = append(cfg.DefaultToolsLayers, projectTools)
	}
	if projectExtensions != nil {
		cfg.ExtensionsLayers = append(cfg.ExtensionsLayers, projectExtensions)
	}
	if projectCodemode != nil {
		if projectCodemode.Mode != "" {
			cfg.Codemode.Mode = projectCodemode.Mode
		}
		if projectCodemode.InlineBudget != nil {
			cfg.Codemode.InlineBudget = projectCodemode.InlineBudget
		}
	}
	if EffectiveProjectTrust(workspaceRoot) {
		if discovery, err := skills.Discover(workspaceRoot); err == nil {
			cfg.Discovery = discovery
		}
	}
	if cfg.AssistantName == "" {
		cfg.AssistantName = "Gi"
	}
	if cfg.UserName == "" {
		cfg.UserName = "User"
	}
	if strings.TrimSpace(cfg.DefaultProvider) == "" {
		cfg.DefaultProvider = "opencode-zen"
	}
	// Preserve startup model selection independently of the default shortlist.
	if cfg.DefaultModel == "" {
		if len(cfg.EnabledModels) > 0 {
			cfg.DefaultModel = cfg.EnabledModels[0]
		} else {
			cfg.DefaultModel = "opencode-zen/minimax-m2.5-free"
		}
	}
	if cfg.EnabledModels == nil {
		// Latest Sol, Luna and Opus in the pinned go-ai catalogue.
		// Explicit project/user lists (including []) always take precedence.
		cfg.EnabledModels = []string{
			"github-copilot/gpt-6.1-sol",
			"github-copilot/gpt-6-luna",
			"github-copilot/claude-opus-5.5",
		}
	}
	cfg.EnabledModelsConfigured = len(cfg.EnabledModels) > 0
	if strings.TrimSpace(cfg.DefaultThinkingLevel) == "" {
		// Pi's DEFAULT_THINKING_LEVEL.
		cfg.DefaultThinkingLevel = "medium"
	}
	if cfg.Transport == "" {
		cfg.Transport = "auto"
	}
	if len(cfg.Session.Dimensions) == 0 {
		cfg.Session.Dimensions = []string{"chat"}
	}
	if cfg.FullscreenExitOutput == "" {
		cfg.FullscreenExitOutput = "transcript"
	}
	if cfg.FullscreenScrollbar == "" {
		cfg.FullscreenScrollbar = "auto"
	}
	if cfg.MaxIterations <= 0 {
		cfg.MaxIterations = 64
	}
	if cfg.ScrollbackLimit <= 0 {
		cfg.ScrollbackLimit = 1000
	}
	if cfg.TUIHistoryLimit <= 0 {
		cfg.TUIHistoryLimit = 10000
	}
	cfg.TUIClipboardMode = normalizeClipboardMode(cfg.TUIClipboardMode)
	applyCompactionDefaults(&cfg.Compaction)
	applyHookDefaults(&cfg.Hooks)
	applyInboundWorkDefaults(&cfg.InboundWork)
	if len(cfg.Agents.List) == 0 {
		cfg.Agents.List = []AgentConfig{{ID: "agent", Name: cfg.AssistantName, Default: true, Model: cfg.DefaultModel}}
	}
	// Context files (AGENTS.md and friends) become the prompt's
	// project_context section; the engine builds the prompt per turn.
	cfg.ContextFiles = LoadContextFiles(workspaceRoot)
	return cfg
}

func PersistModelSelection(workspaceRoot, provider, model, thinking string, enabledModels []string) error {
	fields := map[string]any{}
	if strings.TrimSpace(provider) != "" {
		fields["defaultProvider"] = strings.TrimSpace(provider)
	}
	if strings.TrimSpace(model) != "" {
		fields["defaultModel"] = strings.TrimSpace(model)
	}
	if strings.TrimSpace(thinking) != "" {
		fields["defaultThinkingLevel"] = strings.TrimSpace(thinking)
	}
	models := append([]string(nil), enabledModels...)
	if strings.TrimSpace(model) != "" && !contains(models, model) {
		models = append(models, model)
	}
	if len(models) > 0 {
		fields["enabledModels"] = models
	}
	return persistPiFields(workspaceRoot, fields)
}

// PersistEnabledModels saves Pi's enabledModels (Pi's setEnabledModels); nil
// removes the project override, restoring the user setting or built-in scope.
func PersistEnabledModels(workspaceRoot string, models []string) error {
	_, err := updatePiSettings(workspaceRoot, "", func(d *settingsDocument) error {
		if models == nil {
			delete(d.Values, "enabledModels")
			return nil
		}
		raw, err := json.Marshal(models)
		if err != nil {
			return err
		}
		d.Values["enabledModels"] = raw
		return nil
	})
	return err
}

// PersistCompactionEnabled saves Pi's compaction.enabled (auto-compact),
// keeping the other compaction settings.
func PersistCompactionEnabled(workspaceRoot string, enabled bool) error {
	_, err := updatePiSettings(workspaceRoot, "", func(d *settingsDocument) error {
		compaction := map[string]json.RawMessage{}
		if raw, ok := d.Values["compaction"]; ok {
			_ = json.Unmarshal(raw, &compaction)
		}
		compaction["enabled"], _ = json.Marshal(enabled)
		raw, err := json.Marshal(compaction)
		d.Values["compaction"] = raw
		return err
	})
	return err
}

// PersistQuietStartup saves Pi's quietStartup: true, false or "header".
func PersistQuietStartup(workspaceRoot, value string) error {
	var v any = value == "true"
	if value == "header" {
		v = "header"
	}
	return persistPiFields(workspaceRoot, map[string]any{"quietStartup": v})
}

// PersistTheme saves Pi's theme: a theme name or a "light/dark" pair.
func PersistTheme(workspaceRoot, theme string) error {
	return persistPiFields(workspaceRoot, map[string]any{"theme": theme})
}

// PersistTreeFilterMode saves Pi's treeFilterMode.
func PersistTreeFilterMode(workspaceRoot, mode string) error {
	return persistPiFields(workspaceRoot, map[string]any{"treeFilterMode": mode})
}

// PersistTUIMode saves Pi's tuiMode.
func PersistTerminalProgress(workspaceRoot string, enabled bool) error {
	return persistPiNestedBool(workspaceRoot, "terminal", "showTerminalProgress", enabled)
}

func PersistFullscreenScrollbar(workspaceRoot, mode string) error {
	return persistPiFields(workspaceRoot, map[string]any{"fullscreenScrollbar": normalizeFullscreenScrollbar(mode)})
}

func PersistFullscreenCopyOnSelect(workspaceRoot string, enabled bool) error {
	return persistPiFields(workspaceRoot, map[string]any{"fullscreenCopyOnSelect": enabled})
}

func PersistFullscreenExitOutput(workspaceRoot, mode string) error {
	return persistPiFields(workspaceRoot, map[string]any{"fullscreenExitOutput": normalizeFullscreenExitOutput(mode)})
}

func PersistTUIMode(workspaceRoot, mode string) error {
	return persistPiFields(workspaceRoot, map[string]any{"tuiMode": mode})
}

// PersistWheelScrollLines saves Pi's fullscreenWheelScrollLines; 0 is
// "auto".
func PersistWheelScrollLines(workspaceRoot string, lines int) error {
	var v any = lines
	if lines <= 0 {
		v = "auto"
	}
	return persistPiFields(workspaceRoot, map[string]any{"fullscreenWheelScrollLines": v})
}

// PersistEditorPadding saves Pi's editorPaddingX.
func PersistEditorPadding(workspaceRoot string, count int) error {
	return persistPiFields(workspaceRoot, map[string]any{"editorPaddingX": min(3, max(0, count))})
}

// PersistOutputPadding saves Pi's outputPad (zero or one cell).
func PersistOutputPadding(workspaceRoot string, disabled bool) error {
	pad := 1
	if disabled {
		pad = 0
	}
	return persistPiFields(workspaceRoot, map[string]any{"outputPad": pad})
}

// PersistAutocompleteMaxVisible saves Pi's autocompleteMaxVisible.
func PersistAutocompleteMaxVisible(workspaceRoot string, count int) error {
	return persistPiFields(workspaceRoot, map[string]any{"autocompleteMaxVisible": min(20, max(3, count))})
}

func PersistSteeringMode(workspaceRoot, mode string) error {
	return persistPiFields(workspaceRoot, map[string]any{"steeringMode": normalizeQueueMode(mode)})
}

func PersistFollowUpMode(workspaceRoot, mode string) error {
	return persistPiFields(workspaceRoot, map[string]any{"followUpMode": normalizeQueueMode(mode)})
}

func PersistDefaultProjectTrust(workspaceRoot, value string) error {
	return persistPiFields(workspaceRoot, map[string]any{"defaultProjectTrust": normalizeProjectTrust(value)})
}

func PersistDoubleEscapeAction(workspaceRoot, action string) error {
	return persistPiFields(workspaceRoot, map[string]any{"doubleEscapeAction": normalizeDoubleEscape(action)})
}

// PersistHideThinkingBlock saves Pi's hideThinkingBlock.
func PersistHideThinkingBlock(workspaceRoot string, hide bool) error {
	return persistPiFields(workspaceRoot, map[string]any{"hideThinkingBlock": hide})
}

func PersistClipboardMode(workspaceRoot, mode string) error {
	return persistPiFields(workspaceRoot, map[string]any{"tuiClipboardMode": normalizeClipboardMode(mode)})
}

func normalizeClipboardMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	// Preserve unset so interactive selection and /copy can have different defaults.
	case "", "osc52", "native", "auto":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return "off"
	}
}

func PersistScrollbackLimit(workspaceRoot string, limit int) error {
	if limit <= 0 {
		return errors.New("scrollback limit must be > 0")
	}
	return persistPiFields(workspaceRoot, map[string]any{"tuiScrollbackLimit": limit})
}

func PersistTUIHistoryLimit(workspaceRoot string, limit int) error {
	if limit <= 0 {
		return errors.New("history limit must be > 0")
	}
	return persistPiFields(workspaceRoot, map[string]any{"tuiHistoryLimit": limit})
}

func applyInboundWorkDefaults(settings *InboundWorkSettings) {
	if settings.IntervalMS <= 0 {
		settings.IntervalMS = 500
	}
	if settings.BatchSize <= 0 {
		settings.BatchSize = 8
	}
	if strings.TrimSpace(settings.WorkerID) == "" {
		settings.WorkerID = "web-runtime"
	}
	if settings.LeaseTTLMS <= 0 {
		settings.LeaseTTLMS = 2000
	}
}

func contains(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func readJSON(path string, target any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("empty file")
	}
	return json.Unmarshal(data, target)
}

// piTransport also accepts Pi's pre-enum websockets preference. The enum wins.
func piTransport(settings piSettings) string {
	if settings.Transport != "" {
		return strings.TrimSpace(settings.Transport)
	}
	if settings.Websockets != nil {
		if *settings.Websockets {
			return "websocket"
		}
		return "sse"
	}
	return ""
}

// applyGlobalPiSettings merges the global settings.json (~/.gi/agent, else
// Pi's agent directory) under the project
// settings, as Pi does: project values win, global values fill the model,
// provider, thinking level and scoped models when the project leaves them unset.
func applyGlobalPiSettings(cfg *RuntimeConfig, readSettings func(string, any) error) {
	var global piSettings
	if err := readSettings(UserConfigFile("settings.json"), &global); err != nil {
		return
	}
	if cfg.JavaScriptRuntime == "" {
		cfg.JavaScriptRuntime = strings.TrimSpace(global.JavaScriptRuntime)
	}
	cfg.Retry = global.Retry.overlay(cfg.Retry)
	cfg.ModelCatalogURL = strings.TrimSpace(global.ModelCatalogURL)
	if global.AutocompleteMaxVisible != nil {
		cfg.AutocompleteMaxVisible = min(20, max(3, *global.AutocompleteMaxVisible))
	}
	if global.EditorPaddingX != nil {
		cfg.EditorPaddingX = max(0, *global.EditorPaddingX)
	}
	if global.OutputPad != nil {
		cfg.DisableOutputPadding = *global.OutputPad == 0
	}
	if global.HideThinkingBlock != nil {
		cfg.HideThinkingBlock = *global.HideThinkingBlock
	}
	if strings.TrimSpace(cfg.DefaultProvider) == "" && strings.TrimSpace(cfg.DefaultModel) == "" {
		cfg.DefaultProvider = global.DefaultProvider
		cfg.DefaultModel = global.DefaultModel
	}
	if strings.TrimSpace(cfg.DefaultThinkingLevel) == "" {
		cfg.DefaultThinkingLevel = global.DefaultThinkingLevel
	}
	if cfg.Transport == "" {
		cfg.Transport = piTransport(global)
	}
	if cfg.TUIWheelScrollLines == 0 {
		cfg.TUIWheelScrollLines = wheelScrollLines(global.FullscreenWheelScrollLines)
	}
	if cfg.TreeFilterMode == "" {
		cfg.TreeFilterMode = strings.TrimSpace(global.TreeFilterMode)
	}
	if cfg.SteeringMode == "" {
		cfg.SteeringMode = normalizeQueueMode(global.SteeringMode)
	}
	if cfg.FollowUpMode == "" {
		cfg.FollowUpMode = normalizeQueueMode(global.FollowUpMode)
	}
	if cfg.DoubleEscapeAction == "" {
		cfg.DoubleEscapeAction = normalizeDoubleEscape(global.DoubleEscapeAction)
	}
	if cfg.DefaultProjectTrust == "" {
		cfg.DefaultProjectTrust = normalizeProjectTrust(global.DefaultProjectTrust)
	}
	global.BranchSummary.apply(cfg)
	if cfg.Theme == "" {
		cfg.Theme = strings.TrimSpace(global.Theme)
	}
	if cfg.TUIMode == "" {
		cfg.TUIMode = strings.TrimSpace(global.TUIMode)
	}
	if cfg.FullscreenExitOutput == "" {
		cfg.FullscreenExitOutput = normalizeFullscreenExitOutput(global.FullscreenExitOutput)
	}
	if cfg.FullscreenScrollbar == "" {
		cfg.FullscreenScrollbar = normalizeFullscreenScrollbar(global.FullscreenScrollbar)
	}
	if global.Terminal.ShowTerminalProgress != nil {
		cfg.ShowTerminalProgress = *global.Terminal.ShowTerminalProgress
	}
	if global.FullscreenCopyOnSelect != nil {
		cfg.FullscreenCopyOnSelect = *global.FullscreenCopyOnSelect
	}
	if cfg.ShellPath == "" {
		cfg.ShellPath = strings.TrimSpace(global.ShellPath)
	}
	if cfg.ExternalEditor == "" {
		cfg.ExternalEditor = strings.TrimSpace(global.ExternalEditor)
	}
	if cfg.QuietStartup == "" {
		cfg.QuietStartup = parseQuietStartup(global.QuietStartup)
	}
	if global.DefaultTools != nil {
		cfg.DefaultToolsLayers = append([][]string{global.DefaultTools}, cfg.DefaultToolsLayers...)
	}
	if global.Extensions != nil {
		cfg.ExtensionsLayers = append([][]string{global.Extensions}, cfg.ExtensionsLayers...)
	}
	if global.Codemode != nil {
		cfg.Codemode = *global.Codemode
	}
	if cfg.EnabledModels == nil && global.EnabledModels != nil {
		cfg.EnabledModels = append([]string{}, global.EnabledModels...)
	}
}

func normalizeQueueMode(value string) string {
	if value == "all" {
		return value
	}
	return "one-at-a-time"
}

func normalizeProjectTrust(value string) string {
	if value == "always" || value == "never" {
		return value
	}
	return "ask"
}

func normalizeFullscreenScrollbar(value string) string {
	if value == "always" || value == "hidden" {
		return value
	}
	return "auto"
}

func normalizeFullscreenExitOutput(value string) string {
	if value == "resume-hint" {
		return value
	}
	return "transcript"
}

func normalizeDoubleEscape(value string) string {
	switch value {
	case "fork", "none":
		return value
	}
	return "tree"
}

func wheelScrollLines(v any) int {
	n, ok := v.(float64)
	if !ok || n != n {
		return 0
	}
	return max(1, min(100, int(n)))
}

// CodemodeSettings are Pi's codemode settings.
type CodemodeSettings struct {
	Mode         string `json:"mode,omitempty"`         // "on" (default) or "only"
	InlineBudget *int   `json:"inlineBudget,omitempty"` // description token budget
}

// ToolEnabledByDefault applies Pi's defaultTools layers to one tool: a list
// with plain names replaces the selection, +name/-name edit it.
func (c RuntimeConfig) ToolEnabledByDefault(name string, initial bool) bool {
	enabled := initial
	for _, layer := range c.DefaultToolsLayers {
		plain := false
		for _, entry := range layer {
			if e := strings.TrimSpace(entry); e != "" && !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
				plain = true
			}
		}
		if plain {
			enabled = false
		}
		for _, entry := range layer {
			switch e := strings.TrimSpace(entry); {
			case e == name, e == "+"+name:
				enabled = true
			case e == "-"+name:
				enabled = false
			}
		}
	}
	return enabled
}

// BuiltinDisabled reports whether "-builtin:<name>" appears in Pi's
// extensions setting (the last layer to mention it wins).
func (c RuntimeConfig) BuiltinDisabled(name string) bool {
	disabled := false
	for _, layer := range c.ExtensionsLayers {
		for _, entry := range layer {
			switch strings.TrimSpace(entry) {
			case "-builtin:" + name:
				disabled = true
			case "+builtin:" + name, "builtin:" + name:
				disabled = false
			}
		}
	}
	return disabled
}

// parseQuietStartup reads Pi's quietStartup (true, false or "header"):
// "true", "header" or "" for false and anything else.
func parseQuietStartup(raw json.RawMessage) string {
	switch strings.TrimSpace(string(raw)) {
	case "true":
		return "true"
	case `"header"`:
		return "header"
	}
	return ""
}

func persistPiNestedBool(workspace, section, key string, value bool) error {
	_, err := updatePiSettings(workspace, "", func(d *settingsDocument) error {
		fields := map[string]json.RawMessage{}
		if raw, ok := d.Values[section]; ok {
			if err := json.Unmarshal(raw, &fields); err != nil {
				return err
			}
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		fields[key] = raw
		d.Values[section], err = json.Marshal(fields)
		return err
	})
	return err
}
