package models

// CategoryRule maps a document category to its destination folder layout.
type CategoryRule struct {
	Name               string   `json:"name"`
	TargetSubfolder    string   `json:"target_subfolder"`
	AppendRunSubfolder string   `json:"append_run_subfolder,omitempty"`
	AutoNumber         bool     `json:"auto_number,omitempty"`
	Keywords           []string `json:"keywords"`
	Extensions         []string `json:"extensions"`
}

// RulesConfig is the on-disk rules.json layout.
type RulesConfig struct {
	ActivePads    []string       `json:"active_pads"`
	CategoryRules []CategoryRule `json:"category_rules"`
}

// AppSettings holds user-level preferences persisted between runs.
type AppSettings struct {
	BaseWellsRoot   string `json:"base_wells_root"`
	LastIncomingDir string `json:"last_incoming_dir"`
}

// DispatchResult describes the outcome of a single file dispatch.
type DispatchResult struct {
	FileName   string
	WellID     string
	TargetPath string
	Status     string
	Message    string
}
