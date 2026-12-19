package service

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/model/request"
	"gorm.io/gorm"
)

const (
	defaultBountyFeedURL = "https://raw.githubusercontent.com/arkadiyt/bounty-targets-data/main/data/hackerone_data.json"
	hackerOneAPIBase     = "https://api.hackerone.com/v1/hackers"
	bountyHTTPTimeout    = 30 * time.Second
	bountyFeedCacheTTL   = 15 * time.Minute
	bountyAPICacheTTL    = 5 * time.Minute

	bountyMaxRuleContentLen = 100
	bountyMaxRuleNameLen    = 100
	bountyMaxRuleDescLen    = 300
	bountyMaxRulePatternLen = 200

	bountyCloudKeyPattern   = `(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32})`
	bountySecretAssignRegex = `(?i)(password|passwd|secret|api[_-]?key|access[_-]?token|private[_-]?key|authorization)\s*[:=]\s*['"]?[^\s'"]{8,}`
	bountyDatabaseURIRegex  = `(?i)(jdbc:|mongodb(\+srv)?://|postgres(ql)?://|mysql://|redis://)[^\s'"]+`
	bountyGeneralLeakRegex  = `(?i)(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32}|(secret|password|api[_-]?key|access[_-]?token)\s*[:=]\s*['"]?[^\s'"]{8,})`
	bountyPostmanLeakRegex  = `(?i)(authorization|bearer|x-api-key|api[_-]?key|secret|token|password|AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22})`
)

var (
	bountyHTTPClient = &http.Client{Timeout: bountyHTTPTimeout}

	bountyCacheMu      sync.Mutex
	publicFeedCache    []DiscoveredBountyProgram
	publicFeedCachedAt time.Time
	publicFeedCacheURL string
	h1APICache         []DiscoveredBountyProgram
	h1APICachedAt      time.Time
	h1APICacheUser     string

	validBountyProviders = map[string]bool{
		"github":            true,
		"github_repository": true,
		"github_issue":      true,
		"gist":              true,
		"gitlab":            true,
		"postman":           true,
		"sourcegraph":       true,
		"domain":            true,
	}

	urlExtractRe    = regexp.MustCompile(`https?://[^\s"'<>()\[\]{}，。；、]+`)
	domainExtractRe = regexp.MustCompile(`(?i)(?:\*\.)?(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,18}(?::\d{1,5})?`)
	nonDomainTLDs   = map[string]bool{
		"js": true, "ts": true, "jsx": true, "tsx": true, "css": true, "scss": true, "less": true,
		"html": true, "htm": true, "xml": true, "json": true, "yaml": true, "yml": true, "toml": true,
		"png": true, "jpg": true, "jpeg": true, "gif": true, "svg": true, "webp": true, "ico": true,
		"pdf": true, "doc": true, "docx": true, "xls": true, "xlsx": true, "ppt": true, "pptx": true,
		"zip": true, "tar": true, "gz": true, "rar": true, "7z": true, "apk": true, "ipa": true,
		"exe": true, "dll": true, "so": true, "dmg": true, "pkg": true, "deb": true, "rpm": true,
		"txt": true, "md": true, "csv": true, "log": true, "sql": true, "env": true, "ini": true,
		"conf": true, "cfg": true, "go": true, "py": true, "java": true, "php": true, "rb": true,
		"sh": true, "bat": true, "ps1": true, "vue": true, "map": true, "lock": true,
	}
)

type DiscoveredBountyProgram struct {
	Platform       string   `json:"platform"`
	Handle         string   `json:"handle"`
	Name           string   `json:"name"`
	URL            string   `json:"url"`
	SubmissionURL  string   `json:"submissionUrl"`
	OffersBounties bool     `json:"offersBounties"`
	IsPrivate      bool     `json:"isPrivate"`
	Targets        []string `json:"targets"`
	TargetCount    int      `json:"targetCount"`
	Imported       bool     `json:"imported"`
	ProgramID      uint     `json:"programId,omitempty"`
}

type BountySyncResult struct {
	Program      model.BountyProgram `json:"program"`
	TotalTargets int                 `json:"totalTargets"`
	Created      int                 `json:"created"`
	Updated      int                 `json:"updated"`
	Disabled     int                 `json:"disabled"`
	TotalRules   int                 `json:"totalRules"`
}

