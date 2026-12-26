package model

import (
	"github.com/madneal/gshark/global"
)

const (
	RuleTypeGitHubRepository       = "github_repository"
	RuleTypeGitHubRepositoryLegacy = "repository"
	RuleTypeNpm                    = "npm"
	RuleTypePyPI                   = "pypi"
)

type Rule struct {
	global.GVA_MODEL
	RuleType       string `json:"ruleType" form:"ruleType" gorm:"costringype;uniqueIndex:idx_rule;rule_type:varchar(200);size:200;"`
	Content        string `json:"content" form:"content" gorm:"column:content;uniqueIndex:idx_rule;type:varchar(100);size:100;"`
	Name           string `json:"name" form:"name" gorm:"column:name;uniqueIndex:idx_rule;type:varchar(100);size:100;"`
	Desc           string `json:"desc" form:"desc" gorm:"column:desc;comment:;type:varchar(300);size:300;"`
	Status         bool   `json:"status" form:"status" gorm:"column:status;comment:;type:int;size:3;"`
	MatchPattern   string `json:"matchPattern" form:"matchPattern" gorm:"column:match_pattern;type:varchar(200);size:200;"`
	BountyPlatform string `json:"bountyPlatform" form:"bountyPlatform" gorm:"column:bounty_platform;type:varchar(32);size:32;"`
	ProgramHandle  string `json:"programHandle" form:"programHandle" gorm:"column:program_handle;type:varchar(100);size:100;"`
	ProgramURL     string `json:"programUrl" form:"programUrl" gorm:"column:program_url;type:varchar(300);size:300;"`
}

func (Rule) TableName() string {
	return "rule"
}
