package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"gorm.io/gorm"
)

const (
	bountyFeedBaseURL       = "https://raw.githubusercontent.com/arkadiyt/bounty-targets-data/main/data/"
	defaultHackerOneFeedURL = bountyFeedBaseURL + "hackerone_data.json"
	hackerOneAPIBaseURL     = "https://api.hackerone.com/v1/hackers"
	h1FeedCacheTTL          = 15 * time.Minute

	h1MaxRuleContentLen = 100
	h1MaxRuleNameLen    = 100
	h1MaxRuleDescLen    = 300

	h1CloudKeyPattern = `(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32})`
	h1SecretPattern   = `(?i)(password|passwd|secret|api[_-]?key|access[_-]?token|private[_-]?key|authorization)\s*[:=]\s*['"]?[^\s'"]{8,}`
	h1GeneralPattern  = `(?i)(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32}|(secret|password|api[_-]?key|access[_-]?token)\s*[:=]\s*['"]?[^\s'"]{8,})`
	h1PostmanPattern  = `(?i)(authorization|bearer|x-api-key|api[_-]?key|secret|token|password|AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22})`
)

type HackerOneProgramSummary struct {
	Handle         string   `json:"handle"`
	Name           string   `json:"name"`
	URL            string   `json:"url"`
	OffersBounties bool     `json:"offersBounties"`
	Targets        []string `json:"targets"`
}

type HackerOneImportRequest struct {
	Platform  string   `json:"platform"`
	Handle    string   `json:"handle"`
	Providers []string `json:"providers"`
	Preset    string   `json:"preset"`
}

type HackerOneImportResult struct {
	Platform string `json:"platform,omitempty"`
	Handle   string `json:"handle"`
	Targets  int    `json:"targets"`
	Created  int    `json:"created"`
	Skipped  int    `json:"skipped"`
}

type bountyPlatformSpec struct {
	ID          string
	DisplayName string
	NamePrefix  string
	FeedURL     func() string
	ParseFeed   func([]byte) ([]HackerOneProgramSummary, error)
	BuildURL    func(handle string) string
	FetchLive   func(ctx context.Context, handle string) ([]string, error)
}

type feedCacheEntry struct {
	items     []HackerOneProgramSummary
	fetchedAt time.Time
	url       string
}

var (
	h1HTTPClient = &http.Client{Timeout: 25 * time.Second}
	feedCacheMu  sync.Mutex
	feedCache    = map[string]feedCacheEntry{}

	excludedAssetTypes = map[string]bool{
		"cidr": true, "ip_address": true, "iprange": true,
		"hardware": true, "iot": true, "device": true, "network": true,
		"android": true, "ios": true, "apple_store_app_id": true,
		"google_play_app_id": true, "windows_app_store_app_id": true,
		"downloadable_executables": true, "application": true,
		"mobile-application": true, "mobile-application-android": true, "mobile-application-ios": true,
	}
	ignoredTargetHosts = map[string]bool{
		"github.com": true, "gitlab.com": true, "hackerone.com": true,
		"bugcrowd.com": true, "intigriti.com": true, "yeswehack.com": true,
	}
	h1ValidProviders = map[string]bool{
		"github": true, "postman": true, "sourcegraph": true,
		"gitlab": true, "github_issue": true, "gist": true, "domain": true,
	}

	bountyPlatforms = map[string]bountyPlatformSpec{
		"hackerone": {
			ID:          "hackerone",
			DisplayName: "HackerOne",
			NamePrefix:  "h1",
			FeedURL: func() string {
				if u := strings.TrimSpace(global.GVA_CONFIG.Search.BountyFeedURL); u != "" {
					return u
				}
				return defaultHackerOneFeedURL
			},
			ParseFeed: parseHackerOneFeed,
			BuildURL:  hackerOneSubmitURL,
			FetchLive: fetchHackerOneLiveTargets,
		},
		"bugcrowd": {
			ID:          "bugcrowd",
			DisplayName: "Bugcrowd",
			NamePrefix:  "bc",
			FeedURL:     func() string { return bountyFeedBaseURL + "bugcrowd_data.json" },
			ParseFeed:   parseBugcrowdFeed,
			BuildURL:    func(h string) string { return "https://bugcrowd.com/engagements/" + url.PathEscape(h) },
		},
		"intigriti": {
			ID:          "intigriti",
			DisplayName: "Intigriti",
			NamePrefix:  "ig",
			FeedURL:     func() string { return bountyFeedBaseURL + "intigriti_data.json" },
			ParseFeed:   parseIntigritiFeed,
			BuildURL:    func(h string) string { return "https://app.intigriti.com/programs/" + url.PathEscape(h) },
		},
		"yeswehack": {
			ID:          "yeswehack",
			DisplayName: "YesWeHack",
			NamePrefix:  "ywh",
			FeedURL:     func() string { return bountyFeedBaseURL + "yeswehack_data.json" },
			ParseFeed:   parseYesWeHackFeed,
			BuildURL:    func(h string) string { return "https://yeswehack.com/programs/" + url.PathEscape(h) },
		},
	}
)

