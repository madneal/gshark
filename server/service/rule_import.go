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
	defaultHackerOneFeedURL = "https://raw.githubusercontent.com/arkadiyt/bounty-targets-data/main/data/hackerone_data.json"
	defaultBugcrowdFeedURL  = "https://raw.githubusercontent.com/arkadiyt/bounty-targets-data/main/data/bugcrowd_data.json"
	hackerOneAPIBaseURL     = "https://api.hackerone.com/v1/hackers"
	h1FeedCacheTTL          = 15 * time.Minute

	h1MaxRuleContentLen = 100
	h1MaxRuleNameLen    = 100
	h1MaxRuleDescLen    = 300

	h1CloudKeyPattern  = `(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32})`
	h1SecretPattern    = `(?i)(password|passwd|secret|api[_-]?key|access[_-]?token|private[_-]?key|authorization)\s*[:=]\s*['"]?[^\s'"]{8,}`
	h1GeneralPattern   = `(?i)(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32}|(secret|password|api[_-]?key|access[_-]?token)\s*[:=]\s*['"]?[^\s'"]{8,})`
	h1PostmanPattern   = `(?i)(authorization|bearer|x-api-key|api[_-]?key|secret|token|password|AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22})`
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

var (
	h1HTTPClient = &http.Client{Timeout: 25 * time.Second}
	h1CacheMu    sync.Mutex
	h1FeedCache  []HackerOneProgramSummary
	h1CachedAt   time.Time
	h1CachedURL  string
	bcFeedCache  []HackerOneProgramSummary
	bcCachedAt   time.Time

	h1ExcludedTypes = map[string]bool{
		"CIDR": true, "IP_ADDRESS": true, "HARDWARE": true,
		"APPLE_STORE_APP_ID": true, "GOOGLE_PLAY_APP_ID": true,
		"DOWNLOADABLE_EXECUTABLES": true, "WINDOWS_APP_STORE_APP_ID": true,
	}
	bcExcludedTypes = map[string]bool{
		"android": true, "ios": true, "hardware": true,
		"iot": true, "ip_address": true, "network": true,
	}
	h1ValidProviders = map[string]bool{
		"github": true, "postman": true, "sourcegraph": true,
		"gitlab": true, "github_issue": true, "gist": true, "domain": true,
	}
)

func normalizeImportPlatform(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" || p == "hackerone" {
		return "hackerone", nil
	}
	if p == "bugcrowd" {
		return "bugcrowd", nil
	}
	return "", fmt.Errorf("暂不支持的众测平台: %s（目前支持 hackerone / bugcrowd）", raw)
}

func SearchHackerOnePrograms(ctx context.Context, query string, bountyOnly bool) ([]HackerOneProgramSummary, error) {
	return SearchBountyPrograms(ctx, "hackerone", query, bountyOnly)
}

func SearchBountyPrograms(ctx context.Context, platform, query string, bountyOnly bool) ([]HackerOneProgramSummary, error) {
	normPlatform, err := normalizeImportPlatform(platform)
	if err != nil {
		return nil, err
	}
	var all []HackerOneProgramSummary
	if normPlatform == "bugcrowd" {
		all, err = loadBugcrowdFeed(ctx)
	} else {
		all, err = loadHackerOneFeed(ctx)
	}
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
	platform, err := normalizeImportPlatform(req.Platform)
	if err != nil {
		return nil, err
	}
	handle := strings.TrimSpace(req.Handle)
	if handle == "" {
		return nil, fmt.Errorf("请提供 %s 项目 handle", platformDisplayName(platform))
	}
	if !isValidProgramHandle(handle) {
		return nil, fmt.Errorf("无效的 %s 项目 handle", platformDisplayName(platform))
	}
	providers := normalizeImportProviders(req.Providers)
	preset := strings.ToLower(strings.TrimSpace(req.Preset))
	if preset != "cloud" && preset != "minimal" {
		preset = "bounty"
	}

	var targets []string
	var programURL string
	if platform == "bugcrowd" {
		targets, programURL, err = fetchBugcrowdTargets(ctx, handle)
	} else {
		targets, err = fetchHackerOneTargets(ctx, handle)
		programURL = hackerOneSubmitURL(handle)
	}
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("未找到 %s 的有效域名或代码 Scope", handle)
	}

	rules := buildProgramRules(platform, handle, programURL, targets, providers, preset)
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
		Platform: platform,
		Handle:   handle,
		Targets:  len(targets),
		Created:  created,
		Skipped:  skipped,
	}, nil
}

