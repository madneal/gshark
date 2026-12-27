package pkgsearch

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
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
	requestTimeout       = 25 * time.Second
	maxMetaBytes         = 4 << 20
	maxArchiveBytes      = 10 << 20
	maxFileBytes         = 512 << 10
	maxPackagesPerRule   = 15
	maxFilesPerArchive   = 60
	maxMatchesPerFile    = 5
	snippetContextRunes  = 120
	maxSeenPackageKeys   = 8192
	userAgent            = "GShark/2.1 (+https://github.com/madneal/gshark)"
	npmSearchEndpoint    = "https://registry.npmjs.org/-/v1/search"
	npmRegistryBase      = "https://registry.npmjs.org/"
	pypiJSONBase         = "https://pypi.org/pypi/"
	pypiSearchEndpoint   = "https://pypi.org/search/"
)

var (
	pypiSearchNameRe = regexp.MustCompile(`<span[^>]+class=["'][^"']*package-snippet__name[^"']*["'][^>]*>([^<]+)</span>`)

	defaultSecretRe = regexp.MustCompile(strings.Join([]string{
		`AKIA[0-9A-Z]{16}`,
		`LTAI[A-Za-z0-9]{16,22}`,
		`AKID[A-Za-z0-9]{32}`,
		`sk_live_[A-Za-z0-9]{24,}`,
		`gh[pous]_[A-Za-z0-9]{36}`,
		`github_pat_[A-Za-z0-9_]{22,}`,
		`npm_[A-Za-z0-9]{36}`,
		`pypi-[A-Za-z0-9_-]{50,}`,
		`xox[baprs]-[0-9A-Za-z-]{20,}`,
		`sk-(?:admin|svcacct|proj)-[A-Za-z0-9_-]{30,}`,
		`ATATT3xFfGF0[A-Za-z0-9_=-]{30,}`,
		`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`,
		`(?i)(?:aws_secret_access_key|client_secret|private_key|secret_key|access_token|_authToken)\s*[:=]\s*["']?[A-Za-z0-9+/=._-]{16,}["']?`,
	}, "|"))

	scannableExts = map[string]bool{
		".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".jsx": true, ".tsx": true,
		".py": true, ".json": true, ".yml": true, ".yaml": true, ".toml": true,
		".ini": true, ".cfg": true, ".conf": true, ".env": true, ".sh": true,
		".npmrc": true, ".pypirc": true, ".properties": true, ".xml": true, ".txt": true,
	}

	seenPkgMu sync.Mutex
	seenPkgs  = map[string]struct{}{}

	httpClient = newSafeHTTPClient()
)

type packageArtifact struct {
	Registry    string
	Name        string
	Version     string
	ArchiveURL  string
	PackageURL  string
	VersionURL  string
	ArchiveKind string // "tgz" or "zip"
}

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

func RunNpmTask() model.ScanOutcome {
	return runRegistryTask(model.RuleTypeNpm, "npm", "npm 敏感信息报告", discoverNpmArtifacts)
}

func RunPyPITask() model.ScanOutcome {
	return runRegistryTask(model.RuleTypePyPI, "PyPI", "PyPI 敏感信息报告", discoverPyPIArtifacts)
}

func runRegistryTask(ruleType, label, reportTitle string, discover func(string) ([]packageArtifact, error)) model.ScanOutcome {
	err, rules := service.GetValidRulesByType(ruleType)
	if err != nil {
		global.GVA_LOG.Error("GetValidRulesByType err", zap.String("ruleType", ruleType), zap.Error(err))
		return model.ScanFailed(fmt.Sprintf("Failed to load %s rules: %v", label, err))
	}
	if len(rules) == 0 {
		msg := fmt.Sprintf("No enabled %s rules; provider skipped", label)
		global.GVA_LOG.Info(msg)
		return model.ScanSkipped(msg)
	}
	color.Infof("begin the %s search task\n", ruleType)
	if err := scanRules(rules, label, reportTitle, discover); err != nil {
		return model.ScanFailed(fmt.Sprintf("%s scan completed with errors: %v", label, err))
	}
	color.Infof("finish the %s search task\n", ruleType)
	return model.ScanSuccess(fmt.Sprintf("Completed %d %s rules", len(rules), label))
}

