package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/model/request"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	rawFileFetchTimeout  = 4 * time.Second
	rawFileMaxFetchBytes = 64 * 1024
	maxRepoFilterLen     = 255
)

var (
	rawFileHTTPClient = &http.Client{Timeout: rawFileFetchTimeout}
	fetchRawFileFunc  = fetchGitHubRawFile
)

// InsertedFinding summarizes a newly persisted finding for graded instant alerts.
type InsertedFinding struct {
	Repo             string
	Path             string
	URL              string
	Keyword          string
	ValidationStatus string
	ValidationDetail string
}

// SaveResultStats contains detailed statistics about saved search results
type SaveResultStats struct {
	Total              int               // Total results processed
	Inserted           int               // Successfully inserted
	Skipped            int               // Skipped (already exists or ignored repo)
	Failed             int               // Failed to insert
	ContextFiltered    int               // Rejected by a local rule context expression
	ValidationFiltered int               // Rejected or deferred by built-in key validation
	AIFiltered         int               // Rejected by the AI pre-ingest filter
	Repos              []string          // Unique repos affected
	Items              []InsertedFinding // Newly inserted findings for rich alerts
}

// NewSaveResultStats creates a new SaveResultStats instance
func NewSaveResultStats() *SaveResultStats {
	return &SaveResultStats{
		Repos: make([]string, 0),
		Items: make([]InsertedFinding, 0),
	}
}

// AddRepo adds a repo to the stats if not already present
func (s *SaveResultStats) AddRepo(repo string) {
	if repo == "" {
		return
	}
	for _, existing := range s.Repos {
		if existing == repo {
			return
		}
	}
	s.Repos = append(s.Repos, repo)
}

// Summary returns a human-readable summary of the save operation
func (s *SaveResultStats) Summary(keyword, source string) string {
	aiSummary := ""
	if s.AIFiltered > 0 {
		aiSummary = fmt.Sprintf(", ai_filtered=%d", s.AIFiltered)
	}
	validationSummary := ""
	if s.ValidationFiltered > 0 {
		validationSummary = fmt.Sprintf(", key_filtered=%d", s.ValidationFiltered)
	}
	if s.Inserted == 0 {
		return fmt.Sprintf("[%s] keyword=%q: no new results (processed=%d, skipped=%d, context_filtered=%d%s%s)",
			source, keyword, s.Total, s.Skipped, s.ContextFiltered, validationSummary, aiSummary)
	}

	repoSummary := ""
	if len(s.Repos) > 0 {
		if len(s.Repos) <= 3 {
			repoSummary = fmt.Sprintf(", repos=[%s]", strings.Join(s.Repos, ", "))
		} else {
			repoSummary = fmt.Sprintf(", repos=[%s, ...+%d more]",
				strings.Join(s.Repos[:3], ", "), len(s.Repos)-3)
		}
	}

	return fmt.Sprintf("[%s] keyword=%q: inserted=%d, skipped=%d, context_filtered=%d, total=%d%s%s%s",
		source, keyword, s.Inserted, s.Skipped, s.ContextFiltered, s.Total, validationSummary, aiSummary, repoSummary)
}

func CreateSearchResult(searchResult model.SearchResult) (err error) {
	return Create(&searchResult)
}

func DeleteSearchResult(searchResult model.SearchResult) (err error) {
	return Delete(&searchResult)
}

func DeleteSearchResultByIds(ids request.IdsReq) (err error) {
	return DeleteByIds[model.SearchResult](ids)
}

func UpdateSearchResultByIds(req request.BatchUpdateReq) (err error) {
	err = global.GVA_DB.Table("search_result").Where("id in ?", req.Ids).
		UpdateColumn("status", req.Status).Error
	return err
}

func UpdateSearchResult(updateReq request.UpdateReq) (err error) {
	err = global.GVA_DB.Table("search_result").Where("repo = ?", updateReq.Repo).
		UpdateColumn("status", updateReq.Status).Error
	return err
}

func UpdateSearchResultById(id, status int) (err error) {
	err = global.GVA_DB.Table("search_result").Where("id = ?", id).
		UpdateColumn("status", status).Error
	return err
}

// IgnoreRepo explicitly mutes an entire repository by adding a blacklist/repo
// entry to the existing filters table (manageable in Filter Management) and
// marks all existing findings from that repository as ignored.
func IgnoreRepo(req request.IgnoreRepoReq) error {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		return errors.New("仓库名称不能为空")
	}
	filterContent := truncateRunes(repo, maxRepoFilterLen)
	return global.GVA_DB.Transaction(func(tx *gorm.DB) error {
		var existing int64
		if err := tx.Model(&model.Filter{}).
			Where("filter_type = ? AND filter_class = ? AND content = ?", "blacklist", "repo", filterContent).
			Count(&existing).Error; err != nil {
			return err
		}
		if existing == 0 {
			record := model.Filter{
				FilterType:  "blacklist",
				FilterClass: "repo",
				Content:     filterContent,
			}
			if err := tx.Create(&record).Error; err != nil {
				return err
			}
		}
		return tx.Table("search_result").Where("repo = ?", repo).UpdateColumn("status", global.IgnoredStatus).Error
	})
}

