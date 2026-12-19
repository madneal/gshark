package model

import (
	"github.com/madneal/gshark/global"
)

const (
	RuleTypeGitHubRepository       = "github_repository"
	RuleTypeGitHubRepositoryLegacy = "repository"
)

type Rule struct {
	global.GVA_MODEL
	RuleType     string `json:"ruleType" form:"ruleType" gorm:"costringype;uniqueIndex:idx_rule;rule_type:varchar(200);size:200;"`
	Content      string `json:"content" form:"content" gorm:"column:content;uniqueIndex:idx_rule;type:varchar(100);size:100;"`
	Name         string `json:"name" form:"name" gorm:"column:name;uniqueIndex:idx_rule;type:varchar(100);size:100;"`
	Desc         string `json:"desc" form:"desc" gorm:"column:desc;comment:;type:varchar(300);size:300;"`
	Status       bool   `json:"status" form:"status" gorm:"column:status;comment:;type:int;size:3;"`
	MatchPattern string `json:"matchPattern" form:"matchPattern" gorm:"column:match_pattern;type:varchar(200);size:200;"`
	ProgramID    uint   `json:"programId" form:"programId" gorm:"column:program_id;index;"`
}

func (Rule) TableName() string {
	return "rule"
}
