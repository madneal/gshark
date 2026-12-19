package model

import (
	"time"

	"github.com/madneal/gshark/global"
)

type BountyProgram struct {
	global.GVA_MODEL
	Platform       string     `json:"platform" gorm:"column:platform;type:varchar(50);size:50;uniqueIndex:idx_bounty_platform_handle"`
	Handle         string     `json:"handle" gorm:"column:handle;type:varchar(120);size:120;uniqueIndex:idx_bounty_platform_handle"`
	Name           string     `json:"name" gorm:"column:name;type:varchar(150);size:150;"`
	URL            string     `json:"url" gorm:"column:url;type:varchar(500);size:500;"`
	SubmissionURL  string     `json:"submissionUrl" gorm:"column:submission_url;type:varchar(500);size:500;"`
	OffersBounties bool       `json:"offersBounties" gorm:"column:offers_bounties;"`
	IsPrivate      bool       `json:"isPrivate" gorm:"column:is_private;"`
	TargetsJSON    string     `json:"-" gorm:"column:targets_json;type:text;"`
	Targets        []string   `json:"targets" gorm:"-"`
	Providers      string     `json:"providers" gorm:"column:providers;type:varchar(200);size:200;"`
	Preset         string     `json:"preset" gorm:"column:preset;type:varchar(50);size:50;"`
	Status         bool       `json:"status" gorm:"column:status;"`
	LastSyncedAt   *time.Time `json:"lastSyncedAt" gorm:"column:last_synced_at;"`
	RuleCount      int64      `json:"ruleCount" gorm:"-"`
	ActiveRules    int64      `json:"activeRules" gorm:"-"`
}

func (BountyProgram) TableName() string {
	return "bounty_program"
}
