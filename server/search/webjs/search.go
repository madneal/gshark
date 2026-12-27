package webjs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gookit/color"
	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/service"
	"go.uber.org/zap"
	"gorm.io/datatypes"
)

const (
	requestTimeout       = 15 * time.Second
	maxHTMLBytes         = 4 << 20
	maxJSBytes           = 5 << 20
	maxSourceMapBytes    = 8 << 20
	maxJSFilesPerTarget  = 30
	maxMatchesPerAsset   = 5
	snippetContextRunes  = 120
	maxSeenContentHashes = 8192
	userAgent            = "Mozilla/5.0 (compatible; GShark/2.1; +https://github.com/madneal/gshark)"
)

var (
	scriptSrcRe       = regexp.MustCompile(`(?i)<script[^>]+src\s*=\s*["']([^"'#]+)["']`)
	modulePreloadRe   = regexp.MustCompile(`(?i)<link[^>]+href\s*=\s*["']([^"'#]+\.m?js(?:\?[^"'#]*)?)["']`)
	inlineScriptRe    = regexp.MustCompile(`(?is)<script(?:\s[^>]*)?>(.*?)</script>`)
	sourceMapCommentRe = regexp.MustCompile(`(?m)//[#@]\s*sourceMappingURL=(\S+)`)

	defaultSecretRe = regexp.MustCompile(strings.Join([]string{
		`AKIA[0-9A-Z]{16}`,
		`LTAI[A-Za-z0-9]{16,22}`,
		`AKID[A-Za-z0-9]{32}`,
		`sk_live_[A-Za-z0-9]{24,}`,
		`gh[pous]_[A-Za-z0-9]{36}`,
		`github_pat_[A-Za-z0-9_]{22,}`,
		`xox[baprs]-[0-9A-Za-z-]{20,}`,
		`sk-(?:admin|svcacct|proj)-[A-Za-z0-9_-]{30,}`,
		`ATATT3xFfGF0[A-Za-z0-9_=-]{30,}`,
		`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`,
		`(?i)(?:aws_secret_access_key|client_secret|private_key|secret_key|access_token)\s*[:=]\s*["'][A-Za-z0-9+/=._-]{16,}["']`,
	}, "|"))

	ignoredThirdPartyHosts = map[string]bool{
		"www.googletagmanager.com":     true,
		"googletagmanager.com":         true,
		"www.google-analytics.com":     true,
		"google-analytics.com":         true,
		"connect.facebook.net":         true,
		"cdn.jsdelivr.net":             true,
		"unpkg.com":                    true,
		"cdnjs.cloudflare.com":         true,
		"static.cloudflareinsights.com": true,
		"ajax.googleapis.com":          true,
		"code.jquery.com":              true,
		"browser.sentry-cdn.com":       true,
		"js.sentry-cdn.com":            true,
	}

	seenHashMu sync.Mutex
	seenHashes = map[string]struct{}{}

	httpClient = newSafeHTTPClient()
)

func newSafeHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if isBlockedIP(ip.IP) {
					return nil, fmt.Errorf("blocked private or loopback IP %s for host %s", ip.IP.String(), host)
				}
			}
			for _, ip := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				err = dialErr
			}
			if err == nil {
				err = errors.New("no resolvable public IP")
			}
			return nil, err
		},
	}
	return &http.Client{
		Timeout:   requestTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return fmt.Errorf("unsupported redirect scheme: %s", scheme)
			}
			return nil
		},
	}
}

