package githubsearch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/go-github/v57/github"
	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/service"
	"go.uber.org/zap"
)

const (
	githubRepositorySearchResultLimit = 1000
	maxReadmeBytes                    = 1 << 20
	maxReadmeCacheBytes               = 16 << 20
	readmeEvidenceContextBytes        = 500
)

var repositorySearchQualifiers = []string{
	"archived:",
	"created:",
	"deploy:",
	"followers:",
	"fork:",
	"forks:",
	"good-first-issues:",
	"help-wanted-issues:",
	"in:",
	"is:",
	"language:",
	"license:",
	"mirror:",
	"org:",
	"props:",
	"pushed:",
	"repo:",
	"size:",
	"stars:",
	"template:",
	"topic:",
	"topics:",
	"user:",
	"visibility:",
}

type readmeMatcher struct {
	pattern  *regexp.Regexp
	terms    []*regexp.Regexp
	excluded []*regexp.Regexp
}

type readmeSnapshot struct {
	item    *github.RepositoryContent
	content string
}

type readmeScanCache struct {
	entries map[string]readmeSnapshot
	size    int
}

func loadGitHubRepositoryRules() (error, []model.Rule) {
	err, rules := getGithubRules(model.RuleTypeGitHubRepository)
	if err != nil {
		return err, nil
	}
	legacyErr, legacyRules := getGithubRules(model.RuleTypeGitHubRepositoryLegacy)
	if legacyErr != nil {
		return legacyErr, nil
	}

	seen := make(map[uint]struct{}, len(rules))
	for _, rule := range rules {
		seen[rule.ID] = struct{}{}
	}
	for _, rule := range legacyRules {
		if _, exists := seen[rule.ID]; exists && rule.ID != 0 {
			continue
		}
		rules = append(rules, rule)
	}
	return nil, rules
}

func searchRepositories(client *Client, rules []model.Rule) error {
	if len(rules) == 0 {
		return nil
	}

	var notificationContent string
	var findings []service.InsertedFinding
	var scanErrors []error
	cache := &readmeScanCache{entries: make(map[string]readmeSnapshot)}
	for _, rule := range rules {
		query, err := BuildRepositoryQuery(rule.Content)
		if err != nil {
			scanErrors = append(scanErrors, fmt.Errorf("build repository query for %q: %w", rule.Content, err))
			continue
		}
		matcher, err := newReadmeMatcher(rule, query)
		if err != nil {
			scanErrors = append(scanErrors, fmt.Errorf("build README matcher for %q: %w", rule.Content, err))
			continue
		}

		var inserted int
		var repos []string
		var hasMoreRepos bool
		var readmeErrors int
		var firstReadmeError error
		err = client.SearchRepositoriesStream(query, func(page []*github.Repository) error {
			results := make([]model.SearchResult, 0, len(page))
			for _, repository := range page {
				result, matched, loadErr := client.repositoryReadmeResult(repository, rule.Content, matcher, cache)
				if loadErr != nil {
					readmeErrors++
					if firstReadmeError == nil {
						firstReadmeError = loadErr
					}
					global.GVA_LOG.Warn("load GitHub repository README failed",
						zap.String("repository", repository.GetFullName()), zap.Error(loadErr))
					continue
				}
				if matched {
					results = append(results, result)
				}
			}

			stats := service.SaveSearchResultsWithStats(results)
			inserted += stats.Inserted
			findings = append(findings, stats.Items...)
			var more bool
			repos, more = appendUniqueRepos(repos, stats.Repos)
			hasMoreRepos = hasMoreRepos || more
			return nil
		})
		if err != nil {
			scanErrors = append(scanErrors, fmt.Errorf("repository search %q: %w", rule.Content, err))
		}
		if readmeErrors > 0 {
			scanErrors = append(scanErrors, fmt.Errorf("repository search %q could not read %d README files; first error: %w",
				rule.Content, readmeErrors, firstReadmeError))
		}

		stats := service.NewSaveResultStats()
		stats.Inserted = inserted
		stats.Repos = repos
		global.GVA_LOG.Info("GitHub repository README scan completed",
			zap.String("keyword", rule.Content), zap.Int("inserted", inserted))
		notificationContent += formatInsertedSummaryWithMore(rule.Content, stats, hasMoreRepos)
	}

	if len(findings) > 0 {
		notifyNewResults("GitHub README 敏感信息报告", service.FormatFindingsReport(findings))
	} else if !global.GVA_CONFIG.System.NotifyVerifiedOnly {
		notifyNewResults("GitHub README 敏感信息报告", notificationContent)
	}
	return errors.Join(scanErrors...)
}