func resolveBountyPlatform(raw string) (bountyPlatformSpec, error) {
	id := strings.ToLower(strings.TrimSpace(raw))
	if id == "" {
		id = "hackerone"
	}
	spec, ok := bountyPlatforms[id]
	if !ok {
		return bountyPlatformSpec{}, fmt.Errorf("暂不支持的众测平台: %s（支持 hackerone / bugcrowd / intigriti / yeswehack）", raw)
	}
	return spec, nil
}

func SearchHackerOnePrograms(ctx context.Context, query string, bountyOnly bool) ([]HackerOneProgramSummary, error) {
	return SearchBountyPrograms(ctx, "hackerone", query, bountyOnly)
}

func SearchBountyPrograms(ctx context.Context, platform, query string, bountyOnly bool) ([]HackerOneProgramSummary, error) {
	spec, err := resolveBountyPlatform(platform)
	if err != nil {
		return nil, err
	}
	all, err := loadPlatformFeed(ctx, spec)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	matched := make([]HackerOneProgramSummary, 0, 20)
	for _, p := range all {
		if bountyOnly && !p.OffersBounties {
			continue
		}
		if q != "" && !h1ProgramMatches(p, q) {
			continue
		}
		matched = append(matched, p)
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].OffersBounties != matched[j].OffersBounties {
			return matched[i].OffersBounties
		}
		return len(matched[i].Targets) > len(matched[j].Targets)
	})
	if len(matched) > 25 {
		matched = matched[:25]
	}
	return matched, nil
}

func ImportHackerOneRules(ctx context.Context, req HackerOneImportRequest) (*HackerOneImportResult, error) {
	spec, err := resolveBountyPlatform(req.Platform)
	if err != nil {
		return nil, err
	}
	handle := strings.TrimSpace(req.Handle)
	if handle == "" {
		return nil, fmt.Errorf("请提供 %s 项目 handle", spec.DisplayName)
	}
	if !isValidProgramHandle(handle) {
		return nil, fmt.Errorf("无效的 %s 项目 handle", spec.DisplayName)
	}
	providers := normalizeImportProviders(req.Providers)
	preset := strings.ToLower(strings.TrimSpace(req.Preset))
	if preset != "cloud" && preset != "minimal" {
		preset = "bounty"
	}

	targets, programURL, err := fetchPlatformTargets(ctx, spec, handle)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("未找到 %s 的有效域名或代码 Scope", handle)
	}

	rules := buildProgramRules(spec, handle, programURL, targets, providers, preset)
	created, skipped := 0, 0
	for _, rule := range rules {
		var existing model.Rule
		err := global.GVA_DB.Where("rule_type = ? AND content = ?", rule.RuleType, rule.Content).First(&existing).Error
		if err == nil {
			skipped++
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if err := global.GVA_DB.Create(&rule).Error; err != nil {
			return nil, err
		}
		created++
	}
	return &HackerOneImportResult{
		Platform: spec.ID,
		Handle:   handle,
		Targets:  len(targets),
		Created:  created,
		Skipped:  skipped,
	}, nil
}

func loadPlatformFeed(ctx context.Context, spec bountyPlatformSpec) ([]HackerOneProgramSummary, error) {
	feedURL := spec.FeedURL()
	feedCacheMu.Lock()
	if entry, ok := feedCache[spec.ID]; ok && entry.url == feedURL && time.Since(entry.fetchedAt) < h1FeedCacheTTL {
		out := make([]HackerOneProgramSummary, len(entry.items))
		copy(out, entry.items)
		feedCacheMu.Unlock()
		return out, nil
	}
	feedCacheMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GShark")
	resp, err := h1HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取 %s 公开库失败: %w", spec.DisplayName, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("拉取 %s 公开库返回 HTTP %d", spec.DisplayName, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}

	items, err := spec.ParseFeed(body)
	if err != nil {
		return nil, err
	}

	feedCacheMu.Lock()
	feedCache[spec.ID] = feedCacheEntry{items: items, fetchedAt: time.Now(), url: feedURL}
	feedCacheMu.Unlock()
	return items, nil
}

