package models

// CategoryRule maps a document category to its destination folder layout.
type CategoryRule struct {
	Name               string `json:"name"`
	TargetSubfolder    string `json:"target_subfolder"`
	AppendRunSubfolder string `json:"append_run_subfolder,omitempty"`
	RunSubfolder       bool   `json:"run_subfolder,omitempty"`
	AutoNumber         bool   `json:"auto_number,omitempty"`
	Delete             bool   `json:"delete,omitempty"`
	Overwrite          bool   `json:"overwrite,omitempty"`
	// ExtractMsgAttachments unpacks mail attachments into the target folder and
	// archives the .msg itself instead of filing it as a document.
	ExtractMsgAttachments bool `json:"extract_msg_attachments,omitempty"`
	// ExtractToNamedSubfolder unpacks an archive into <target>/<cleanName>/ and
	// keeps the payload flat instead of routing every entry on its own.
	ExtractToNamedSubfolder bool `json:"extract_to_named_subfolder,omitempty"`
	// SectionSubfolder appends a detected hole section ("Транспорт", "220.7")
	// as an extra folder level; without a match the base folder is used.
	SectionSubfolder bool     `json:"section_subfolder,omitempty"`
	Keywords         []string `json:"keywords"`
	Extensions       []string `json:"extensions"`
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
	OutlookFolder   string `json:"outlook_folder,omitempty"`
	OutlookDaysBack int    `json:"outlook_days_back,omitempty"`
}

// OutlookCandidate is a lightweight mailbox item listed via Outlook COM.
type OutlookCandidate struct {
	EntryID     string   `json:"EntryID"`
	Subject     string   `json:"Subject"`
	Received    string   `json:"Received"`
	Attachments []string `json:"Attachments"`
}

// DispatchResult describes the outcome of a single file dispatch.
type DispatchResult struct {
	FileName   string
	SourcePath string
	WellID     string
	TargetPath string
	Status     string
	Message    string
}
