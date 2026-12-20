package githubsearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/go-github/v57/github"
	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/service"
	"go.uber.org/zap"
)

func searchIssues(client *Client, rules []model.Rule) error {
	if len(rules) == 0 {
		return nil
	}
	var content string
	var findings []service.InsertedFinding
	var scanErrors []error
	for _, rule := range rules {
		query, err := BuildIssueQuery(rule.Content)
		if err != nil {
			global.GVA_LOG.Error("BuildIssueQuery error", zap.Error(err))
			scanErrors = append(scanErrors, fmt.Errorf("build issue query for %q: %w", rule.Content, err))
			continue
		}
		matchPattern, err := service.CompileMatchPattern(rule.MatchPattern)
		if err != nil {
			global.GVA_LOG.Error("compile match pattern error", zap.Error(err))
			scanErrors = append(scanErrors, fmt.Errorf("compile match pattern for %q: %w", rule.Content, err))
			continue
		}
		var inserted int
		var repos []string
		var hasMoreRepos bool
		err = client.SearchIssuesStream(query, func(page *github.IssuesSearchResult) error {
			stats := saveGithubResults(ConvertIssuesToSearchResults([]*github.IssuesSearchResult{page}, rule.Content), matchPattern)
			inserted += stats.Inserted
			findings = append(findings, stats.Items...)
			var more bool
			repos, more = appendUniqueRepos(repos, stats.Repos)
			hasMoreRepos = hasMoreRepos || more
			return nil
		})
		if err != nil {
			global.GVA_LOG.Error("SearchIssues error", zap.Error(err))
			scanErrors = append(scanErrors, fmt.Errorf("issue search %q: %w", rule.Content, err))
			continue
		}
		stats := service.NewSaveResultStats()
		stats.Inserted = inserted
		stats.Repos = repos
		global.GVA_LOG.Info(fmt.Sprintf("[GitHub Issue] keyword=%q: inserted=%d", rule.Content, inserted))
		content += formatInsertedSummaryWithMore(rule.Content, stats, hasMoreRepos)
	}
	if len(findings) > 0 {
		notifyNewResults("GitHub Issue/PR 敏感信息报告", service.FormatFindingsReport(findings))
	} else if !global.GVA_CONFIG.System.NotifyVerifiedOnly {
		notifyNewResults("GitHub Issue/PR 敏感信息报告", content)
	}
	return errors.Join(scanErrors...)
}

func (c *Client) SearchIssues(query string) ([]*github.IssuesSearchResult, error) {
	var all []*github.IssuesSearchResult
	err := c.SearchIssuesStream(query, func(page *github.IssuesSearchResult) error {
		all = append(all, page)
		return nil
	})
	return all, err
}

// SearchIssuesStream fetches issue/PR pages one at a time. The callback runs
// before the next page is requested so callers can persist each page without
// retaining the complete search response in memory.
func (c *Client) SearchIssuesStream(query string, onPage func(*github.IssuesSearchResult) error) error {
	if onPage == nil {
		return fmt.Errorf("GitHub issue search callback is nil")
	}
	ctx := context.Background()
	opt := &github.SearchOptions{TextMatch: true, ListOptions: github.ListOptions{PerPage: 100}}
	global.GVA_LOG.Info("GitHub issue scan with the query:", zap.String("query", query))
	for {
		result, nextPage := c.searchIssuesByOpt(ctx, query, *opt)
		if result == nil {
			return fmt.Errorf("GitHub returned no issue response for query %q", query)
		}
		if err := onPage(result); err != nil {
			return err
		}
		if nextPage <= 0 {
			return nil
		}
		opt.Page = nextPage
	}
}

func (c *Client) searchIssuesByOpt(ctx context.Context, query string, opt github.SearchOptions) (*github.IssuesSearchResult, int) {
	for attempt := 1; attempt <= maxSearchAttempts; attempt++ {
		result, res, err := c.Client.Search.Issues(ctx, query, &opt)
		if err == nil {
			return result, c.noteSearchResponse(query, res)
		}
		if !c.recoverSearchError(query, err, attempt) {
			return nil, 0
		}
	}
	global.GVA_LOG.Error("exhausted retry attempts for GitHub issue search", zap.String("query", query))
	return nil, 0
}

func ConvertIssuesToSearchResults(results []*github.IssuesSearchResult, keyword string) []model.SearchResult {
	searchResults := make([]model.SearchResult, 0)
	for _, result := range results {
		if result == nil {
			continue
		}
		for _, issue := range result.Issues {
			if issue == nil {
				continue
			}
			repoName, repoURL := repoFromIssue(issue)
			kind := "issues"
			if issue.IsPullRequest() {
				kind = "pull"
			}
			item := model.SearchResult{
				Repo:    repoName,
				RepoUrl: repoURL,
				Keyword: keyword,
				Path:    fmt.Sprintf("%s/%d", kind, issue.GetNumber()),
				Url:     issue.GetHTMLURL(),
				Status:  0,
				Matches: issueSnippet(issue),
			}
			if len(issue.TextMatches) > 0 {
				if encoded, err := json.Marshal(issue.TextMatches); err != nil {
					global.GVA_LOG.Error("json.marshal issue text matches error", zap.Error(err))
				} else {
					item.TextMatchesJson = encoded
				}
			}
			searchResults = append(searchResults, item)
		}
	}
	return searchResults
}

func repoFromIssue(issue *github.Issue) (name, htmlURL string) {
	if issue == nil {
		return "", ""
	}
	if repo := issue.GetRepository(); repo != nil && repo.GetFullName() != "" {
		name = repo.GetFullName()
		htmlURL = repo.GetHTMLURL()
		if htmlURL == "" && name != "" {
			htmlURL = "https://github.com/" + name
		}
		return name, htmlURL
	}
	name = strings.TrimPrefix(issue.GetRepositoryURL(), "https://api.github.com/repos/")
	if name == issue.GetRepositoryURL() {
		name = ""
	}
	if name != "" {
		htmlURL = "https://github.com/" + name
	}
	return name, htmlURL
}

func issueSnippet(issue *github.Issue) string {
	title := strings.TrimSpace(issue.GetTitle())
	body := strings.TrimSpace(issue.GetBody())
	if body == "" {
		return title
	}
	if len(body) > 400 {
		body = body[:400]
	}
	if title == "" {
		return body
	}
	return title + "\n" + body
}
