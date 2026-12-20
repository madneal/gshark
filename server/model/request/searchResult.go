package request

type SearchResultSearch struct {
	PageInfo
	SearchInfo
}

type SearchInfo struct {
	Status       int    `json:"status" form:"status"`
	Keyword      string `json:"keyword" form:"keyword"`
	Query        string `json:"query" form:"query"`
	ProgramID    uint   `json:"programId" form:"programId"`
	VerifiedOnly bool   `json:"verifiedOnly" form:"verifiedOnly"`
}

type IgnoreRepoReq struct {
	Repo   string `json:"repo"`
	Reason string `json:"reason"`
}
