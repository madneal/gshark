package request

type BountyDiscoverReq struct {
	Source     string `json:"source" form:"source"`
	Query      string `json:"query" form:"query"`
	BountyOnly bool   `json:"bountyOnly" form:"bountyOnly"`
	Refresh    bool   `json:"refresh" form:"refresh"`
	PageInfo
}

type BountyProgramSearch struct {
	Platform string `json:"platform" form:"platform"`
	Query    string `json:"query" form:"query"`
	PageInfo
}

type ExtractTargetsReq struct {
	Text string `json:"text"`
}

type CreateBountyProgramReq struct {
	Platform       string   `json:"platform"`
	Handle         string   `json:"handle"`
	Name           string   `json:"name"`
	URL            string   `json:"url"`
	SubmissionURL  string   `json:"submissionUrl"`
	OffersBounties bool     `json:"offersBounties"`
	IsPrivate      bool     `json:"isPrivate"`
	Targets        []string `json:"targets"`
	RawScopeText   string   `json:"rawScopeText"`
	Providers      string   `json:"providers"`
	Preset         string   `json:"preset"`
	Status         *bool    `json:"status"`
	SyncNow        *bool    `json:"syncNow"`
	FetchRemote    bool     `json:"fetchRemote"`
}

type UpdateBountyProgramReq struct {
	ID             uint     `json:"ID"`
	Name           string   `json:"name"`
	URL            string   `json:"url"`
	SubmissionURL  string   `json:"submissionUrl"`
	OffersBounties bool     `json:"offersBounties"`
	Targets        []string `json:"targets"`
	Providers      string   `json:"providers"`
	Preset         string   `json:"preset"`
	Status         bool     `json:"status"`
	SyncNow        bool     `json:"syncNow"`
}

type SyncBountyProgramReq struct {
	ID          uint `json:"ID"`
	FetchRemote bool `json:"fetchRemote"`
}

type SwitchBountyStatusReq struct {
	ID     uint `json:"ID"`
	Status bool `json:"status"`
}

type DeleteBountyProgramReq struct {
	ID          uint `json:"ID"`
	DeleteRules bool `json:"deleteRules"`
}
