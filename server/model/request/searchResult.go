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

type SubmitHackerOneReportReq struct {
	ResultID                 uint   `json:"resultId"`
	TeamHandle               string `json:"teamHandle"`
	Title                    string `json:"title"`
	VulnerabilityInformation string `json:"vulnerabilityInformation"`
	Impact                   string `json:"impact"`
	SeverityRating           string `json:"severityRating"`
	StructuredScopeID        int    `json:"structuredScopeId,omitempty"`
	WeaknessID               int    `json:"weaknessId,omitempty"`
}