func DiscoverBountyPrograms(ctx context.Context, req request.BountyDiscoverReq) ([]DiscoveredBountyProgram, int64, bool, error) {
	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source == "" {
		source = "hackerone_public"
	}
	h1Configured := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneUsername) != "" &&
		strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneToken) != ""

	var all []DiscoveredBountyProgram
	var err error
	switch source {
	case "hackerone_public":
		all, err = loadHackerOnePublicFeed(ctx, req.Refresh)
	case "hackerone_api":
		if !h1Configured {
			return nil, 0, false, errors.New("请先在「系统工具 -> 系统配置」中填写 HackerOne Username 和 API Token")
		}
		all, err = loadHackerOneAPIPrograms(ctx, req.Refresh)
	default:
		return nil, 0, h1Configured, fmt.Errorf("不支持的平台数据源: %s", source)
	}
	if err != nil {
		return nil, 0, h1Configured, err
	}

	query := strings.ToLower(strings.TrimSpace(req.Query))
	filtered := make([]DiscoveredBountyProgram, 0, len(all))
	for _, item := range all {
		if req.BountyOnly && !item.OffersBounties {
			continue
		}
		if query != "" && !matchesDiscoveredProgram(item, query) {
			continue
		}
		filtered = append(filtered, item)
	}

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].OffersBounties != filtered[j].OffersBounties {
			return filtered[i].OffersBounties
		}
		if filtered[i].TargetCount != filtered[j].TargetCount {
			return filtered[i].TargetCount > filtered[j].TargetCount
		}
		return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
	})

	total := int64(len(filtered))
	page := req.Page
	if page < 1 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	start := (page - 1) * pageSize
	if start >= len(filtered) {
		return []DiscoveredBountyProgram{}, total, h1Configured, nil
	}
	end := start + pageSize
	if end > len(filtered) {
		end = len(filtered)
	}
	pageItems := make([]DiscoveredBountyProgram, end-start)
	copy(pageItems, filtered[start:end])

	markImportedPrograms(pageItems)
	return pageItems, total, h1Configured, nil
}

func matchesDiscoveredProgram(p DiscoveredBountyProgram, query string) bool {
	if strings.Contains(strings.ToLower(p.Name), query) || strings.Contains(strings.ToLower(p.Handle), query) {
		return true
	}
	for _, t := range p.Targets {
		if strings.Contains(strings.ToLower(t), query) {
			return true
		}
	}
	return false
}

func markImportedPrograms(items []DiscoveredBountyProgram) {
	if global.GVA_DB == nil || len(items) == 0 {
		return
	}
	handles := make([]string, 0, len(items))
	for _, item := range items {
		handles = append(handles, item.Handle)
	}
	var existing []model.BountyProgram
	if err := global.GVA_DB.Select("id", "platform", "handle").
		Where("platform = ? AND handle IN ?", "hackerone", handles).
		Find(&existing).Error; err != nil {
		return
	}
	byHandle := make(map[string]uint, len(existing))
	for _, row := range existing {
		byHandle[strings.ToLower(row.Handle)] = row.ID
	}
	for i := range items {
		if id, ok := byHandle[strings.ToLower(items[i].Handle)]; ok {
			items[i].Imported = true
			items[i].ProgramID = id
		}
	}
}

func loadHackerOnePublicFeed(ctx context.Context, refresh bool) ([]DiscoveredBountyProgram, error) {
	feedURL := strings.TrimSpace(global.GVA_CONFIG.Search.BountyFeedURL)
	if feedURL == "" {
		feedURL = defaultBountyFeedURL
	}

	bountyCacheMu.Lock()
	if !refresh && len(publicFeedCache) > 0 && publicFeedCacheURL == feedURL && time.Since(publicFeedCachedAt) < bountyFeedCacheTTL {
		cached := make([]DiscoveredBountyProgram, len(publicFeedCache))
		copy(cached, publicFeedCache)
		bountyCacheMu.Unlock()
		return cached, nil
	}
	bountyCacheMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GShark-Bounty-Sync")
	resp, err := bountyHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取 HackerOne 公开项目库失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("拉取 HackerOne 公开项目库返回 HTTP %d", resp.StatusCode)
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
		return nil, fmt.Errorf("解析 HackerOne 公开项目库 JSON 失败: %w", err)
	}

	programs := make([]DiscoveredBountyProgram, 0, len(raw))
	for _, entry := range raw {
		handle := strings.TrimSpace(entry.Handle)
		if handle == "" {
			continue
		}
		if entry.SubmissionState != "" && !strings.EqualFold(entry.SubmissionState, "open") {
			continue
		}
		targets := make([]string, 0)
		seen := make(map[string]bool)
		for _, scope := range entry.Targets.InScope {
			if scope.EligibleForSubmission != nil && !*scope.EligibleForSubmission {
				continue
			}
			if isExcludedAssetType(scope.AssetType) {
				continue
			}
			normalized := normalizeScopeTarget(scope.AssetIdentifier)
			if normalized == "" || seen[normalized] {
				continue
			}
			seen[normalized] = true
			targets = append(targets, normalized)
		}
		if len(targets) == 0 {
			continue
		}
		programURL := strings.TrimSpace(entry.URL)
		if programURL == "" {
			programURL = "https://hackerone.com/" + handle
		}
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			name = handle
		}
		programs = append(programs, DiscoveredBountyProgram{
			Platform:       "hackerone",
			Handle:         handle,
			Name:           name,
			URL:            programURL,
			SubmissionURL:  strings.TrimRight(programURL, "/") + "/reports/new",
			OffersBounties: entry.OffersBounties,
			IsPrivate:      false,
			Targets:        targets,
			TargetCount:    len(targets),
		})
	}

	bountyCacheMu.Lock()
	publicFeedCache = programs
	publicFeedCachedAt = time.Now()
	publicFeedCacheURL = feedURL
	bountyCacheMu.Unlock()

	result := make([]DiscoveredBountyProgram, len(programs))
	copy(result, programs)
	return result, nil
}