func IsRepoIgnored(repo string) bool {
	if global.GVA_DB == nil || strings.TrimSpace(repo) == "" {
		return false
	}
	filterContent := truncateRunes(strings.TrimSpace(repo), maxRepoFilterLen)
	var count int64
	if err := global.GVA_DB.Model(&model.Filter{}).
		Where("filter_type = ? AND filter_class = ? AND content = ?", "blacklist", "repo", filterContent).
		Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func GetSearchResult(id uint) (err error, searchResult model.SearchResult) {
	searchResult, err = GetByID[model.SearchResult](id)
	if err == nil {
		slice := []model.SearchResult{searchResult}
		EnrichSearchResultsWithBounty(slice)
		searchResult = slice[0]
	}
	return
}

func ListSearchResultByStatus(status int) (err error, list []model.SearchResult) {
	err = global.GVA_DB.Where("status = ?", status).Find(&list).Error
	return err, list
}

func GetSearchResultInfoList(info request.SearchResultSearch) (err error, list interface{}, total int64) {
	db := global.GVA_DB.Model(&model.SearchResult{})
	var searchResults []model.SearchResult
	if info.Query != "" {
		db = db.Where("`repo` LIKE ? or `text_matches_json` LIKE ?",
			"%"+info.Query+"%", "%"+info.Query+"%")
	}
	if info.Keyword != "" {
		db = db.Where("`keyword` = ?", info.Keyword)
	}
	if info.Status >= 0 {
		db = db.Where("`status` = ?", info.Status)
	}
	if info.VerifiedOnly {
		db = db.Where("`validation_status` = ?", ValidationValid)
	}
	total, err = Paginate(db, info.Page, info.PageSize, &searchResults, "id desc")
	if err == nil {
		EnrichSearchResultsWithBounty(searchResults)
	}
	return err, searchResults, total
}

// CheckExistOfSearchResult deduplicates by file (repository + path) and respects
// explicitly ignored repos, without muting a repo when a single finding is reviewed.
func CheckExistOfSearchResult(searchResult *model.SearchResult) bool {
	if searchResult.CheckPathExists() {
		return true
	}
	return IsRepoIgnored(searchResult.Repo)
}

func hydrateRawContent(result *model.SearchResult) {
	if result == nil || result.RawContent != "" {
		return
	}
	rawURL := githubBlobToRawURL(result.Url)
	if rawURL == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), rawFileFetchTimeout)
	defer cancel()
	content, err := fetchRawFileFunc(ctx, rawURL)
	if err != nil {
		return
	}
	result.RawContent = content
}

func githubBlobToRawURL(blobURL string) string {
	u := strings.TrimSpace(blobURL)
	if !strings.HasPrefix(u, "https://github.com/") {
		return ""
	}
	withoutPrefix := strings.TrimPrefix(u, "https://github.com/")
	parts := strings.SplitN(withoutPrefix, "/", 4)
	if len(parts) < 4 || parts[0] == "" || parts[1] == "" || parts[2] != "blob" || parts[3] == "" {
		return ""
	}
	return "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + parts[3]
}

