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