func loadHackerOneAPIPrograms(ctx context.Context, refresh bool) ([]DiscoveredBountyProgram, error) {
	username := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneUsername)
	token := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneToken)
	if username == "" || token == "" {
		return nil, errors.New("HackerOne API 凭证未配置")
	}

	bountyCacheMu.Lock()
	if !refresh && len(h1APICache) > 0 && h1APICacheUser == username && time.Since(h1APICachedAt) < bountyAPICacheTTL {
		cached := make([]DiscoveredBountyProgram, len(h1APICache))
		copy(cached, h1APICache)
		bountyCacheMu.Unlock()
		return cached, nil
	}
	bountyCacheMu.Unlock()

	programs := make([]DiscoveredBountyProgram, 0)
	nextURL := hackerOneAPIBase + "/programs?page[size]=100"
	for page := 0; page < 5 && nextURL != ""; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth(username, token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "GShark-Bounty-Sync")

		resp, err := bountyHTTPClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("调用 HackerOne API 失败: %w", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("HackerOne API 认证失败（HTTP %d），请检查 Username 和 API Token", resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("HackerOne API 返回 HTTP %d", resp.StatusCode)
		}

		var payload struct {
			Data []struct {
				Attributes struct {
					Handle          string `json:"handle"`
					Name            string `json:"name"`
					SubmissionState string `json:"submission_state"`
					State           string `json:"state"`
					OffersBounties  bool   `json:"offers_bounties"`
				} `json:"attributes"`
			} `json:"data"`
			Links struct {
				Next string `json:"next"`
			} `json:"links"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("解析 HackerOne API 响应失败: %w", err)
		}

		for _, item := range payload.Data {
			attr := item.Attributes
			handle := strings.TrimSpace(attr.Handle)
			if handle == "" {
				continue
			}
			if attr.SubmissionState != "" && !strings.EqualFold(attr.SubmissionState, "open") {
				continue
			}
			name := strings.TrimSpace(attr.Name)
			if name == "" {
				name = handle
			}
			programURL := "https://hackerone.com/" + handle
			programs = append(programs, DiscoveredBountyProgram{
				Platform:       "hackerone",
				Handle:         handle,
				Name:           name,
				URL:            programURL,
				SubmissionURL:  programURL + "/reports/new",
				OffersBounties: attr.OffersBounties,
				IsPrivate:      attr.State == "soft_launched",
				Targets:        []string{},
			})
		}
		nextURL = payload.Links.Next
	}

	bountyCacheMu.Lock()
	h1APICache = programs
	h1APICachedAt = time.Now()
	h1APICacheUser = username
	bountyCacheMu.Unlock()

	result := make([]DiscoveredBountyProgram, len(programs))
	copy(result, programs)
	return result, nil
}

func fetchHackerOneAPIScopes(ctx context.Context, handle string) ([]string, error) {
	username := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneUsername)
	token := strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneToken)
	if username == "" || token == "" {
		return nil, errors.New("HackerOne API 凭证未配置")
	}
	nextURL := fmt.Sprintf("%s/programs/%s/structured_scopes?page[size]=100", hackerOneAPIBase, url.PathEscape(handle))
	targets := make([]string, 0)
	seen := make(map[string]bool)
	for page := 0; page < 5 && nextURL != ""; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, err
		}
		req.SetBasicAuth(username, token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "GShark-Bounty-Sync")

		resp, err := bountyHTTPClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("拉取 HackerOne 项目 %s Scope 失败: %w", handle, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("拉取 HackerOne 项目 %s Scope 返回 HTTP %d", handle, resp.StatusCode)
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
			attr := item.Attributes
			if attr.EligibleForSubmission != nil && !*attr.EligibleForSubmission {
				continue
			}
			if isExcludedAssetType(attr.AssetType) {
				continue
			}
			normalized := normalizeScopeTarget(attr.AssetIdentifier)
			if normalized == "" || seen[normalized] {
				continue
			}
			seen[normalized] = true
			targets = append(targets, normalized)
		}
		nextURL = payload.Links.Next
	}
	return targets, nil
}

func fetchHackerOneRemoteTargets(ctx context.Context, handle string) ([]string, error) {
	if strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneUsername) != "" &&
		strings.TrimSpace(global.GVA_CONFIG.Search.HackerOneToken) != "" {
		targets, err := fetchHackerOneAPIScopes(ctx, handle)
		if err == nil && len(targets) > 0 {
			return targets, nil
		}
	}
	feed, err := loadHackerOnePublicFeed(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, p := range feed {
		if strings.EqualFold(p.Handle, handle) {
			return p.Targets, nil
		}
	}
	return nil, fmt.Errorf("未在 HackerOne 公开项目库中找到 %s 的 Scope，可配置 HackerOne API Token 拉取私密项目", handle)
}

func ExtractScopeTargetsFromText(raw string) []string {
	trimmed := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if trimmed == "" {
		return []string{}
	}

	candidates := make([]string, 0)
	firstLine, _, _ := strings.Cut(trimmed, "\n")
	lowerFirst := strings.ToLower(strings.TrimSpace(firstLine))
	if strings.Contains(lowerFirst, ",") && (strings.Contains(lowerFirst, "identifier") || strings.Contains(lowerFirst, "asset_type")) {
		if csvItems, err := parseBountyScopeCSV(trimmed); err == nil && len(csvItems) > 0 {
			candidates = append(candidates, csvItems...)
		}
	}

	if len(candidates) == 0 {
		for _, u := range urlExtractRe.FindAllString(trimmed, -1) {
			candidates = append(candidates, u)
		}
		for _, d := range domainExtractRe.FindAllString(trimmed, -1) {
			candidates = append(candidates, d)
		}
		// Also accept clean single-token lines (e.g. brand keywords or org/repo) when the user pasted a plain list.
		for _, line := range strings.Split(trimmed, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
				continue
			}
			if !strings.ContainsAny(line, " \t，。；、,") && len(line) >= 3 && len(line) <= 80 {
				candidates = append(candidates, line)
			}
		}
	}

	return normalizeTargetSlice(candidates)
}

func parseBountyScopeCSV(content string) ([]string, error) {
	reader := csv.NewReader(strings.NewReader(content))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, err
	}
	idCol, typeCol, eligibleCol := -1, -1, -1
	for i, col := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(col)) {
		case "identifier", "asset", "domain", "target":
			if idCol < 0 {
				idCol = i
			}
		case "asset_type", "type":
			if typeCol < 0 {
				typeCol = i
			}
		case "eligible_for_submission", "in_scope":
			if eligibleCol < 0 {
				eligibleCol = i
			}
		}
	}
	if idCol < 0 {
		return nil, errors.New("missing identifier column")
	}
	items := make([]string, 0, len(rows)-1)
	for _, row := range rows[1:] {
		if idCol >= len(row) {
			continue
		}
		if eligibleCol >= 0 && eligibleCol < len(row) {
			val := strings.ToLower(strings.TrimSpace(row[eligibleCol]))
			if val == "false" || val == "0" || val == "no" {
				continue
			}
		}
		if typeCol >= 0 && typeCol < len(row) && isExcludedAssetType(row[typeCol]) {
			continue
		}
		if v := strings.TrimSpace(row[idCol]); v != "" {
			items = append(items, v)
		}
	}
	return items, nil
}

func isExcludedAssetType(assetType string) bool {
	switch strings.ToUpper(strings.TrimSpace(assetType)) {
	case "CIDR", "IP_ADDRESS", "HARDWARE", "APPLE_STORE_APP_ID", "GOOGLE_PLAY_APP_ID", "DOWNLOADABLE_EXECUTABLES", "WINDOWS_APP_STORE_APP_ID":
		return true
	default:
		return false
	}
}

func normalizeTargetSlice(raw []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		norm := normalizeScopeTarget(item)
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		result = append(result, norm)
	}
	return result
}

func normalizeScopeTarget(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`+"`()[]{}<>.,;:，。；、")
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
	if idx := strings.Index(s, "/"); idx > 0 {
		hostPart := s[:idx]
		if strings.Contains(hostPart, ".") {
			s = hostPart
		}
	}
	if idx := strings.LastIndex(s, ":"); idx > 0 {
		if _, err := strconv.Atoi(s[idx+1:]); err == nil {
			s = s[:idx]
		}
	}
	s = strings.TrimSpace(s)
	if len(s) < 2 || len(s) > 80 || strings.ContainsAny(s, " \t\r\n") {
		return ""
	}
	if strings.Contains(s, ".") && !strings.Contains(s, "/") {
		s = strings.ToLower(s)
		parts := strings.Split(s, ".")
		tld := parts[len(parts)-1]
		if nonDomainTLDs[tld] {
			return ""
		}
		if s == "github.com" || s == "gitlab.com" || s == "hackerone.com" {
			return ""
		}
	}
	return s
}