func fetchPlatformTargets(ctx context.Context, spec bountyPlatformSpec, handle string) ([]string, string, error) {
	if spec.FetchLive != nil {
		if targets, err := spec.FetchLive(ctx, handle); err == nil && len(targets) > 0 {
			return targets, spec.BuildURL(handle), nil
		}
	}
	feed, err := loadPlatformFeed(ctx, spec)
	if err != nil {
		return nil, "", err
	}
	for _, p := range feed {
		if strings.EqualFold(p.Handle, handle) {
			u := p.URL
			if spec.ID == "hackerone" || u == "" {
				u = spec.BuildURL(handle)
			}
			return p.Targets, u, nil
		}
	}
	if spec.ID == "hackerone" {
		return nil, "", fmt.Errorf("未在 HackerOne 公开库找到项目 %q（私密项目需在系统配置填写 HackerOne API Token）", handle)
	}
	return nil, "", fmt.Errorf("未在 %s 公开库找到项目 %q", spec.DisplayName, handle)
}

func parseHackerOneFeed(body []byte) ([]HackerOneProgramSummary, error) {
	var raw []struct {
		Handle          string `json:"handle"`
		Name            string `json:"name"`
		URL             string `json:"url"`
		OffersBounties  bool   `json:"offers_bounties"`
		SubmissionState string `json:"submission_state"`
		Targets         struct {
			InScope []struct {
				AssetIdentifier       string `json:"asset_identifier"`
				AssetType             string `json:"asset_type"`
				EligibleForSubmission *bool  `json:"eligible_for_submission"`
			} `json:"in_scope"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	items := make([]HackerOneProgramSummary, 0, len(raw))
	for _, e := range raw {
		if e.SubmissionState != "" && !strings.EqualFold(e.SubmissionState, "open") {
			continue
		}
		var candidates []string
		for _, s := range e.Targets.InScope {
			if (s.EligibleForSubmission != nil && !*s.EligibleForSubmission) || isExcludedAssetType(s.AssetType) {
				continue
			}
			candidates = append(candidates, s.AssetIdentifier)
		}
		if item, ok := makeProgramSummary(e.Handle, e.Name, e.URL, "https://hackerone.com/"+url.PathEscape(strings.TrimSpace(e.Handle)), e.OffersBounties, collectTargets(candidates, false)); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func parseBugcrowdFeed(body []byte) ([]HackerOneProgramSummary, error) {
	var raw []struct {
		Name      string  `json:"name"`
		URL       string  `json:"url"`
		MaxPayout float64 `json:"max_payout"`
		Targets   struct {
			InScope []struct {
				Type   string `json:"type"`
				Target string `json:"target"`
				URI    string `json:"uri"`
			} `json:"in_scope"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	items := make([]HackerOneProgramSummary, 0, len(raw))
	for _, e := range raw {
		handle := extractLastPathSegment(e.URL)
		var candidates []string
		for _, s := range e.Targets.InScope {
			if isExcludedAssetType(s.Type) {
				continue
			}
			c := strings.TrimSpace(s.URI)
			if c == "" {
				c = strings.TrimSpace(s.Target)
			}
			candidates = append(candidates, c)
		}
		if item, ok := makeProgramSummary(handle, e.Name, e.URL, "https://bugcrowd.com/engagements/"+url.PathEscape(handle), e.MaxPayout > 0, collectTargets(candidates, true)); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func parseIntigritiFeed(body []byte) ([]HackerOneProgramSummary, error) {
	var raw []struct {
		Handle    string `json:"handle"`
		Name      string `json:"name"`
		URL       string `json:"url"`
		Status    string `json:"status"`
		MaxBounty struct {
			Value float64 `json:"value"`
		} `json:"max_bounty"`
		Targets struct {
			InScope []struct {
				Type     string `json:"type"`
				Endpoint string `json:"endpoint"`
			} `json:"in_scope"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	items := make([]HackerOneProgramSummary, 0, len(raw))
	for _, e := range raw {
		if e.Status != "" && !strings.EqualFold(e.Status, "open") {
			continue
		}
		var candidates []string
		for _, s := range e.Targets.InScope {
			if isExcludedAssetType(s.Type) {
				continue
			}
			candidates = append(candidates, s.Endpoint)
		}
		if item, ok := makeProgramSummary(e.Handle, e.Name, e.URL, "https://app.intigriti.com/programs/"+url.PathEscape(strings.TrimSpace(e.Handle)), e.MaxBounty.Value > 0, collectTargets(candidates, true)); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func parseYesWeHackFeed(body []byte) ([]HackerOneProgramSummary, error) {
	var raw []struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		Disabled  bool    `json:"disabled"`
		MaxBounty float64 `json:"max_bounty"`
		Targets   struct {
			InScope []struct {
				Type   string `json:"type"`
				Target string `json:"target"`
			} `json:"in_scope"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	items := make([]HackerOneProgramSummary, 0, len(raw))
	for _, e := range raw {
		if e.Disabled {
			continue
		}
		var candidates []string
		for _, s := range e.Targets.InScope {
			if isExcludedAssetType(s.Type) {
				continue
			}
			candidates = append(candidates, s.Target)
		}
		fallbackURL := "https://yeswehack.com/programs/" + url.PathEscape(strings.TrimSpace(e.ID))
		if item, ok := makeProgramSummary(e.ID, e.Name, fallbackURL, fallbackURL, e.MaxBounty > 0, collectTargets(candidates, true)); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func makeProgramSummary(handle, name, rawURL, fallbackURL string, offersBounties bool, targets []string) (HackerOneProgramSummary, bool) {
	handle = strings.TrimSpace(handle)
	if !isValidProgramHandle(handle) || len(targets) == 0 {
		return HackerOneProgramSummary{}, false
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = handle
	}
	u := sanitizeProgramURL(rawURL)
	if u == "" {
		u = fallbackURL
	}
	return HackerOneProgramSummary{
		Handle:         handle,
		Name:           name,
		URL:            u,
		OffersBounties: offersBounties,
		Targets:        targets,
	}, true
}

func collectTargets(candidates []string, requireDomainOrURL bool) []string {
	seen := map[string]bool{}
	targets := make([]string, 0, len(candidates))
	for _, raw := range candidates {
		c := strings.TrimSpace(raw)
		if requireDomainOrURL && !strings.Contains(c, ".") && !strings.Contains(c, "://") {
			continue
		}
		if norm := normalizeH1Target(c); norm != "" && !seen[norm] {
			seen[norm] = true
			targets = append(targets, norm)
		}
	}
	return targets
}

func isExcludedAssetType(assetType string) bool {
	return excludedAssetTypes[strings.ToLower(strings.TrimSpace(assetType))]
}

func extractLastPathSegment(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	parts := strings.FieldsFunc(strings.Trim(parsed.Path, "/"), func(r rune) bool { return r == '/' })
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(parts[len(parts)-1])
}

func fetchHackerOneLiveTargets(ctx context.Context, handle string) ([]string, error) {
	user := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneUsername)
	token := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneToken)
	if user == "" || token == "" {
		return nil, errors.New("HackerOne credentials not configured")
	}
	return fetchHackerOneAPITargets(ctx, user, token, handle)
}

func fetchHackerOneAPITargets(ctx context.Context, user, token, handle string) ([]string, error) {
	if !isValidProgramHandle(handle) {
		return nil, errors.New("invalid HackerOne program handle")
	}
	nextURL := fmt.Sprintf("%s/programs/%s/structured_scopes?page[size]=100", hackerOneAPIBaseURL, url.PathEscape(handle))
	var candidates []string
	for page := 0; page < 5 && nextURL != ""; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth(user, token)
		req.Header.Set("Accept", "application/json")
		resp, err := bountyHTTPClient.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("HackerOne API HTTP %d", resp.StatusCode)
		}
		var payload struct {
			Data []struct {
				Attributes struct {
					AssetType             string `json:"asset_type"`
					AssetIdentifier       string `json:"asset_identifier"`
					EligibleForSubmission *bool  `json:"eligible_for_submission"`
				} `json:"attributes"`
			} `json:"data"`
			Links struct {
				Next string `json:"next"`
			} `json:"links"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}
		for _, item := range payload.Data {
			a := item.Attributes
			if (a.EligibleForSubmission != nil && !*a.EligibleForSubmission) || isExcludedAssetType(a.AssetType) {
				continue
			}
			candidates = append(candidates, a.AssetIdentifier)
		}
		nextURL = strings.TrimSpace(payload.Links.Next)
		if nextURL != "" && !strings.HasPrefix(nextURL, hackerOneAPIBaseURL) {
			break
		}
	}
	return collectTargets(candidates, false), nil
}

func buildHackerOneRules(handle string, targets, providers []string, preset string) []model.Rule {
	return buildProgramRules(bountyPlatforms["hackerone"], handle, hackerOneSubmitURL(handle), targets, providers, preset)
}

func buildProgramRules(spec bountyPlatformSpec, handle, programURL string, targets, providers []string, preset string) []model.Rule {
	if programURL == "" {
		programURL = spec.BuildURL(handle)
	}
	seen := map[string]bool{}
	rules := make([]model.Rule, 0)
	add := func(ruleType, target, suffix, content, pattern string) {
		content = strings.TrimSpace(content)
		if content == "" || len(content) > h1MaxRuleContentLen {
			return
		}
		key := ruleType + "\x00" + content
		if seen[key] {
			return
		}
		seen[key] = true
		name := fmt.Sprintf("%s-%s:%s:%s:%s", spec.NamePrefix, handle, target, ruleType, suffix)
		desc := fmt.Sprintf("%s %s (%s)", spec.DisplayName, handle, target)
		rules = append(rules, model.Rule{
			RuleType:       ruleType,
			Name:           truncateRunes(name, h1MaxRuleNameLen),
			Content:        content,
			Desc:           truncateRunes(desc, h1MaxRuleDescLen),
			MatchPattern:   pattern,
			BountyPlatform: spec.ID,
			ProgramHandle:  truncateRunes(handle, 100),
			ProgramURL:     truncateRunes(programURL, 300),
			Status:         true,
		})
	}
	for _, t := range targets {
		quoted := t
		if strings.ContainsAny(t, ".-/") {
			quoted = `"` + t + `"`
		}
		for _, p := range providers {
			if p == "domain" {
				if strings.Contains(t, ".") && !strings.Contains(t, "/") {
					add("domain", t, "dns", t, "")
				}
				continue
			}
			switch preset {
			case "minimal":
				add(p, t, "scope", t, "")
			case "cloud":
				if p == "github" {
					for _, kw := range []string{"AKIA", "LTAI", "AKID"} {
						add(p, t, strings.ToLower(kw), quoted+" "+kw, h1CloudKeyPattern)
					}
				} else if p == "sourcegraph" {
					q := quoted + " (AKIA OR LTAI OR AKID)"
					if len(q) > h1MaxRuleContentLen {
						q = t
					}
					add(p, t, "cloud", q, h1CloudKeyPattern)
				} else {
					add(p, t, "cloud", t, h1CloudKeyPattern)
				}
			default: // bounty
				switch p {
				case "github":
					add(p, t, "akia", quoted+" AKIA", h1CloudKeyPattern)
					add(p, t, "secret", quoted+" secret", h1SecretPattern)
					add(p, t, "password", quoted+" password", h1SecretPattern)
				case "sourcegraph":
					q := quoted + " (AKIA OR LTAI OR AKID OR secret OR password OR token)"
					if len(q) > h1MaxRuleContentLen {
						q = t
					}
					add(p, t, "leaks", q, h1GeneralPattern)
				case "postman":
					add(p, t, "postman", t, h1PostmanPattern)
				default:
					add(p, t, "leaks", t, h1GeneralPattern)
				}
			}
		}
	}
	return rules
}

func h1ProgramMatches(p HackerOneProgramSummary, q string) bool {
	if strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(strings.ToLower(p.Handle), q) {
		return true
	}
	for _, t := range p.Targets {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}
	return false
}

func normalizeImportProviders(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		p := strings.ToLower(strings.TrimSpace(raw))
		if h1ValidProviders[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return []string{"github", "postman"}
	}
	return out
}

func normalizeH1Target(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`+"`()[]{}<>.,;:")
	if s == "" || strings.HasPrefix(s, "#") {
		return ""
	}
	if strings.Contains(s, "://") {
		if parsed, err := url.Parse(s); err == nil && parsed.Host != "" {
			host := strings.ToLower(parsed.Hostname())
			if host == "github.com" || host == "gitlab.com" {
				parts := strings.FieldsFunc(strings.Trim(parsed.Path, "/"), func(r rune) bool { return r == '/' })
				if len(parts) >= 2 {
					s = parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
				} else if len(parts) == 1 {
					s = parts[0]
				} else {
					return ""
				}
			} else {
				s = host
			}
		}
	}
	s = strings.TrimPrefix(s, "*.")
	s = strings.TrimPrefix(s, "*")
	s = strings.TrimPrefix(s, ".")
	if idx := strings.Index(s, "/"); idx > 0 && strings.Contains(s[:idx], ".") {
		s = s[:idx]
	}
	if idx := strings.LastIndex(s, ":"); idx > 0 {
		if _, err := strconv.Atoi(s[idx+1:]); err == nil {
			s = s[:idx]
		}
	}
	s = strings.TrimSpace(s)
	if len(s) < 2 || len(s) > 80 || strings.ContainsAny(s, " \t\r\n*<>#") {
		return ""
	}
	for _, r := range s {
		if r > 127 {
			return ""
		}
	}
	if strings.Contains(s, ".") && !strings.Contains(s, "/") {
		s = strings.ToLower(s)
		if ignoredTargetHosts[s] {
			return ""
		}
	}
	return s
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