func isBlockedIP(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

func RunTask() model.ScanOutcome {
	err, rules := service.GetValidRulesByType(model.RuleTypeWebJS)
	if err != nil {
		global.GVA_LOG.Error("GetValidRulesByType webjs err", zap.Error(err))
		return model.ScanFailed("Failed to load webjs rules: " + err.Error())
	}
	if len(rules) == 0 {
		msg := "No enabled webjs rules; provider skipped"
		global.GVA_LOG.Info(msg)
		return model.ScanSkipped(msg)
	}
	color.Infoln("begin the webjs search task")
	if err := Search(&rules); err != nil {
		return model.ScanFailed("webjs scan completed with errors: " + err.Error())
	}
	color.Infof("finish the webjs search task\n")
	return model.ScanSuccess(fmt.Sprintf("Completed %d webjs rules", len(rules)))
}

func Search(rules *[]model.Rule) error {
	var scanErrors []error
	var findings []service.InsertedFinding
	var notificationContent string

	for _, rule := range *rules {
		customPattern, err := service.CompileMatchPattern(rule.MatchPattern)
		if err != nil {
			global.GVA_LOG.Error("compile webjs match pattern error", zap.Error(err))
			scanErrors = append(scanErrors, fmt.Errorf("compile match pattern for %q: %w", rule.Content, err))
			continue
		}
		targetURL, err := normalizeEntryURL(rule.Content)
		if err != nil {
			scanErrors = append(scanErrors, fmt.Errorf("invalid webjs target %q: %w", rule.Content, err))
			continue
		}
		results, err := scanTarget(rule, targetURL, customPattern)
		if err != nil {
			global.GVA_LOG.Warn("webjs scan target failed", zap.String("target", targetURL), zap.Error(err))
			continue
		}
		if len(results) == 0 {
			continue
		}
		stats := service.SaveSearchResultsWithStats(results, customPattern)
		global.GVA_LOG.Info(stats.Summary(rule.Content, "WebJS"))
		findings = append(findings, stats.Items...)
		notificationContent += service.FormatInsertedSummary(rule.Content, stats.Inserted, stats.Repos, false)
	}

	if len(findings) > 0 {
		service.NotifyNewResults("官网 JS 敏感信息报告", service.FormatFindingsReport(findings))
	} else if notificationContent != "" && !global.GVA_CONFIG.System.NotifyVerifiedOnly {
		service.NotifyNewResults("官网 JS 敏感信息报告", notificationContent)
	}
	return errors.Join(scanErrors...)
}

func scanTarget(rule model.Rule, entryURL string, customPattern *regexp.Regexp) ([]model.SearchResult, error) {
	pattern := customPattern
	if pattern == nil {
		pattern = defaultSecretRe
	}

	lowerPath := strings.ToLower(stripQuery(entryURL))
	if strings.HasSuffix(lowerPath, ".js") || strings.HasSuffix(lowerPath, ".mjs") || strings.HasSuffix(lowerPath, ".js.map") {
		return scanSingleAsset(rule, entryURL, entryURL, pattern, maxJSBytes, !strings.HasSuffix(lowerPath, ".map"))
	}

	body, finalURL, err := fetchURL(entryURL, maxHTMLBytes)
	if err != nil {
		return nil, err
	}

	var results []model.SearchResult

	// Scan inline <script> blocks in the entry page.
	var inlineBuf strings.Builder
	for _, m := range inlineScriptRe.FindAllStringSubmatch(body, -1) {
		if len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			inlineBuf.WriteString(m[1])
			inlineBuf.WriteByte('\n')
		}
	}
	if inlineBuf.Len() > 0 {
		if res, ok := inspectAssetContent(rule, finalURL, finalURL+"#inline-script", inlineBuf.String(), pattern); ok {
			results = append(results, res)
		}
	}

	// Extract external JS links and scan each (plus SourceMap probe).
	jsURLs := extractJSURLs(body, finalURL)
	for _, jsURL := range jsURLs {
		assetResults, err := scanSingleAsset(rule, finalURL, jsURL, pattern, maxJSBytes, true)
		if err != nil {
			continue
		}
		results = append(results, assetResults...)
	}
	return results, nil
}

func scanSingleAsset(rule model.Rule, entryURL, assetURL string, pattern *regexp.Regexp, maxBytes int64, probeSourceMap bool) ([]model.SearchResult, error) {
	body, finalURL, err := fetchURL(assetURL, maxBytes)
	if err != nil {
		return nil, err
	}

	var results []model.SearchResult
	if res, ok := inspectAssetContent(rule, entryURL, finalURL, body, pattern); ok {
		results = append(results, res)
	}

	if probeSourceMap {
		if mapURL := resolveSourceMapURL(finalURL, body); mapURL != "" {
			if mapBody, mapFinalURL, mapErr := fetchURL(mapURL, maxSourceMapBytes); mapErr == nil && looksLikeSourceMap(mapBody) {
				if res, ok := inspectAssetContent(rule, entryURL, mapFinalURL, mapBody, pattern); ok {
					results = append(results, res)
				}
			}
		}
	}
	return results, nil
}

func inspectAssetContent(rule model.Rule, entryURL, assetURL, content string, pattern *regexp.Regexp) (model.SearchResult, bool) {
	if markSeenHash(assetURL, content) {
		return model.SearchResult{}, false
	}
	snippets := extractMatchSnippets(content, pattern)
	if len(snippets) == 0 {
		return model.SearchResult{}, false
	}

	parsed, _ := url.Parse(assetURL)
	host := ""
	path := assetURL
	if parsed != nil {
		host = parsed.Host
		path = parsed.Path
		if parsed.Fragment != "" {
			path += "#" + parsed.Fragment
		}
		if path == "" {
			path = "/"
		}
	}
	if host == "" {
		host = rule.Content
	}

	type textMatchFragment struct {
		Fragment string `json:"fragment"`
	}
	frags := make([]textMatchFragment, 0, len(snippets))
	for _, s := range snippets {
		frags = append(frags, textMatchFragment{Fragment: s})
	}
	tmBytes, _ := json.Marshal(frags)

	return model.SearchResult{
		Repo:            host,
		RepoUrl:         entryURL,
		Path:            path,
		Url:             assetURL,
		Keyword:         rule.Content,
		Matches:         strings.Join(snippets, "\n---\n"),
		TextMatchesJson: datatypes.JSON(tmBytes),
		RawContent:      strings.Join(snippets, "\n"),
		RuleID:          rule.ID,
		BountyPlatform:  rule.BountyPlatform,
		ProgramHandle:   rule.ProgramHandle,
		ProgramURL:      rule.ProgramURL,
	}, true
}