func GetBountyProgramList(info request.BountyProgramSearch) (error, []model.BountyProgram, int64) {
	db := global.GVA_DB.Model(&model.BountyProgram{})
	if p := strings.TrimSpace(info.Platform); p != "" {
		db = db.Where("platform = ?", p)
	}
	if q := strings.TrimSpace(info.Query); q != "" {
		like := "%" + q + "%"
		db = db.Where("name LIKE ? OR handle LIKE ? OR targets_json LIKE ?", like, like, like)
	}
	var programs []model.BountyProgram
	total, err := Paginate(db, info.Page, info.PageSize, &programs, "id desc")
	if err != nil {
		return err, nil, 0
	}
	populateBountyProgramStats(programs)
	return nil, programs, total
}

func populateBountyProgramStats(programs []model.BountyProgram) {
	if len(programs) == 0 {
		return
	}
	ids := make([]uint, 0, len(programs))
	for i := range programs {
		programs[i].Targets = decodeTargetsJSON(programs[i].TargetsJSON)
		ids = append(ids, programs[i].ID)
	}
	if global.GVA_DB == nil {
		return
	}
	type countRow struct {
		ProgramID   uint
		TotalCount  int64
		ActiveCount int64
	}
	var rows []countRow
	if err := global.GVA_DB.Table("rule").
		Select("program_id, COUNT(*) AS total_count, SUM(CASE WHEN status = 1 THEN 1 ELSE 0 END) AS active_count").
		Where("program_id IN ? AND deleted_at IS NULL", ids).
		Group("program_id").
		Scan(&rows).Error; err != nil {
		return
	}
	byID := make(map[uint]countRow, len(rows))
	for _, r := range rows {
		byID[r.ProgramID] = r
	}
	for i := range programs {
		if stats, ok := byID[programs[i].ID]; ok {
			programs[i].RuleCount = stats.TotalCount
			programs[i].ActiveRules = stats.ActiveCount
		}
	}
}