func BuildRepositoryQuery(query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", errors.New("repository search query is empty")
	}

	hasIn, hasReadme := repositoryInQualifier(query)
	if hasIn && !hasReadme {
		return "", errors.New("github_repository rules require in:readme")
	}
	if !hasIn {
		query += " in:readme"
	}
	return appendKeywordFilters(query, " NOT ", " ")
}

func repositoryInQualifier(query string) (hasIn, hasReadme bool) {
	for _, token := range strings.Fields(query) {
		lower := strings.ToLower(strings.TrimLeft(token, "+-"))
		if !strings.HasPrefix(lower, "in:") {
			continue
		}
		hasIn = true
		for _, location := range strings.Split(strings.TrimPrefix(lower, "in:"), ",") {
			if strings.Trim(location, `"`) == "readme" {
				hasReadme = true
			}
		}
	}
	return hasIn, hasReadme
}

func (c *Client) SearchRepositoriesStream(query string, onPage func([]*github.Repository) error) error {
	if onPage == nil {
		return errors.New("GitHub repository search callback is nil")
	}

	ctx := context.Background()
	opt := github.SearchOptions{ListOptions: github.ListOptions{PerPage: 100}}
	fetched := 0
	total := 0
	incomplete := false
	for {
		result, nextPage, err := c.searchRepositoriesByOpt(ctx, query, opt)
		if err != nil {
			return err
		}
		if result == nil {
			return fmt.Errorf("GitHub returned no repository response for query %q", query)
		}
		if result.GetTotal() > total {
			total = result.GetTotal()
		}
		incomplete = incomplete || result.GetIncompleteResults()
		if err := onPage(result.Repositories); err != nil {
			return err
		}
		fetched += len(result.Repositories)
		if nextPage <= 0 || fetched >= githubRepositorySearchResultLimit {
			break
		}
		opt.Page = nextPage
	}

	if incomplete || total > githubRepositorySearchResultLimit {
		return fmt.Errorf("GitHub repository search was incomplete (total=%d, fetched=%d, incomplete_results=%t)",
			total, fetched, incomplete)
	}
	return nil
}

func (c *Client) searchRepositoriesByOpt(ctx context.Context, query string, opt github.SearchOptions) (*github.RepositoriesSearchResult, int, error) {
	for attempt := 1; attempt <= maxSearchAttempts; attempt++ {
		result, response, err := c.Client.Search.Repositories(ctx, query, &opt)
		if err == nil {
			return result, c.noteSearchResponse(query, response), nil
		}
		if !c.recoverSearchError(query, err, attempt) {
			return nil, 0, err
		}
	}
	return nil, 0, fmt.Errorf("exhausted retry attempts for GitHub repository search %q", query)
}

