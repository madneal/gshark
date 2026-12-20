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
	"gorm.io/gorm/clause"
)

const (
	rawFileFetchTimeout  = 10 * time.Second
	rawFileMaxFetchBytes = 64 * 1024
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
	ProgramName      string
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
	AIFiltered         int               // Rejected by the AI pre-ingest filter, including analysis errors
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

// IgnoreRepo explicitly mutes an entire repository (for noisy/honeypot repos)
// and marks all existing findings from that repository as ignored.
func IgnoreRepo(req request.IgnoreRepoReq) error {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		return errors.New("仓库名称不能为空")
	}
	return global.GVA_DB.Transaction(func(tx *gorm.DB) error {
		record := model.IgnoredRepo{
			Repo:   repo,
			Reason: strings.TrimSpace(req.Reason),
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "repo"}},
			DoUpdates: clause.AssignmentColumns([]string{"reason", "updated_at", "deleted_at"}),
		}).Create(&record).Error; err != nil {
			return err
		}
		return tx.Table("search_result").Where("repo = ?", repo).UpdateColumn("status", global.IgnoredStatus).Error
	})
}

func IsRepoIgnored(repo string) bool {
	if global.GVA_DB == nil || strings.TrimSpace(repo) == "" {
		return false
	}
	var count int64
	if err := global.GVA_DB.Model(&model.IgnoredRepo{}).Where("repo = ?", repo).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func GetSearchResult(id uint) (err error, searchResult model.SearchResult) {
	searchResult, err = GetByID[model.SearchResult](id)
	if err == nil {
		items := []model.SearchResult{searchResult}
		EnrichSearchResultsWithPrograms(items)
		searchResult = items[0]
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
	if info.ProgramID > 0 {
		db = db.Where("`program_id` = ?", info.ProgramID)
	}
	if info.VerifiedOnly {
		db = db.Where("`validation_status` = ?", ValidationValid)
	}
	total, err = Paginate(db, info.Page, info.PageSize, &searchResults, "id desc")
	if err == nil {
		EnrichSearchResultsWithPrograms(searchResults)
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
	if !strings.HasPrefix(u, "https://github.com/") || !strings.Contains(u, "/blob/") {
		return ""
	}
	withoutPrefix := strings.TrimPrefix(u, "https://github.com/")
	return "https://raw.githubusercontent.com/" + strings.Replace(withoutPrefix, "/blob/", "/", 1)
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
	programCache := make(map[string]programRef)

	for _, result := range searchResults {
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
		result.ValidationDetail = truncateBountyRunes(validation.Detail, 300)

		if global.GVA_CONFIG.System.AiAnalysisEnabled {
			analysis, err := AnalyzeSearchResult(result)
			if err != nil {
				// AI filtering is deliberately fail-closed: when enabled, an
				// unavailable or malformed model response must not turn an
				// unverified finding into a stored finding.
				stats.AIFiltered++
				global.GVA_LOG.Error("AI pre-ingest analysis failed; result rejected",
					zap.String("repo", result.Repo), zap.String("path", result.Path),
					zap.Error(err))
				continue
			}
			if !analysis.Real {
				stats.AIFiltered++
				global.GVA_LOG.Info("AI pre-ingest analysis rejected result",
					zap.String("repo", result.Repo), zap.String("path", result.Path),
					zap.String("reason", analysis.Reason))
				continue
			}
		}

		programName := ""
		if result.ProgramID == 0 && result.Keyword != "" {
			if cached, ok := programCache[result.Keyword]; ok {
				result.ProgramID = cached.ID
				programName = cached.Name
			} else {
				ref := FindProgramRefByKeyword(result.Keyword)
				programCache[result.Keyword] = ref
				result.ProgramID = ref.ID
				programName = ref.Name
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
				ProgramName:      programName,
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