func scanRules(rules []model.Rule, label, reportTitle string, discover func(string) ([]packageArtifact, error)) error {
	var scanErrors []error
	var findings []service.InsertedFinding
	var notificationContent string

	for _, rule := range rules {
		customPattern, err := service.CompileMatchPattern(rule.MatchPattern)
		if err != nil {
			global.GVA_LOG.Error("compile match pattern error", zap.String("provider", label), zap.Error(err))
			scanErrors = append(scanErrors, fmt.Errorf("compile match pattern for %q: %w", rule.Content, err))
			continue
		}
		artifacts, err := discover(strings.TrimSpace(rule.Content))
		if err != nil {
			global.GVA_LOG.Warn("discover packages failed", zap.String("provider", label), zap.String("query", rule.Content), zap.Error(err))
			continue
		}
		var results []model.SearchResult
		pattern := customPattern
		if pattern == nil {
			pattern = defaultSecretRe
		}
		for _, art := range artifacts {
			if markSeenPackage(art.Registry, art.Name, art.Version) {
				continue
			}
			artResults, err := scanArtifact(rule, art, pattern)
			if err != nil {
				global.GVA_LOG.Debug("scan package artifact failed", zap.String("pkg", art.Name), zap.Error(err))
				continue
			}
			results = append(results, artResults...)
		}
		if len(results) == 0 {
			continue
		}
		stats := service.SaveSearchResultsWithStats(results, customPattern)
		global.GVA_LOG.Info(stats.Summary(rule.Content, label))
		findings = append(findings, stats.Items...)
		notificationContent += service.FormatInsertedSummary(rule.Content, stats.Inserted, stats.Repos, false)
	}

	if len(findings) > 0 {
		service.NotifyNewResults(reportTitle, service.FormatFindingsReport(findings))
	} else if notificationContent != "" && !global.GVA_CONFIG.System.NotifyVerifiedOnly {
		service.NotifyNewResults(reportTitle, notificationContent)
	}
	return errors.Join(scanErrors...)
}

func discoverNpmArtifacts(query string) ([]packageArtifact, error) {
	if query == "" {
		return nil, errors.New("empty npm query")
	}
	seen := map[string]bool{}
	var names []string
	if !strings.ContainsAny(query, " \t") {
		names = append(names, query)
		seen[query] = true
	}

	searchURL := fmt.Sprintf("%s?text=%s&size=%d", npmSearchEndpoint, url.QueryEscape(query), maxPackagesPerRule)
	if body, err := fetchBytes(searchURL, maxMetaBytes); err == nil {
		var payload struct {
			Objects []struct {
				Package struct {
					Name string `json:"name"`
				} `json:"package"`
			} `json:"objects"`
		}
		if json.Unmarshal(body, &payload) == nil {
			for _, obj := range payload.Objects {
				name := strings.TrimSpace(obj.Package.Name)
				if name != "" && !seen[name] && len(names) < maxPackagesPerRule {
					seen[name] = true
					names = append(names, name)
				}
			}
		}
	}

	artifacts := make([]packageArtifact, 0, len(names))
	for _, name := range names {
		metaURL := npmRegistryBase + escapeNpmPackage(name) + "/latest"
		body, err := fetchBytes(metaURL, maxMetaBytes)
		if err != nil {
			continue
		}
		var meta struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Dist    struct {
				Tarball string `json:"tarball"`
			} `json:"dist"`
		}
		if json.Unmarshal(body, &meta) != nil || meta.Dist.Tarball == "" || meta.Version == "" {
			continue
		}
		pkgName := meta.Name
		if pkgName == "" {
			pkgName = name
		}
		pkgURL := "https://www.npmjs.com/package/" + pkgName
		artifacts = append(artifacts, packageArtifact{
			Registry:    "npm",
			Name:        pkgName,
			Version:     meta.Version,
			ArchiveURL:  meta.Dist.Tarball,
			PackageURL:  pkgURL,
			VersionURL:  pkgURL + "/v/" + url.PathEscape(meta.Version),
			ArchiveKind: "tgz",
		})
	}
	return artifacts, nil
}

func escapeNpmPackage(name string) string {
	// Scoped packages like @org/pkg must encode '/' as %2F for registry.npmjs.org/<pkg>/latest
	// or keep @org/pkg directly (npm supports both; PathEscape handles @ and / cleanly).
	return url.PathEscape(name)
}

