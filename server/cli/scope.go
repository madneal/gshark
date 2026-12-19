package cli

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/madneal/gshark/client"
	"github.com/spf13/cobra"
)

const (
	maxRuleContentLen = 100
	maxRuleNameLen    = 100
	maxRuleDescLen    = 300
	maxRulePatternLen = 200

	cloudKeyMatchPattern    = `(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32})`
	secretAssignPattern     = `(?i)(password|passwd|secret|api[_-]?key|access[_-]?token|private[_-]?key|authorization)\s*[:=]\s*['"]?[^\s'"]{8,}`
	databaseURIMatchPattern = `(?i)(jdbc:|mongodb(\+srv)?://|postgres(ql)?://|mysql://|redis://)[^\s'"]+`
	generalLeakPattern      = `(?i)(AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22}|AKID[A-Za-z0-9]{32}|(secret|password|api[_-]?key|access[_-]?token)\s*[:=]\s*['"]?[^\s'"]{8,})`
	postmanLeakPattern      = `(?i)(authorization|bearer|x-api-key|api[_-]?key|secret|token|password|AKIA[0-9A-Z]{16}|LTAI[A-Za-z0-9]{16,22})`
)

var validScopeProviders = map[string]bool{
	"github":            true,
	"github_repository": true,
	"github_issue":      true,
	"gist":              true,
	"gitlab":            true,
	"postman":           true,
	"sourcegraph":       true,
	"domain":            true,
}

type plannedRule struct {
	RuleType     string `json:"ruleType"`
	Name         string `json:"name"`
	Content      string `json:"content"`
	Desc         string `json:"desc"`
	MatchPattern string `json:"matchPattern"`
	Status       bool   `json:"status"`
}

func importScopeCommand(prepare connector, output *string) *cobra.Command {
	var file, providersRaw, preset, prefix string
	var targets []string
	var enabled, dryRun bool

	cmd := &cobra.Command{
		Use:   "import-scope",
		Short: "Generate and import scanning rules from a target scope list or HackerOne CSV",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if *output != "json" && *output != "text" {
				return fmt.Errorf("--output must be json or text")
			}
			if file == "" && len(targets) == 0 {
				return fmt.Errorf("provide --file or at least one --target")
			}
			preset = strings.ToLower(strings.TrimSpace(preset))
			if preset != "bounty" && preset != "cloud" && preset != "minimal" {
				return fmt.Errorf("--preset must be bounty, cloud or minimal")
			}
			providers, err := parseScopeProviders(providersRaw)
			if err != nil {
				return err
			}

			scopeItems, err := loadScopeTargets(cmd, file, targets)
			if err != nil {
				return err
			}
			if len(scopeItems) == 0 {
				return fmt.Errorf("no valid targets found in scope input")
			}

			planned := buildScopeRules(scopeItems, providers, preset, strings.TrimSpace(prefix), enabled)
			if len(planned) == 0 {
				return fmt.Errorf("no rules generated for the given targets and providers")
			}

			if dryRun {
				return emitScopeSummary(cmd, *output, map[string]interface{}{
					"dryRun":    true,
					"targets":   len(scopeItems),
					"planned":   len(planned),
					"created":   0,
					"skipped":   0,
					"failed":    0,
					"providers": providers,
					"preset":    preset,
					"rules":     planned,
				})
			}

			c, err := prepare(cmd)
			if err != nil {
				return err
			}
			existing, err := fetchExistingRuleKeys(cmd, c)
			if err != nil {
				return fmt.Errorf("list existing rules: %w", err)
			}

			created, skipped, failed := 0, 0, 0
			failures := make([]map[string]string, 0)
			for _, rule := range planned {
				key := ruleIdentityKey(rule.RuleType, rule.Content)
				if existing[key] {
					skipped++
					continue
				}
				payload := map[string]interface{}{
					"ruleType":     rule.RuleType,
					"name":         rule.Name,
					"content":      rule.Content,
					"desc":         rule.Desc,
					"matchPattern": rule.MatchPattern,
					"status":       rule.Status,
				}
				if _, err := c.Mutate(cmd.Context(), http.MethodPost, "rule/createRule", payload); err != nil {
					if isDuplicateRuleError(err) {
						skipped++
						existing[key] = true
						continue
					}
					failed++
					failures = append(failures, map[string]string{
						"ruleType": rule.RuleType,
						"name":     rule.Name,
						"content":  rule.Content,
						"error":    err.Error(),
					})
					continue
				}
				created++
				existing[key] = true
			}

			summary := map[string]interface{}{
				"dryRun":    false,
				"targets":   len(scopeItems),
				"planned":   len(planned),
				"created":   created,
				"skipped":   skipped,
				"failed":    failed,
				"providers": providers,
				"preset":    preset,
			}
			if len(failures) > 0 {
				summary["failures"] = failures
			}
			if err := emitScopeSummary(cmd, *output, summary); err != nil {
				return err
			}
			if failed > 0 {
				return fmt.Errorf("failed to create %d of %d rules", failed, len(planned))
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&file, "file", "f", "", "Scope file path (plain text list or HackerOne CSV; '-' for stdin)")
	cmd.Flags().StringArrayVarP(&targets, "target", "t", nil, "Target domain, wildcard, URL, or brand keyword (repeatable)")
	cmd.Flags().StringVar(&providersRaw, "providers", "github,postman,sourcegraph", "Comma-separated rule types (github,github_repository,github_issue,gist,gitlab,postman,sourcegraph,domain)")
	cmd.Flags().StringVar(&preset, "preset", "bounty", "Rule preset: bounty, cloud, or minimal")
	cmd.Flags().StringVar(&prefix, "prefix", "", "Optional prefix for generated rule names (e.g. h1-acme)")
	cmd.Flags().BoolVar(&enabled, "enabled", true, "Enable imported rules immediately")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview generated rules without calling the server")
	return cmd
}

func parseScopeProviders(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool)
	providers := make([]string, 0, len(parts))
	for _, part := range parts {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if !validScopeProviders[p] {
			return nil, fmt.Errorf("unsupported provider %q (valid: github, github_repository, github_issue, gist, gitlab, postman, sourcegraph, domain)", p)
		}
		if !seen[p] {
			seen[p] = true
			providers = append(providers, p)
		}
	}
	if len(providers) == 0 {
		return nil, fmt.Errorf("--providers must include at least one valid rule type")
	}
	return providers, nil
}

