package service

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/utils"
	"go.uber.org/zap"
)

var (
	notifySendEmail = utils.EmailSend
	notifySendBot   = utils.BotSend
)

// CompileMatchPattern compiles a rule's optional local match regex.
func CompileMatchPattern(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	return regexp.Compile(pattern)
}

// AppendUniqueRepos merges up to 3 preview repository names and reports whether more were omitted.
func AppendUniqueRepos(existing []string, repos []string) ([]string, bool) {
	const previewLimit = 3
	hasMore := false
	for _, repo := range repos {
		if repo == "" {
			continue
		}
		duplicate := false
		for _, current := range existing {
			if current == repo {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		if len(existing) < previewLimit {
			existing = append(existing, repo)
		} else {
			hasMore = true
		}
	}
	return existing, hasMore
}

// FormatInsertedSummary formats a compact per-rule notification line when new results were persisted.
func FormatInsertedSummary(keyword string, inserted int, repos []string, hasMoreRepos bool) string {
	if inserted <= 0 {
		return ""
	}
	repoInfo := ""
	if len(repos) > 0 {
		if len(repos) <= 3 {
			repoInfo = fmt.Sprintf(" (repos: %s", strings.Join(repos, ", "))
			if hasMoreRepos {
				repoInfo += " +more"
			}
			repoInfo += ")"
		} else {
			repoInfo = fmt.Sprintf(" (repos: %s +%d more)", strings.Join(repos[:3], ", "), len(repos)-3)
		}
	}
	return fmt.Sprintf("%s: %d条%s<br>", keyword, inserted, repoInfo)
}

// FormatFindingsReport formats newly persisted findings with verified live keys
// pinned at the top, including program name, verified identity, and direct URLs.
// When System.NotifyVerifiedOnly is enabled, unverified findings are omitted.
func FormatFindingsReport(items []InsertedFinding) string {
	if len(items) == 0 {
		return ""
	}
	const maxItemsPerSection = 10
	verified := make([]InsertedFinding, 0)
	unverified := make([]InsertedFinding, 0)
	for _, item := range items {
		if item.ValidationStatus == ValidationValid {
			verified = append(verified, item)
		} else {
			unverified = append(unverified, item)
		}
	}
	if global.GVA_CONFIG.System.NotifyVerifiedOnly && len(verified) == 0 {
		return ""
	}

	var b strings.Builder
	if len(verified) > 0 {
		b.WriteString(fmt.Sprintf("[已验活高危 %d 条]<br>", len(verified)))
		limit := len(verified)
		if limit > maxItemsPerSection {
			limit = maxItemsPerSection
		}
		for _, item := range verified[:limit] {
			b.WriteString(formatFindingLine(item, true))
		}
		if len(verified) > limit {
			b.WriteString(fmt.Sprintf("...另有 %d 条已验活结果，请前往后台查看<br>", len(verified)-limit))
		}
	}
	if !global.GVA_CONFIG.System.NotifyVerifiedOnly && len(unverified) > 0 {
		if b.Len() > 0 {
			b.WriteString("<br>")
		}
		b.WriteString(fmt.Sprintf("[新增命中 %d 条]<br>", len(unverified)))
		limit := len(unverified)
		if limit > maxItemsPerSection {
			limit = maxItemsPerSection
		}
		for _, item := range unverified[:limit] {
			b.WriteString(formatFindingLine(item, false))
		}
		if len(unverified) > limit {
			b.WriteString(fmt.Sprintf("...另有 %d 条新增结果，请前往后台查看<br>", len(unverified)-limit))
		}
	}
	return b.String()
}

func formatFindingLine(item InsertedFinding, verified bool) string {
	parts := make([]string, 0, 4)
	if verified {
		parts = append(parts, "✅")
	} else {
		parts = append(parts, "•")
	}
	if item.ProgramName != "" {
		parts = append(parts, "["+item.ProgramName+"]")
	}
	if verified && item.ValidationDetail != "" {
		parts = append(parts, item.ValidationDetail)
	} else if item.Keyword != "" {
		parts = append(parts, item.Keyword)
	}
	target := item.URL
	if target == "" {
		target = strings.Trim(item.Repo+"/"+item.Path, "/")
	}
	if target != "" {
		parts = append(parts, target)
	}
	return strings.Join(parts, " ") + "<br>"
}

// NotifyInsertedFindings sends a graded notification for newly inserted findings.
func NotifyInsertedFindings(title string, items []InsertedFinding) {
	content := FormatFindingsReport(items)
	if content == "" {
		return
	}
	NotifyNewResults(title, content)
}

// NotifyNewResults sends new-finding alerts to every enabled notification channel.
func NotifyNewResults(title, content string) {
	if strings.TrimSpace(content) == "" {
		return
	}
	if global.GVA_CONFIG.Email.Enable {
		if err := notifySendEmail(title, content); err != nil {
			global.GVA_LOG.Error("send email error", zap.Any("err", err))
		}
	}
	if global.GVA_CONFIG.Wechat.Enable {
		botContent := strings.ReplaceAll(content, "<br>", "\n")
		if err := notifySendBot(title + "\n" + botContent); err != nil {
			global.GVA_LOG.Error("send wechat error", zap.Any("err", err))
		}
	}
}