func extractJSURLs(html, baseURL string) []string {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, 16)
	add := func(raw string) {
		if len(out) >= maxJSFilesPerTarget {
			return
		}
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(strings.ToLower(raw), "data:") || strings.HasPrefix(strings.ToLower(raw), "javascript:") {
			return
		}
		ref, err := url.Parse(raw)
		if err != nil {
			return
		}
		resolved := base.ResolveReference(ref)
		scheme := strings.ToLower(resolved.Scheme)
		if scheme != "http" && scheme != "https" {
			return
		}
		if ignoredThirdPartyHosts[strings.ToLower(resolved.Hostname())] {
			return
		}
		resolved.Fragment = ""
		full := resolved.String()
		if !seen[full] {
			seen[full] = true
			out = append(out, full)
		}
	}
	for _, m := range scriptSrcRe.FindAllStringSubmatch(html, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, m := range modulePreloadRe.FindAllStringSubmatch(html, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	return out
}

func resolveSourceMapURL(jsURL, jsBody string) string {
	base, err := url.Parse(jsURL)
	if err != nil {
		return ""
	}
	if m := sourceMapCommentRe.FindStringSubmatch(jsBody); len(m) > 1 {
		raw := strings.TrimSpace(m[1])
		if strings.HasPrefix(strings.ToLower(raw), "data:") {
			return ""
		}
		if ref, err := url.Parse(raw); err == nil {
			resolved := base.ResolveReference(ref)
			if strings.EqualFold(resolved.Scheme, "http") || strings.EqualFold(resolved.Scheme, "https") {
				return resolved.String()
			}
		}
	}
	clean := stripQuery(jsURL)
	if strings.HasSuffix(strings.ToLower(clean), ".js") || strings.HasSuffix(strings.ToLower(clean), ".mjs") {
		return clean + ".map"
	}
	return ""
}

func looksLikeSourceMap(body string) bool {
	trimmed := strings.TrimSpace(body)
	return strings.HasPrefix(trimmed, "{") && strings.Contains(trimmed, `"mappings"`)
}

func extractMatchSnippets(content string, pattern *regexp.Regexp) []string {
	locs := pattern.FindAllStringIndex(content, maxMatchesPerAsset*2)
	if len(locs) == 0 {
		return nil
	}
	seen := map[string]bool{}
	snippets := make([]string, 0, maxMatchesPerAsset)
	for _, loc := range locs {
		if len(snippets) >= maxMatchesPerAsset {
			break
		}
		matched := content[loc[0]:loc[1]]
		if seen[matched] {
			continue
		}
		seen[matched] = true
		start := loc[0] - snippetContextRunes
		if start < 0 {
			start = 0
		}
		end := loc[1] + snippetContextRunes
		if end > len(content) {
			end = len(content)
		}
		// Ensure UTF-8 rune boundaries when slicing.
		for start > 0 && (content[start]&0xc0) == 0x80 {
			start--
		}
		for end < len(content) && (content[end]&0xc0) == 0x80 {
			end++
		}
		snippets = append(snippets, strings.TrimSpace(content[start:end]))
	}
	return snippets
}

func fetchURL(targetURL string, maxBytes int64) (string, string, error) {
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return "", "", err
	}
	finalURL := targetURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return string(data), finalURL, nil
}

func normalizeEntryURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("empty target")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	parsed, err := url.Parse(s)
	if err != nil || parsed.Host == "" {
		return "", errors.New("invalid URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("unsupported scheme %q", parsed.Scheme)
	}
	return parsed.String(), nil
}

func stripQuery(raw string) string {
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		return raw[:idx]
	}
	return raw
}

func markSeenHash(assetURL, content string) bool {
	sum := sha256.Sum256([]byte(assetURL + "\x00" + content))
	key := hex.EncodeToString(sum[:])
	seenHashMu.Lock()
	defer seenHashMu.Unlock()
	if _, ok := seenHashes[key]; ok {
		return true
	}
	if len(seenHashes) >= maxSeenContentHashes {
		seenHashes = map[string]struct{}{}
	}
	seenHashes[key] = struct{}{}
	return false
}
