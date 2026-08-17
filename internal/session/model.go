package session

type Session struct {
	ID          string `json:"id"`
	Agent       string `json:"agent"`
	Path        string `json:"path,omitempty"`
	CWD         string `json:"cwd,omitempty"`
	UpdatedAt   int64  `json:"updated_at,omitempty"`
	HistoryMode string `json:"history_mode,omitempty"`
}