func platformDisplayName(platform string) string {
	if platform == "bugcrowd" {
		return "Bugcrowd"
	}
	return "HackerOne"
}

func bugcrowdProgramURL(handle string) string {
	return "https://bugcrowd.com/engagements/" + url.PathEscape(handle)
}

func extractBugcrowdHandle(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	parts := strings.FieldsFunc(strings.Trim(parsed.Path, "/"), func(r rune) bool { return r == '/' })
	if len(parts) == 0 {
		return ""
	}
	handle := strings.TrimSpace(parts[len(parts)-1])
	if !isValidProgramHandle(handle) {
		return ""
	}
	return handle
}

func loadBugcrowdFeed(ctx context.Context) ([]HackerOneProgramSummary, error) {
	h1CacheMu.Lock()
	if len(bcFeedCache) > 0 && time.Since(bcCachedAt) < h1FeedCacheTTL {
		out := make([]HackerOneProgramSummary, len(bcFeedCache))
		copy(out, bcFeedCache)
		h1CacheMu.Unlock()
		return out, nil
	}
	h1CacheMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, defaultBugcrowdFeedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GShark")
	resp, err := h1HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取 Bugcrowd 公开库失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("拉取 Bugcrowd 公开库返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}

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
	for _, entry := range raw {
		handle := extractBugcrowdHandle(entry.URL)
		if handle == "" {
			continue
		}
		seen := map[string]bool{}
		targets := make([]string, 0)
		for _, s := range entry.Targets.InScope {
			if bcExcludedTypes[strings.ToLower(strings.TrimSpace(s.Type))] {
				continue
			}
			candidate := strings.TrimSpace(s.URI)
			if candidate == "" {
				candidate = strings.TrimSpace(s.Target)
			}
			// Skip prose labels (e.g. "Other", "Zendesk AI") or redacted blocks without domain/URL structure.
			if !strings.Contains(candidate, ".") && !strings.Contains(candidate, "://") {
				continue
			}
			if norm := normalizeH1Target(candidate); norm != "" && !seen[norm] {
				seen[norm] = true
				targets = append(targets, norm)
			}
		}
		if len(targets) == 0 {
			continue
		}
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			name = handle
		}
		u := sanitizeProgramURL(entry.URL)
		if u == "" {
			u = bugcrowdProgramURL(handle)
		}
		items = append(items, HackerOneProgramSummary{
			Handle:         handle,
			Name:           name,
			URL:            u,
			OffersBounties: entry.MaxPayout > 0,
			Targets:        targets,
		})
	}

	h1CacheMu.Lock()
	bcFeedCache = items
	bcCachedAt = time.Now()
	h1CacheMu.Unlock()
	return items, nil
}

func fetchBugcrowdTargets(ctx context.Context, handle string) ([]string, string, error) {
	feed, err := loadBugcrowdFeed(ctx)
	if err != nil {
		return nil, "", err
	}
	for _, p := range feed {
		if strings.EqualFold(p.Handle, handle) {
			return p.Targets, p.URL, nil
		}
	}
	return nil, "", fmt.Errorf("未在 Bugcrowd 公开库找到项目 %q", handle)
}