func CreateOrImportBountyProgram(ctx context.Context, req request.CreateBountyProgramReq) (*BountySyncResult, error) {
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	if platform == "" {
		platform = "custom"
	}
	name := strings.TrimSpace(req.Name)
	handle := strings.TrimSpace(req.Handle)
	if handle == "" {
		handle = slugifyHandle(name)
	}
	if name == "" {
		name = handle
	}
	if handle == "" {
		return nil, errors.New("项目名称或 Handle 不能为空")
	}

	providers, err := normalizeBountyProviders(req.Providers)
	if err != nil {
		return nil, err
	}
	preset := normalizeBountyPreset(req.Preset)

	targets := normalizeTargetSlice(req.Targets)
	if strings.TrimSpace(req.RawScopeText) != "" {
		targets = normalizeTargetSlice(append(targets, ExtractScopeTargetsFromText(req.RawScopeText)...))
	}
	if platform == "hackerone" && (req.FetchRemote || len(targets) == 0) {
		remoteTargets, fetchErr := fetchHackerOneRemoteTargets(ctx, handle)
		if fetchErr != nil && len(targets) == 0 {
			return nil, fetchErr
		}
		if len(remoteTargets) > 0 {
			targets = remoteTargets
		}
	}
	if len(targets) == 0 {
		return nil, errors.New("未能提取到有效资产目标，请至少输入一个域名或关键词")
	}

	programURL := strings.TrimSpace(req.URL)
	submissionURL := strings.TrimSpace(req.SubmissionURL)
	if platform == "hackerone" {
		if programURL == "" {
			programURL = "https://hackerone.com/" + handle
		}
		if submissionURL == "" {
			submissionURL = strings.TrimRight(programURL, "/") + "/reports/new"
		}
	}

	status := true
	if req.Status != nil {
		status = *req.Status
	}
	syncNow := true
	if req.SyncNow != nil {
		syncNow = *req.SyncNow
	}

	var program model.BountyProgram
	err = global.GVA_DB.Where("platform = ? AND handle = ?", platform, handle).First(&program).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	targetsJSON := encodeTargetsJSON(targets)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		program = model.BountyProgram{
			Platform:       platform,
			Handle:         handle,
			Name:           name,
			URL:            programURL,
			SubmissionURL:  submissionURL,
			OffersBounties: req.OffersBounties,
			IsPrivate:      req.IsPrivate,
			TargetsJSON:    targetsJSON,
			Providers:      strings.Join(providers, ","),
			Preset:         preset,
			Status:         status,
		}
		if err := global.GVA_DB.Create(&program).Error; err != nil {
			return nil, err
		}
	} else {
		program.Name = name
		if programURL != "" {
			program.URL = programURL
		}
		if submissionURL != "" {
			program.SubmissionURL = submissionURL
		}
		program.OffersBounties = req.OffersBounties
		program.IsPrivate = req.IsPrivate
		program.TargetsJSON = targetsJSON
		program.Providers = strings.Join(providers, ",")
		program.Preset = preset
		program.Status = status
		if err := global.GVA_DB.Save(&program).Error; err != nil {
			return nil, err
		}
	}

	program.Targets = targets
	if !syncNow {
		programs := []model.BountyProgram{program}
		populateBountyProgramStats(programs)
		return &BountySyncResult{Program: programs[0], TotalTargets: len(targets)}, nil
	}
	return syncProgramRulesInternal(&program)
}