func discoverPyPIArtifacts(query string) ([]packageArtifact, error) {
	if query == "" {
		return nil, errors.New("empty pypi query")
	}
	seen := map[string]bool{}
	var names []string
	if !strings.ContainsAny(query, " \t") {
		names = append(names, query)
		seen[query] = true
	}

	// If query has spaces or exact lookup isn't sufficient, also discover via PyPI search HTML.
	searchURL := fmt.Sprintf("%s?q=%s", pypiSearchEndpoint, url.QueryEscape(query))
	if body, err := fetchBytes(searchURL, maxMetaBytes); err == nil {
		for _, m := range pypiSearchNameRe.FindAllStringSubmatch(string(body), maxPackagesPerRule*2) {
			if len(m) > 1 {
				name := strings.TrimSpace(m[1])
				if name != "" && !seen[name] && len(names) < maxPackagesPerRule {
					seen[name] = true
					names = append(names, name)
				}
			}
		}
	}

	artifacts := make([]packageArtifact, 0, len(names))
	for _, name := range names {
		metaURL := pypiJSONBase + url.PathEscape(name) + "/json"
		body, err := fetchBytes(metaURL, maxMetaBytes)
		if err != nil {
			continue
		}
		var meta struct {
			Info struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"info"`
			URLs []struct {
				PackageType string `json:"packagetype"`
				URL         string `json:"url"`
			} `json:"urls"`
		}
		if json.Unmarshal(body, &meta) != nil || meta.Info.Version == "" {
			continue
		}
		archiveURL, kind := pickPyPIArchive(meta.URLs)
		if archiveURL == "" {
			continue
		}
		pkgName := meta.Info.Name
		if pkgName == "" {
			pkgName = name
		}
		pkgURL := "https://pypi.org/project/" + url.PathEscape(pkgName) + "/"
		artifacts = append(artifacts, packageArtifact{
			Registry:    "pypi",
			Name:        pkgName,
			Version:     meta.Info.Version,
			ArchiveURL:  archiveURL,
			PackageURL:  pkgURL,
			VersionURL:  pkgURL + url.PathEscape(meta.Info.Version) + "/",
			ArchiveKind: kind,
		})
	}
	return artifacts, nil
}

func pickPyPIArchive(urls []struct {
	PackageType string `json:"packagetype"`
	URL         string `json:"url"`
}) (string, string) {
	var wheelURL string
	for _, u := range urls {
		lower := strings.ToLower(u.URL)
		if u.PackageType == "sdist" && (strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz")) {
			return u.URL, "tgz"
		}
		if wheelURL == "" && (u.PackageType == "bdist_wheel" || strings.HasSuffix(lower, ".whl") || strings.HasSuffix(lower, ".zip")) {
			wheelURL = u.URL
		}
	}
	if wheelURL != "" {
		return wheelURL, "zip"
	}
	return "", ""
}

func scanArtifact(rule model.Rule, art packageArtifact, pattern *regexp.Regexp) ([]model.SearchResult, error) {
	data, err := fetchBytes(art.ArchiveURL, maxArchiveBytes)
	if err != nil {
		return nil, err
	}
	var results []model.SearchResult
	onFile := func(filePath, content string) {
		if res, ok := inspectArchiveFile(rule, art, filePath, content, pattern); ok {
			results = append(results, res)
		}
	}
	if art.ArchiveKind == "zip" {
		err = walkZip(data, onFile)
	} else {
		err = walkTarGz(data, onFile)
	}
	return results, err
}

func walkTarGz(data []byte, onFile func(filePath, content string)) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	scanned := 0
	for scanned < maxFilesPerArchive {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg || hdr.Size <= 0 || hdr.Size > maxFileBytes || !isScannablePath(hdr.Name) {
			continue
		}
		content, err := io.ReadAll(io.LimitReader(tr, maxFileBytes))
		if err != nil {
			continue
		}
		scanned++
		onFile(hdr.Name, string(content))
	}
	return nil
}

func walkZip(data []byte, onFile func(filePath, content string)) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	scanned := 0
	for _, f := range zr.File {
		if scanned >= maxFilesPerArchive {
			break
		}
		if f.FileInfo().IsDir() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > maxFileBytes || !isScannablePath(f.Name) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		content, readErr := io.ReadAll(io.LimitReader(rc, maxFileBytes))
		rc.Close()
		if readErr != nil {
			continue
		}
		scanned++
		onFile(f.Name, string(content))
	}
	return nil
}

func isScannablePath(p string) bool {
	norm := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	if strings.Contains(norm, "/node_modules/") || strings.Contains(norm, "/__pycache__/") ||
		strings.HasSuffix(norm, ".min.js") || strings.HasSuffix(norm, ".map") {
		return false
	}
	base := path.Base(norm)
	if base == ".env" || strings.HasPrefix(base, ".env.") || base == ".npmrc" || base == ".pypirc" {
		return true
	}
	return scannableExts[path.Ext(base)]
}

func inspectArchiveFile(rule model.Rule, art packageArtifact, filePath, content string, pattern *regexp.Regexp) (model.SearchResult, bool) {
	snippets := extractMatchSnippets(content, pattern)
	if len(snippets) == 0 {
		return model.SearchResult{}, false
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
		Repo:            fmt.Sprintf("%s:%s@%s", art.Registry, art.Name, art.Version),
		RepoUrl:         art.PackageURL,
		Path:            filePath,
		Url:             art.VersionURL,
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

func extractMatchSnippets(content string, pattern *regexp.Regexp) []string {
	locs := pattern.FindAllStringIndex(content, maxMatchesPerFile*2)
	if len(locs) == 0 {
		return nil
	}
	seen := map[string]bool{}
	snippets := make([]string, 0, maxMatchesPerFile)
	for _, loc := range locs {
		if len(snippets) >= maxMatchesPerFile {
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

func fetchBytes(targetURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func markSeenPackage(registry, name, version string) bool {
	key := registry + ":" + name + "@" + version
	seenPkgMu.Lock()
	defer seenPkgMu.Unlock()
	if _, ok := seenPkgs[key]; ok {
		return true
	}
	if len(seenPkgs) >= maxSeenPackageKeys {
		seenPkgs = map[string]struct{}{}
	}
	seenPkgs[key] = struct{}{}
	return false
}