func loadHackerOneFeed(ctx context.Context) ([]HackerOneProgramSummary, error) {
	feedURL := strings.TrimSpace(global.GVA_CONFIG.Search.BountyFeedURL)
	if feedURL == "" {
		feedURL = defaultHackerOneFeedURL
	}
	h1CacheMu.Lock()
	if len(h1FeedCache) > 0 && h1CachedURL == feedURL && time.Since(h1CachedAt) < h1FeedCacheTTL {
		out := make([]HackerOneProgramSummary, len(h1FeedCache))
		copy(out, h1FeedCache)
		h1CacheMu.Unlock()
		return out, nil
	}
	h1CacheMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GShark")
	resp, err := h1HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取 HackerOne 公开库失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("拉取 HackerOne 公开库返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}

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
	for _, entry := range raw {
		handle := strings.TrimSpace(entry.Handle)
		if !isValidProgramHandle(handle) || (entry.SubmissionState != "" && !strings.EqualFold(entry.SubmissionState, "open")) {
			continue
		}
		seen := map[string]bool{}
		targets := make([]string, 0)
		for _, s := range entry.Targets.InScope {
			if (s.EligibleForSubmission != nil && !*s.EligibleForSubmission) || h1ExcludedTypes[strings.ToUpper(strings.TrimSpace(s.AssetType))] {
				continue
			}
			if norm := normalizeH1Target(s.AssetIdentifier); norm != "" && !seen[norm] {
				seen[norm] = true
				targets = append(targets, norm)
			}
		}
		if len(targets) == 0 {
			continue
		}
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			name = handle
		}
		u := sanitizeProgramURL(entry.URL)
		if u == "" {
			u = "https://hackerone.com/" + url.PathEscape(handle)
		}
		items = append(items, HackerOneProgramSummary{
			Handle:         handle,
			Name:           name,
			URL:            u,
			OffersBounties: entry.OffersBounties,
			Targets:        targets,
		})
	}

	h1CacheMu.Lock()
	h1FeedCache = items
	h1CachedAt = time.Now()
	h1CachedURL = feedURL
	h1CacheMu.Unlock()
	return items, nil
}

func fetchHackerOneTargets(ctx context.Context, handle string) ([]string, error) {
	user := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneUsername)
	token := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneToken)
	if user != "" && token != "" {
		if targets, err := fetchHackerOneAPITargets(ctx, user, token, handle); err == nil && len(targets) > 0 {
			return targets, nil
		}
	}
	feed, err := loadHackerOneFeed(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range feed {
		if strings.EqualFold(p.Handle, handle) {
			return p.Targets, nil
		}
	}
	return nil, fmt.Errorf("未在 HackerOne 公开库找到项目 %q（私密项目需在系统配置填写 HackerOne API Token）", handle)
}

func fetchHackerOneAPITargets(ctx context.Context, user, token, handle string) ([]string, error) {
	if !isValidProgramHandle(handle) {
		return nil, errors.New("invalid HackerOne program handle")
	}
	nextURL := fmt.Sprintf("%s/programs/%s/structured_scopes?page[size]=100", hackerOneAPIBaseURL, url.PathEscape(handle))
	seen := map[string]bool{}
	targets := make([]string, 0)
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
			if (a.EligibleForSubmission != nil && !*a.EligibleForSubmission) || h1ExcludedTypes[strings.ToUpper(strings.TrimSpace(a.AssetType))] {
				continue
			}
			if norm := normalizeH1Target(a.AssetIdentifier); norm != "" && !seen[norm] {
				seen[norm] = true
				targets = append(targets, norm)
			}
		}
		nextURL = strings.TrimSpace(payload.Links.Next)
		if nextURL != "" && !strings.HasPrefix(nextURL, hackerOneAPIBaseURL) {
			break
		}
	}
	return targets, nil
}

func buildHackerOneRules(handle string, targets, providers []string, preset string) []model.Rule {
	return buildProgramRules("hackerone", handle, hackerOneSubmitURL(handle), targets, providers, preset)
}

func buildProgramRules(platform, handle, programURL string, targets, providers []string, preset string) []model.Rule {
	namePrefix := "h1"
	descPrefix := "HackerOne"
	if platform == "bugcrowd" {
		namePrefix = "bc"
		descPrefix = "Bugcrowd"
		if programURL == "" {
			programURL = bugcrowdProgramURL(handle)
		}
	} else if programURL == "" {
		programURL = hackerOneSubmitURL(handle)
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
		name := fmt.Sprintf("%s-%s:%s:%s:%s", namePrefix, handle, target, ruleType, suffix)
		desc := fmt.Sprintf("%s %s (%s)", descPrefix, handle, target)
		rules = append(rules, model.Rule{
			RuleType:       ruleType,
			Name:           truncateRunes(name, h1MaxRuleNameLen),
			Content:        content,
			Desc:           truncateRunes(desc, h1MaxRuleDescLen),
			MatchPattern:   pattern,
			BountyPlatform: platform,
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
		if s == "github.com" || s == "gitlab.com" || s == "hackerone.com" || s == "bugcrowd.com" {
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