func fetchGitHubRawFile(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "GShark-raw-fetcher")
	resp, err := rawFileHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("raw file fetch returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, rawFileMaxFetchBytes))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func SaveSearchResultsWithStats(searchResults []model.SearchResult, matchPatterns ...*regexp.Regexp) *SaveResultStats {
	var matchPattern *regexp.Regexp
	if len(matchPatterns) > 0 {
		matchPattern = matchPatterns[0]
	}
	stats := NewSaveResultStats()
	stats.Total = len(searchResults)

	missingKeywords := make([]string, 0)
	seenMissing := map[string]bool{}
	for _, r := range searchResults {
		kw := strings.TrimSpace(r.Keyword)
		if r.RuleID == 0 && kw != "" && !seenMissing[kw] {
			seenMissing[kw] = true
			missingKeywords = append(missingKeywords, kw)
		}
	}
	ruleIDByKeyword := resolveRuleIDsByKeyword(missingKeywords)

	for _, result := range searchResults {
		if result.RuleID == 0 {
			if id, ok := ruleIDByKeyword[strings.TrimSpace(result.Keyword)]; ok {
				result.RuleID = id
			}
		}
		if CheckExistOfSearchResult(&result) {
			stats.Skipped++
			continue
		}
		hydrateRawContent(&result)

		if matchPattern != nil && !matchPattern.MatchString(SearchResultFullContent(result)) {
			stats.ContextFiltered++
			continue
		}

		validation, err := ValidateSearchResultKeysDetailed(result)
		if validation.Status == ValidationInvalid || validation.Status == ValidationDeferred {
			stats.ValidationFiltered++
			if validation.Status == ValidationDeferred && err != nil {
				global.GVA_LOG.Warn("key validation deferred; result not stored",
					zap.String("repo", result.Repo), zap.String("path", result.Path), zap.Error(err))
			}
			continue
		}
		result.ValidationStatus = validation.Status
		result.ValidationDetail = truncateRunes(validation.Detail, 300)

		if result.ValidationStatus != ValidationValid {
			if noisy, reason := isLikelyNoiseFinding(result); noisy {
				stats.ContextFiltered++
				global.GVA_LOG.Debug("pre-AI local filter skipped noisy finding",
					zap.String("repo", result.Repo), zap.String("path", result.Path),
					zap.String("reason", reason))
				continue
			}
		}

		if global.GVA_CONFIG.System.AiAnalysisEnabled {
			analysis, err := AnalyzeSearchResult(result)
			if err != nil {
				// Fail open on AI provider errors (e.g., quota exhaustion or transient
				// network failures) so genuine findings are not silently dropped.
				global.GVA_LOG.Warn("AI pre-ingest analysis failed; allowing result through",
					zap.String("repo", result.Repo), zap.String("path", result.Path),
					zap.Error(err))
			} else if !analysis.Real {
				stats.AIFiltered++
				global.GVA_LOG.Info("AI pre-ingest analysis rejected result",
					zap.String("repo", result.Repo), zap.String("path", result.Path),
					zap.String("reason", analysis.Reason))
				continue
			}
		}

		createErr := CreateSearchResult(result)
		if createErr != nil {
			global.GVA_LOG.Error("save search result error", zap.Any("save searchResult error",
				createErr))
			stats.Failed++
		} else {
			stats.Inserted++
			stats.AddRepo(result.Repo)
			stats.Items = append(stats.Items, InsertedFinding{
				Repo:             result.Repo,
				Path:             result.Path,
				URL:              result.Url,
				Keyword:          result.Keyword,
				ValidationStatus: result.ValidationStatus,
				ValidationDetail: result.ValidationDetail,
			})
		}
	}
	return stats
}

func SaveSearchResultPointersWithStats(searchResults []*model.SearchResult, keyword string, matchPatterns ...*regexp.Regexp) *SaveResultStats {
	results := make([]model.SearchResult, 0, len(searchResults))
	for _, result := range searchResults {
		if result == nil {
			continue
		}
		if keyword != "" {
			result.Keyword = keyword
		}
		results = append(results, *result)
	}
	return SaveSearchResultsWithStats(results, matchPatterns...)
}

var (
	noisyPathSuffixes = []string{
		"_test.go", ".test.ts", ".test.tsx", ".test.js", ".test.jsx",
		".spec.ts", ".spec.tsx", ".spec.js", ".spec.jsx",
		".example", ".sample",
	}
	noisyPathSegments = []string{
		"/__tests__/", "/testdata/", "/fixtures/", "/mocks/",
	}
	noisySnippetLiterals = []string{
		"AKIAIOSFODNN7EXAMPLE",
		"wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		"EXAMPLE_NOT_A_REAL_SECRET",
	}
)

// isLikelyNoiseFinding is a conservative Tier-0 local pre-filter run before AI
// analysis to drop obvious test fixtures, example files, and known dummy keys
// at zero token cost. Verified live keys are never passed here.
func isLikelyNoiseFinding(result model.SearchResult) (bool, string) {
	p := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(result.Path), "\\", "/"))
	if p != "" {
		base := p
		if idx := strings.LastIndex(p, "/"); idx >= 0 {
			base = p[idx+1:]
		}
		if base == "readme.md" {
			return true, "readme"
		}
		for _, suffix := range noisyPathSuffixes {
			if strings.HasSuffix(p, suffix) {
				return true, "test_or_example_path"
			}
		}
		padded := "/" + strings.TrimPrefix(p, "/")
		for _, seg := range noisyPathSegments {
			if strings.Contains(padded, seg) {
				return true, "test_fixture_dir"
			}
		}
	}
	snippet := extractSearchResultSnippet(result)
	for _, literal := range noisySnippetLiterals {
		if strings.Contains(snippet, literal) {
			return true, "known_dummy_key"
		}
	}
	return false, ""
}
