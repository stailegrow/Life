package model

// NodeSharedRouting persists both outbound intent (key master or node:<id>)
// and inbound overlays (key received:<masterGuid>). The node's own Xray
// template is never replaced by a remote master.
type NodeSharedRouting struct {
	Key             string `gorm:"primaryKey;size:240" json:"-"`
	NodeID          int    `gorm:"index" json:"nodeId,omitempty"`
	Selected        bool   `json:"selected"`
	Revision        int64  `json:"revision"`
	Rules           string `gorm:"type:text" json:"-"`
	AppliedRevision int64  `json:"appliedRevision"`
	State           string `json:"state"`
	Detail          string `gorm:"type:text" json:"detail"`
	LastAttempt     int64  `json:"lastAttempt"`
}
