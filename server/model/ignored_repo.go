package model

import "github.com/madneal/gshark/global"

// IgnoredRepo records repositories explicitly muted via "Ignore Whole Repo".
// Unlike single-file confirm/ignore, entries here skip all future findings from the repo.
type IgnoredRepo struct {
	global.GVA_MODEL
	Repo   string `json:"repo" gorm:"column:repo;type:varchar(191);size:191;uniqueIndex:idx_ignored_repo"`
	Reason string `json:"reason" gorm:"column:reason;type:varchar(300);size:300;"`
}

func (IgnoredRepo) TableName() string {
	return "ignored_repo"
}
