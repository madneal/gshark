package request

type SearchResultSearch struct {
	PageInfo
	SearchInfo
}

type SearchInfo struct {
	Status       int    `json:"status" form:"status"`
	Keyword      string `json:"keyword" form:"keyword"`
	Query        string `json:"query" form:"query"`
	VerifiedOnly bool   `json:"verifiedOnly" form:"verifiedOnly"`
}

type IgnoreRepoReq struct {
	Repo   string `json:"repo"`
	Reason string `json:"reason"`
}

type DraftReportReq struct {
	ResultID uint   `json:"resultId"`
	Evidence string `json:"evidence"`
}

type SubmitBountyReportReq struct {
	ResultID                 uint   `json:"resultId"`
	Platform                 string `json:"platform"`
	ProgramHandle            string `json:"programHandle"`
	Title                    string `json:"title"`
	VulnerabilityInformation string `json:"vulnerabilityInformation"`
	Impact                   string `json:"impact"`
	SeverityRating           string `json:"severityRating"`
	ScopeID                  int    `json:"scopeId,omitempty"`
	WeaknessID               int    `json:"weaknessId,omitempty"`
}