func UpdateBountyProgram(req request.UpdateBountyProgramReq) (*BountySyncResult, error) {
	if req.ID == 0 {
		return nil, errors.New("缺少项目 ID")
	}
	var program model.BountyProgram
	if err := global.GVA_DB.First(&program, req.ID).Error; err != nil {
		return nil, err
	}
	providers, err := normalizeBountyProviders(req.Providers)
	if err != nil {
		return nil, err
	}
	targets := normalizeTargetSlice(req.Targets)
	if len(targets) == 0 {
		return nil, errors.New("资产目标列表不能为空")
	}
	if strings.TrimSpace(req.Name) != "" {
		program.Name = strings.TrimSpace(req.Name)
	}
	program.URL = strings.TrimSpace(req.URL)
	program.SubmissionURL = strings.TrimSpace(req.SubmissionURL)
	program.OffersBounties = req.OffersBounties
	program.TargetsJSON = encodeTargetsJSON(targets)
	program.Providers = strings.Join(providers, ",")
	program.Preset = normalizeBountyPreset(req.Preset)
	program.Status = req.Status
	if err := global.GVA_DB.Save(&program).Error; err != nil {
		return nil, err
	}
	program.Targets = targets
	if req.SyncNow {
		return syncProgramRulesInternal(&program)
	}
	programs := []model.BountyProgram{program}
	populateBountyProgramStats(programs)
	return &BountySyncResult{Program: programs[0], TotalTargets: len(targets)}, nil
}

func SyncBountyProgram(ctx context.Context, req request.SyncBountyProgramReq) (*BountySyncResult, error) {
	if req.ID == 0 {
		return nil, errors.New("缺少项目 ID")
	}
	var program model.BountyProgram
	if err := global.GVA_DB.First(&program, req.ID).Error; err != nil {
		return nil, err
	}
	targets := decodeTargetsJSON(program.TargetsJSON)
	if program.Platform == "hackerone" && req.FetchRemote {
		remoteTargets, err := fetchHackerOneRemoteTargets(ctx, program.Handle)
		if err != nil {
			return nil, err
		}
		if len(remoteTargets) > 0 {
			targets = remoteTargets
			program.TargetsJSON = encodeTargetsJSON(targets)
		}
	}
	program.Targets = targets
	return syncProgramRulesInternal(&program)
}

func SwitchBountyProgramStatus(req request.SwitchBountyStatusReq) error {
	if req.ID == 0 {
		return errors.New("缺少项目 ID")
	}
	return global.GVA_DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.BountyProgram{}).Where("id = ?", req.ID).Update("status", req.Status).Error; err != nil {
			return err
		}
		return tx.Model(&model.Rule{}).Where("program_id = ?", req.ID).Update("status", req.Status).Error
	})
}

func DeleteBountyProgram(req request.DeleteBountyProgramReq) error {
	if req.ID == 0 {
		return errors.New("缺少项目 ID")
	}
	return global.GVA_DB.Transaction(func(tx *gorm.DB) error {
		if req.DeleteRules {
			if err := tx.Where("program_id = ?", req.ID).Delete(&model.Rule{}).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(&model.Rule{}).Where("program_id = ?", req.ID).Update("program_id", 0).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.BountyProgram{}, req.ID).Error
	})
}