func loadScopeTargets(cmd *cobra.Command, file string, inline []string) ([]string, error) {
	rawItems := make([]string, 0, len(inline))
	rawItems = append(rawItems, inline...)

	if file != "" {
		var r io.Reader
		if file == "-" {
			r = cmd.InOrStdin()
		} else {
			f, err := os.Open(file)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			r = f
		}
		content, err := io.ReadAll(io.LimitReader(r, 4<<20))
		if err != nil {
			return nil, err
		}
		fileItems, err := parseScopeContent(string(content))
		if err != nil {
			return nil, err
		}
		rawItems = append(rawItems, fileItems...)
	}

	seen := make(map[string]bool)
	result := make([]string, 0, len(rawItems))
	for _, raw := range rawItems {
		normalized := normalizeScopeTarget(raw)
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		result = append(result, normalized)
	}
	return result, nil
}

func parseScopeContent(content string) ([]string, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(content, "\ufeff"))
	if trimmed == "" {
		return nil, nil
	}
	firstLine, _, _ := strings.Cut(trimmed, "\n")
	if isScopeCSVHeader(firstLine) {
		return parseScopeCSV(trimmed)
	}
	items := make([]string, 0)
	scanner := bufio.NewScanner(strings.NewReader(trimmed))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if idx := strings.Index(line, " #"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line != "" {
			items = append(items, line)
		}
	}
	return items, scanner.Err()
}

func isScopeCSVHeader(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	return strings.Contains(lower, ",") && (strings.Contains(lower, "identifier") || strings.Contains(lower, "asset_type"))
}