func (c *Client) repositoryReadmeResult(repository *github.Repository, keyword string, matcher *readmeMatcher, cache *readmeScanCache) (model.SearchResult, bool, error) {
	if repository == nil {
		return model.SearchResult{}, false, nil
	}
	owner := repository.GetOwner().GetLogin()
	repoName := repository.GetName()
	if owner == "" || repoName == "" {
		return model.SearchResult{}, false, fmt.Errorf("repository result is missing owner or name")
	}

	fullName := repository.GetFullName()
	if fullName == "" {
		fullName = owner + "/" + repoName
	}

	snapshot, cached := cache.entries[fullName]
	if !cached {
		readme, content, err := c.loadRepositoryReadme(context.Background(), owner, repoName)
		if err != nil {
			if isGitHubStatus(err, http.StatusNotFound) {
				// The repository index can briefly reference a README that has since
				// been removed. Treat that as a stale candidate, not a scan failure.
				global.GVA_LOG.Info("GitHub repository README candidate is stale",
					zap.String("repository", fullName))
				return model.SearchResult{}, false, nil
			}
			return model.SearchResult{}, false, fmt.Errorf("%s: %w", fullName, err)
		}
		snapshot = readmeSnapshot{item: readme, content: content}
		if cache.size+len(content) <= maxReadmeCacheBytes {
			cache.entries[fullName] = snapshot
			cache.size += len(content)
		}
	}

	readme := snapshot.item
	content := snapshot.content
	if readme == nil {
		return model.SearchResult{}, false, fmt.Errorf("%s: README response was empty", fullName)
	}

	matchStart, matchEnd, matched := matcher.Find(content)
	if !matched {
		// Repository search results can lag behind the current default branch.
		// Only persist evidence that still exists in the preferred README.
		return model.SearchResult{}, false, nil
	}
	fragment := readmeEvidence(content, matchStart, matchEnd)
	repositoryURL := repository.GetHTMLURL()
	if repositoryURL == "" {
		repositoryURL = "https://github.com/" + fullName
	}
	readmeURL := readme.GetHTMLURL()
	if readmeURL == "" {
		readmeURL = repositoryURL
	}
	path := readme.GetPath()
	if path == "" {
		path = readme.GetName()
	}
	if path == "" {
		path = "README"
	}

	result := model.SearchResult{
		Repo:    fullName,
		RepoUrl: repositoryURL,
		Matches: fragment,
		Keyword: keyword,
		Path:    path,
		Url:     readmeURL,
		Status:  0,
	}
	return result, true, nil
}

func (c *Client) loadRepositoryReadme(ctx context.Context, owner, repo string) (*github.RepositoryContent, string, error) {
	var readme *github.RepositoryContent
	for attempt := 1; attempt <= maxSearchAttempts; attempt++ {
		item, response, err := c.Client.Repositories.GetReadme(ctx, owner, repo, nil)
		if err == nil {
			readme = item
			c.noteSearchResponse(owner+"/"+repo+" README", response)
			break
		}
		if isGitHubStatus(err, http.StatusNotFound) || !isRetryableGitHubLimit(err) {
			return nil, "", err
		}
		if !c.recoverSearchError(owner+"/"+repo+" README", err, attempt) {
			return nil, "", err
		}
	}
	if readme == nil {
		return nil, "", fmt.Errorf("exhausted retry attempts for README %s/%s", owner, repo)
	}

	content, err := readme.GetContent()
	if err != nil {
		return nil, "", err
	}
	if len(content) > maxReadmeBytes {
		return nil, "", fmt.Errorf("README exceeds %d bytes", maxReadmeBytes)
	}
	return readme, content, nil
}

func isRetryableGitHubLimit(err error) bool {
	var rateLimitError *github.RateLimitError
	var abuseRateLimitError *github.AbuseRateLimitError
	return errors.As(err, &rateLimitError) || errors.As(err, &abuseRateLimitError)
}

func isGitHubStatus(err error, status int) bool {
	var responseError *github.ErrorResponse
	return errors.As(err, &responseError) && responseError.Response != nil && responseError.Response.StatusCode == status
}