func syncProgramRulesInternal(program *model.BountyProgram) (*BountySyncResult, error) {
	providers, err := normalizeBountyProviders(program.Providers)
	if err != nil {
		return nil, err
	}
	preset := normalizeBountyPreset(program.Preset)
	targets := normalizeTargetSlice(program.Targets)
	if len(targets) == 0 {
		targets = decodeTargetsJSON(program.TargetsJSON)
	}
	desired := generateBountyRules(program, targets, providers, preset)

	desiredKeys := make(map[string]bool, len(desired))
	for _, r := range desired {
		desiredKeys[bountyRuleKey(r.RuleType, r.Content)] = true
	}

	created, updated, disabled := 0, 0, 0
	err = global.GVA_DB.Transaction(func(tx *gorm.DB) error {
		var ownedRules []model.Rule
		if err := tx.Where("program_id = ?", program.ID).Find(&ownedRules).Error; err != nil {
			return err
		}
		for _, existing := range ownedRules {
			if !desiredKeys[bountyRuleKey(existing.RuleType, existing.Content)] && existing.Status {
				if err := tx.Model(&model.Rule{}).Where("id = ?", existing.ID).Update("status", false).Error; err != nil {
					return err
				}
				disabled++
			}
		}

		for _, rule := range desired {
			var existing model.Rule
			findErr := tx.Where("rule_type = ? AND content = ?", rule.RuleType, rule.Content).First(&existing).Error
			if errors.Is(findErr, gorm.ErrRecordNotFound) {
				if err := tx.Create(&rule).Error; err != nil {
					return err
				}
				created++
				continue
			}
			if findErr != nil {
				return findErr
			}
			updates := map[string]interface{}{
				"match_pattern": rule.MatchPattern,
				"status":        program.Status,
			}
			if existing.ProgramID == 0 || existing.ProgramID == program.ID {
				updates["program_id"] = program.ID
			}
			if err := tx.Model(&model.Rule{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
				return err
			}
			updated++
		}

		now := time.Now()
		program.LastSyncedAt = &now
		program.TargetsJSON = encodeTargetsJSON(targets)
		return tx.Model(&model.BountyProgram{}).Where("id = ?", program.ID).Updates(map[string]interface{}{
			"targets_json":   program.TargetsJSON,
			"last_synced_at": program.LastSyncedAt,
		}).Error
	})
	if err != nil {
		return nil, err
	}

	programs := []model.BountyProgram{*program}
	populateBountyProgramStats(programs)
	return &BountySyncResult{
		Program:      programs[0],
		TotalTargets: len(targets),
		Created:      created,
		Updated:      updated,
		Disabled:     disabled,
		TotalRules:   len(desired),
	}, nil
}

func generateBountyRules(program *model.BountyProgram, targets, providers []string, preset string) []model.Rule {
	seen := make(map[string]bool)
	rules := make([]model.Rule, 0, len(targets)*len(providers))
	prefix := program.Handle
	if program.Platform != "" {
		prefix = program.Platform + "-" + program.Handle
	}

	addRule := func(ruleType, target, suffix, content, pattern, desc string) {
		content = strings.TrimSpace(content)
		if content == "" || len(content) > bountyMaxRuleContentLen {
			return
		}
		if len(pattern) > bountyMaxRulePatternLen {
			pattern = ""
		}
		key := bountyRuleKey(ruleType, content)
		if seen[key] {
			return
		}
		seen[key] = true
		rules = append(rules, model.Rule{
			RuleType:     ruleType,
			Name:         formatBountyRuleName(prefix, target, ruleType, suffix),
			Content:      content,
			Desc:         truncateBountyRunes(desc, bountyMaxRuleDescLen),
			MatchPattern: pattern,
			Status:       program.Status,
			ProgramID:    program.ID,
		})
	}

	for _, target := range targets {
		quoted := quoteBountyTarget(target)
		label := program.Name + " (" + target + ")"
		for _, provider := range providers {
			if provider == "domain" {
				if strings.Contains(target, ".") && !strings.Contains(target, "/") {
					addRule("domain", target, "dns", target, "", "众测域名扫描: "+label)
				}
				continue
			}

			switch preset {
			case "minimal":
				addRule(provider, target, "scope", target, "", "众测资产监控: "+label)
			case "cloud":
				if provider == "github" || provider == "sourcegraph" {
					query := quoted + " (AKIA OR LTAI OR AKID)"
					if len(query) > bountyMaxRuleContentLen {
						query = target
					}
					addRule(provider, target, "cloud", query, bountyCloudKeyPattern, "众测云密钥监控: "+label)
				} else {
					addRule(provider, target, "cloud", target, bountyCloudKeyPattern, "众测云密钥监控: "+label)
				}
			default: // bounty
				switch provider {
				case "github":
					cloudQuery := quoted + " (AKIA OR LTAI OR AKID)"
					if len(cloudQuery) > bountyMaxRuleContentLen {
						cloudQuery = target
					}
					addRule(provider, target, "cloud", cloudQuery, bountyCloudKeyPattern, "众测云密钥监控: "+label)
					secretQuery := quoted + " (password OR secret OR token OR apikey)"
					if len(secretQuery) <= bountyMaxRuleContentLen {
						addRule(provider, target, "secrets", secretQuery, bountySecretAssignRegex, "众测敏感凭据监控: "+label)
					}
					dbQuery := quoted + " (jdbc: OR mongodb:// OR postgres:// OR redis://)"
					if len(dbQuery) <= bountyMaxRuleContentLen {
						addRule(provider, target, "db", dbQuery, bountyDatabaseURIRegex, "众测数据库连接串监控: "+label)
					}
				case "sourcegraph":
					sgQuery := quoted + " (AKIA OR LTAI OR AKID OR secret OR password OR token)"
					if len(sgQuery) > bountyMaxRuleContentLen {
						sgQuery = target
					}
					addRule(provider, target, "leaks", sgQuery, bountyGeneralLeakRegex, "众测 Sourcegraph 泄露监控: "+label)
				case "postman":
					addRule(provider, target, "postman", target, bountyPostmanLeakRegex, "众测 Postman 泄露监控: "+label)
				case "gitlab":
					addRule(provider, target, "gitlab", target, bountyGeneralLeakRegex, "众测 GitLab 泄露监控: "+label)
				default:
					addRule(provider, target, "leaks", target, bountyGeneralLeakRegex, "众测敏感信息监控: "+label)
				}
			}
		}
	}
	return rules
}

// FindProgramIDByKeyword resolves the owning bounty program ID for a matched rule keyword.
func FindProgramIDByKeyword(keyword string) uint {
	if global.GVA_DB == nil || strings.TrimSpace(keyword) == "" {
		return 0
	}
	var rule model.Rule
	if err := global.GVA_DB.Select("program_id").
		Where("content = ? AND program_id > 0", keyword).
		First(&rule).Error; err != nil {
		return 0
	}
	return rule.ProgramID
}

// EnrichSearchResultsWithPrograms attaches bounty program name, platform, and submission URL
// to search results for display and direct reporting in the Web UI.
func EnrichSearchResultsWithPrograms(results []model.SearchResult) {
	if global.GVA_DB == nil || len(results) == 0 {
		return
	}
	programIDs := make(map[uint]bool)
	missingKeywords := make(map[string]bool)
	for _, r := range results {
		if r.ProgramID > 0 {
			programIDs[r.ProgramID] = true
		} else if r.Keyword != "" {
			missingKeywords[r.Keyword] = true
		}
	}

	keywordToProgramID := make(map[string]uint)
	if len(missingKeywords) > 0 {
		kws := make([]string, 0, len(missingKeywords))
		for kw := range missingKeywords {
			kws = append(kws, kw)
		}
		var rules []model.Rule
		if err := global.GVA_DB.Select("content", "program_id").
			Where("content IN ? AND program_id > 0", kws).
			Find(&rules).Error; err == nil {
			for _, rule := range rules {
				keywordToProgramID[rule.Content] = rule.ProgramID
				programIDs[rule.ProgramID] = true
			}
		}
	}

	if len(programIDs) == 0 {
		return
	}
	ids := make([]uint, 0, len(programIDs))
	for id := range programIDs {
		ids = append(ids, id)
	}
	var programs []model.BountyProgram
	if err := global.GVA_DB.Select("id", "name", "platform", "submission_url", "url").
		Where("id IN ?", ids).
		Find(&programs).Error; err != nil {
		return
	}
	byID := make(map[uint]model.BountyProgram, len(programs))
	for _, p := range programs {
		byID[p.ID] = p
	}

	for i := range results {
		pid := results[i].ProgramID
		if pid == 0 {
			pid = keywordToProgramID[results[i].Keyword]
		}
		if p, ok := byID[pid]; ok {
			results[i].ProgramID = p.ID
			results[i].ProgramName = p.Name
			results[i].ProgramPlatform = p.Platform
			results[i].SubmissionURL = p.SubmissionURL
			if results[i].SubmissionURL == "" {
				results[i].SubmissionURL = p.URL
			}
		}
	}
}

func normalizeBountyProviders(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{"github", "postman", "sourcegraph"}, nil
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool)
	providers := make([]string, 0, len(parts))
	for _, part := range parts {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if !validBountyProviders[p] {
			return nil, fmt.Errorf("不支持的扫描源: %s", p)
		}
		if !seen[p] {
			seen[p] = true
			providers = append(providers, p)
		}
	}
	if len(providers) == 0 {
		return nil, errors.New("至少选择一个扫描源")
	}
	return providers, nil
}