func parseScopeCSV(content string) ([]string, error) {
	reader := csv.NewReader(strings.NewReader(content))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse scope CSV: %w", err)
	}
	if len(rows) < 2 {
		return nil, nil
	}
	header := rows[0]
	idCol, typeCol, eligibleCol := -1, -1, -1
	for i, col := range header {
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
		return nil, fmt.Errorf("CSV scope file is missing an identifier column")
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
		if typeCol >= 0 && typeCol < len(row) {
			assetType := strings.ToUpper(strings.TrimSpace(row[typeCol]))
			switch assetType {
			case "CIDR", "IP_ADDRESS", "HARDWARE", "APPLE_STORE_APP_ID", "GOOGLE_PLAY_APP_ID", "DOWNLOADABLE_EXECUTABLES", "WINDOWS_APP_STORE_APP_ID":
				continue
			}
		}
		if val := strings.TrimSpace(row[idCol]); val != "" {
			items = append(items, val)
		}
	}
	return items, nil
}

func normalizeScopeTarget(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`)
	if s == "" || strings.HasPrefix(s, "#") {
		return ""
	}
	// Preserve org or org/repo for GitHub/GitLab source_code scope URLs instead of collapsing to github.com.
	if strings.Contains(s, "://") {
		if parsed, err := url.Parse(s); err == nil && parsed.Host != "" {
			host := strings.ToLower(parsed.Hostname())
			if host == "github.com" || host == "gitlab.com" {
				pathParts := strings.FieldsFunc(strings.Trim(parsed.Path, "/"), func(r rune) bool { return r == '/' })
				if len(pathParts) >= 2 {
					s = pathParts[0] + "/" + strings.TrimSuffix(pathParts[1], ".git")
				} else if len(pathParts) == 1 {
					s = pathParts[0]
				}
			} else {
				s = host
			}
		}
	}
	// Strip wildcard prefixes such as *.example.com or *example.com.
	s = strings.TrimPrefix(s, "*.")
	s = strings.TrimPrefix(s, "*")
	s = strings.TrimPrefix(s, ".")
	// If it looks like host/path (and not a github org/repo), take the host part.
	if idx := strings.Index(s, "/"); idx > 0 {
		hostPart := s[:idx]
		if strings.Contains(hostPart, ".") {
			s = hostPart
		}
	}
	// Strip port suffix like example.com:8443.
	if idx := strings.LastIndex(s, ":"); idx > 0 {
		if _, err := strconv.Atoi(s[idx+1:]); err == nil {
			s = s[:idx]
		}
	}
	s = strings.TrimSpace(s)
	if len(s) < 2 || strings.ContainsAny(s, " \t\r\n") {
		return ""
	}
	return s
}

func buildScopeRules(targets, providers []string, preset, prefix string, enabled bool) []plannedRule {
	seen := make(map[string]bool)
	rules := make([]plannedRule, 0, len(targets)*len(providers))

	addRule := func(ruleType, target, suffix, content, pattern, desc string) {
		content = strings.TrimSpace(content)
		if content == "" || len(content) > maxRuleContentLen {
			return
		}
		if len(pattern) > maxRulePatternLen {
			pattern = ""
		}
		key := ruleIdentityKey(ruleType, content)
		if seen[key] {
			return
		}
		seen[key] = true
		rules = append(rules, plannedRule{
			RuleType:     ruleType,
			Name:         formatScopeRuleName(prefix, target, ruleType, suffix),
			Content:      content,
			Desc:         truncateRunes(desc, maxRuleDescLen),
			MatchPattern: pattern,
			Status:       enabled,
		})
	}

	for _, target := range targets {
		quoted := quoteSearchTarget(target)
		scopeLabel := target
		if prefix != "" {
			scopeLabel = prefix + " / " + target
		}

		for _, provider := range providers {
			if provider == "domain" {
				if strings.Contains(target, ".") && !strings.Contains(target, "/") {
					addRule("domain", target, "dns", target, "", "Scope domain rule for "+scopeLabel)
				}
				continue
			}

			switch preset {
			case "minimal":
				addRule(provider, target, "scope", target, "", "Scope rule for "+scopeLabel)

			case "cloud":
				if provider == "github" || provider == "sourcegraph" {
					query := quoted + " (AKIA OR LTAI OR AKID)"
					if len(query) > maxRuleContentLen {
						query = target
					}
					addRule(provider, target, "cloud", query, cloudKeyMatchPattern, "Cloud AK/SK leak rule for "+scopeLabel)
				} else {
					addRule(provider, target, "cloud", target, cloudKeyMatchPattern, "Cloud AK/SK leak rule for "+scopeLabel)
				}

			default: // bounty
				switch provider {
				case "github":
					cloudQuery := quoted + " (AKIA OR LTAI OR AKID)"
					if len(cloudQuery) <= maxRuleContentLen {
						addRule(provider, target, "cloud", cloudQuery, cloudKeyMatchPattern, "Cloud AK/SK leak rule for "+scopeLabel)
					} else {
						addRule(provider, target, "cloud", target, cloudKeyMatchPattern, "Cloud AK/SK leak rule for "+scopeLabel)
					}
					secretQuery := quoted + " (password OR secret OR token OR apikey)"
					if len(secretQuery) <= maxRuleContentLen {
						addRule(provider, target, "secrets", secretQuery, secretAssignPattern, "Credential & secret leak rule for "+scopeLabel)
					}
					dbQuery := quoted + " (jdbc: OR mongodb:// OR postgres:// OR redis://)"
					if len(dbQuery) <= maxRuleContentLen {
						addRule(provider, target, "db", dbQuery, databaseURIMatchPattern, "Database URI leak rule for "+scopeLabel)
					}
				case "sourcegraph":
					sgQuery := quoted + " (AKIA OR LTAI OR AKID OR secret OR password OR token)"
					if len(sgQuery) > maxRuleContentLen {
						sgQuery = target
					}
					addRule(provider, target, "leaks", sgQuery, generalLeakPattern, "Sourcegraph credential leak rule for "+scopeLabel)
				case "postman":
					addRule(provider, target, "postman", target, postmanLeakPattern, "Postman public workspace/request leak rule for "+scopeLabel)
				case "gitlab":
					addRule(provider, target, "gitlab", target, generalLeakPattern, "GitLab credential leak rule for "+scopeLabel)
				default:
					addRule(provider, target, "leaks", target, generalLeakPattern, "Credential leak rule for "+scopeLabel)
				}
			}
		}
	}
	return rules
}

func quoteSearchTarget(target string) string {
	if strings.ContainsAny(target, ".-/") {
		return `"` + target + `"`
	}
	return target
}

func formatScopeRuleName(prefix, target, provider, suffix string) string {
	parts := make([]string, 0, 4)
	if prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, target, provider)
	if suffix != "" && suffix != provider {
		parts = append(parts, suffix)
	}
	return truncateRunes(strings.Join(parts, ":"), maxRuleNameLen)
}

func truncateRunes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func ruleIdentityKey(ruleType, content string) string {
	return strings.ToLower(strings.TrimSpace(ruleType)) + "\x00" + strings.TrimSpace(content)
}

func fetchExistingRuleKeys(cmd *cobra.Command, c *client.Client) (map[string]bool, error) {
	existing := make(map[string]bool)
	for page := 1; ; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {"100"}}
		data, err := c.Get(cmd.Context(), "rule/getRuleList", q)
		if err != nil {
			return nil, err
		}
		var pageResp struct {
			List []struct {
				RuleType string `json:"ruleType"`
				Content  string `json:"content"`
			} `json:"list"`
			Total int64 `json:"total"`
		}
		if err := json.Unmarshal(data, &pageResp); err != nil {
			return nil, err
		}
		for _, item := range pageResp.List {
			existing[ruleIdentityKey(item.RuleType, item.Content)] = true
		}
		if len(pageResp.List) < 100 || int64(page*100) >= pageResp.Total {
			break
		}
	}
	return existing, nil
}

func isDuplicateRuleError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique") || strings.Contains(msg, "已存在")
}

func emitScopeSummary(cmd *cobra.Command, output string, summary map[string]interface{}) error {
	if output == "json" {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(summary)
	}
	if rules, ok := summary["rules"].([]plannedRule); ok && len(rules) > 0 {
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(w, "PROVIDER\tNAME\tCONTENT\tMATCH_PATTERN")
		for _, r := range rules {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.RuleType, r.Name, r.Content, r.MatchPattern)
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "Targets: %v; planned: %v; created: %v; skipped: %v; failed: %v\n",
		summary["targets"], summary["planned"], summary["created"], summary["skipped"], summary["failed"])
	return err
}
