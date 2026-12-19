package service

import (
	"strings"
	"testing"

	"github.com/madneal/gshark/global"
	"go.uber.org/zap"
)

func TestNotifyNewResultsDispatchesEnabledChannels(t *testing.T) {
	origLog := global.GVA_LOG
	global.GVA_LOG = zap.NewNop()
	origEmailEnable := global.GVA_CONFIG.Email.Enable
	origWechatEnable := global.GVA_CONFIG.Wechat.Enable
	origSendEmail := notifySendEmail
	origSendBot := notifySendBot
	t.Cleanup(func() {
		global.GVA_LOG = origLog
		global.GVA_CONFIG.Email.Enable = origEmailEnable
		global.GVA_CONFIG.Wechat.Enable = origWechatEnable
		notifySendEmail = origSendEmail
		notifySendBot = origSendBot
	})

	var emailSubject, emailBody, botBody string
	notifySendEmail = func(subject, body string) error {
		emailSubject, emailBody = subject, body
		return nil
	}
	notifySendBot = func(content string) error {
		botBody = content
		return nil
	}

	global.GVA_CONFIG.Email.Enable = true
	global.GVA_CONFIG.Wechat.Enable = true

	// Empty content must be a no-op
	NotifyNewResults("Postman 敏感信息报告", "")
	if emailSubject != "" || botBody != "" {
		t.Fatalf("expected no notifications on empty content, got email=%q bot=%q", emailSubject, botBody)
	}

	// Non-empty content notifies both channels
	NotifyNewResults("Postman 敏感信息报告", "AKIA: 2条 (repos: org/api)<br>")
	if emailSubject != "Postman 敏感信息报告" || !strings.Contains(emailBody, "AKIA: 2条") {
		t.Fatalf("unexpected email notification: subject=%q body=%q", emailSubject, emailBody)
	}
	if !strings.Contains(botBody, "Postman 敏感信息报告") || !strings.Contains(botBody, "AKIA: 2条") {
		t.Fatalf("unexpected bot notification: %q", botBody)
	}
}

func TestFormatInsertedSummaryAndAppendUniqueRepos(t *testing.T) {
	repos, more := AppendUniqueRepos(nil, []string{"a/1", "b/2", "a/1", "c/3", "d/4"})
	if !more || len(repos) != 3 {
		t.Fatalf("got repos=%v more=%v, want len 3 and more=true", repos, more)
	}
	summary := FormatInsertedSummary("ghp_", 5, repos, more)
	want := "ghp_: 5条 (repos: a/1, b/2, c/3 +more)<br>"
	if summary != want {
		t.Fatalf("got %q, want %q", summary, want)
	}
	if got := FormatInsertedSummary("ghp_", 0, repos, false); got != "" {
		t.Fatalf("expected empty summary for 0 inserted, got %q", got)
	}
}

func TestCompileMatchPattern(t *testing.T) {
	re, err := CompileMatchPattern("")
	if err != nil || re != nil {
		t.Fatalf("empty pattern: got (%v, %v), want (nil, nil)", re, err)
	}
	re, err = CompileMatchPattern(`AKIA[0-9A-Z]{16}`)
	if err != nil || re == nil || !re.MatchString("key=AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("valid pattern failed: (%v, %v)", re, err)
	}
	if _, err := CompileMatchPattern("[invalid"); err == nil {
		t.Fatal("expected error for invalid regex")
	}
}