func newReadmeMatcher(rule model.Rule, query string) (*readmeMatcher, error) {
	if strings.TrimSpace(rule.MatchPattern) != "" {
		pattern, err := regexp.Compile(rule.MatchPattern)
		if err != nil {
			return nil, err
		}
		return &readmeMatcher{pattern: pattern}, nil
	}

	terms, excluded, err := repositoryLiteralTerms(query)
	if err != nil {
		return nil, err
	}
	patterns := make([]*regexp.Regexp, 0, len(terms))
	for _, term := range terms {
		pattern, compileErr := regexp.Compile(`(?i:` + regexp.QuoteMeta(term) + `)`)
		if compileErr != nil {
			return nil, compileErr
		}
		patterns = append(patterns, pattern)
	}
	excludedPatterns := make([]*regexp.Regexp, 0, len(excluded))
	for _, term := range excluded {
		pattern, compileErr := regexp.Compile(`(?i:` + regexp.QuoteMeta(term) + `)`)
		if compileErr != nil {
			return nil, compileErr
		}
		excludedPatterns = append(excludedPatterns, pattern)
	}
	return &readmeMatcher{terms: patterns, excluded: excludedPatterns}, nil
}

func (m *readmeMatcher) Find(content string) (int, int, bool) {
	if m == nil {
		return 0, 0, false
	}
	for _, excluded := range m.excluded {
		if excluded.FindStringIndex(content) != nil {
			return 0, 0, false
		}
	}
	if m.pattern != nil {
		location := m.pattern.FindStringIndex(content)
		if location == nil {
			return 0, 0, false
		}
		return location[0], location[1], true
	}
	if len(m.terms) == 0 {
		return 0, 0, false
	}
	var first []int
	for _, term := range m.terms {
		location := term.FindStringIndex(content)
		if location == nil {
			return 0, 0, false
		}
		if first == nil {
			first = location
		}
	}
	return first[0], first[1], true
}

func repositoryLiteralTerms(query string) ([]string, []string, error) {
	terms := make([]string, 0)
	excluded := make([]string, 0)
	negateNext := false
	for _, token := range gistQueryTokenRe.FindAllString(query, -1) {
		switch strings.ToUpper(token) {
		case "AND":
			continue
		case "NOT":
			negateNext = true
			continue
		case "OR":
			return nil, nil, errors.New("OR queries require a local match pattern")
		}
		if strings.ContainsAny(token, "()") {
			return nil, nil, errors.New("grouped queries require a local match pattern")
		}
		negative := strings.HasPrefix(token, "-") || negateNext
		negateNext = false
		token = strings.TrimLeft(token, "+-")
		if token == "" || isRepositorySearchQualifier(token) {
			continue
		}
		if len(token) >= 2 && strings.HasPrefix(token, `"`) && strings.HasSuffix(token, `"`) {
			token = strings.TrimSuffix(strings.TrimPrefix(token, `"`), `"`)
			token = strings.ReplaceAll(token, `\"`, `"`)
		}
		if token == "" {
			continue
		}
		if negative {
			excluded = append(excluded, token)
		} else {
			terms = append(terms, token)
		}
	}
	if len(terms) == 0 {
		return nil, nil, errors.New("repository query must contain a positive keyword or match pattern")
	}
	return terms, excluded, nil
}

func isRepositorySearchQualifier(token string) bool {
	lower := strings.ToLower(token)
	for _, prefix := range repositorySearchQualifiers {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func readmeEvidence(content string, matchStart, matchEnd int) string {
	if matchEnd-matchStart > readmeEvidenceContextBytes {
		matchEnd = matchStart + readmeEvidenceContextBytes
	}
	start := matchStart - readmeEvidenceContextBytes
	if start < 0 {
		start = 0
	}
	end := matchEnd + readmeEvidenceContextBytes
	if end > len(content) {
		end = len(content)
	}
	for start < matchStart && start < len(content) && !utf8.RuneStart(content[start]) {
		start++
	}
	for end > matchEnd && end < len(content) && !utf8.RuneStart(content[end]) {
		end--
	}

	fragment := strings.TrimSpace(content[start:end])
	if start > 0 {
		fragment = "…" + fragment
	}
	if end < len(content) {
		fragment += "…"
	}
	return fragment
}