func normalizeBountyPreset(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "cloud":
		return "cloud"
	case "minimal":
		return "minimal"
	default:
		return "bounty"
	}
}

func quoteBountyTarget(target string) string {
	if strings.ContainsAny(target, ".-/") {
		return `"` + target + `"`
	}
	return target
}

func formatBountyRuleName(prefix, target, provider, suffix string) string {
	parts := make([]string, 0, 4)
	if prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, target, provider)
	if suffix != "" && suffix != provider {
		parts = append(parts, suffix)
	}
	return truncateBountyRunes(strings.Join(parts, ":"), bountyMaxRuleNameLen)
}

func truncateBountyRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func bountyRuleKey(ruleType, content string) string {
	return strings.ToLower(strings.TrimSpace(ruleType)) + "\x00" + strings.TrimSpace(content)
}

func encodeTargetsJSON(targets []string) string {
	data, err := json.Marshal(targets)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeTargetsJSON(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var targets []string
	if err := json.Unmarshal([]byte(raw), &targets); err != nil {
		return []string{}
	}
	return targets
}

func slugifyHandle(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return ""
	}
	var b strings.Builder
	lastDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r >= 0x4e00 && r <= 0x9fff {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return truncateBountyRunes(strings.Trim(b.String(), "-"), 100)
}
