package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
)

const (
	ValidationSkipped    = "skipped"
	ValidationValid      = "valid"
	ValidationInvalid    = "invalid"
	ValidationDeferred   = "deferred"
	keyValidationTimeout = 15 * time.Second
	maxPairedChecks      = 3
)

var (
	keyValidationClient = &http.Client{Timeout: keyValidationTimeout}
	keyValidationNow    = func() time.Time { return time.Now().UTC() }
	awsARNExtractRe     = regexp.MustCompile(`arn:aws[a-z-]*:iam::[0-9]{12}:[^\s<"']+`)
	coupangLptagRe      = regexp.MustCompile(`lptag=([A-Za-z0-9_-]+)`)
)

// KeyValidationResult carries the validation status and non-secret verified identity summary.
type KeyValidationResult struct {
	Status   string
	Provider string
	Detail   string
}

type keyDetector struct {
	provider string
	pattern  *regexp.Regexp
}

type pairedKeyDetector struct {
	provider       string
	contextPattern *regexp.Regexp
	idPattern      *regexp.Regexp
	secretPattern  *regexp.Regexp
}

type detectedKey struct {
	provider string
	value    string
	secret   string
}

// Built-in detectors make key validation automatic. Search rules only decide
// what to search for; they do not need to know how a provider validates keys.
var keyDetectors = []keyDetector{
	{provider: "github", pattern: regexp.MustCompile(`(?:gh[pousr]_[A-Za-z0-9_]{16,}|github_pat_[A-Za-z0-9_]{20,})`)},
	{provider: "gitlab", pattern: regexp.MustCompile(`glpat-[A-Za-z0-9_-]{20,}`)},
	{provider: "sourcegraph", pattern: regexp.MustCompile(`sgp_[A-Za-z0-9_-]{20,}`)},
	{provider: "postman", pattern: regexp.MustCompile(`PMAK-[A-Za-z0-9_-]{20,}`)},
	{provider: "slack", pattern: regexp.MustCompile(`xox[bp]-[0-9]{10,13}-[0-9A-Za-z-]{10,}`)},
	{provider: "stripe", pattern: regexp.MustCompile(`(?:sk|rk)_live_[0-9A-Za-z]{20,}`)},
	{provider: "openai", pattern: regexp.MustCompile(`(?:sk-proj-[A-Za-z0-9_-]{32,}|sk-svcacct-[A-Za-z0-9_-]{32,}|sk-[A-Za-z0-9]{48}\b)`)},
	{provider: "anthropic", pattern: regexp.MustCompile(`sk-ant-api03-[A-Za-z0-9_-]{60,}`)},
}

// Paired cloud credential detectors only trigger active validation when both
// the access key ID and a labeled secret appear in the matched snippet, so
// truncated snippets containing only an ID are not falsely discarded.
var pairedKeyDetectors = []pairedKeyDetector{
	{
		provider:      "aws",
		idPattern:     regexp.MustCompile(`\b(AKIA[0-9A-Z]{16})\b`),
		secretPattern: regexp.MustCompile(`(?i)(?:aws[_-]?secret(?:[_-]?access)?[_-]?key|secret[_-]?access[_-]?key|aws[_-]?secret|secret[_-]?key)[\s"'` + "`" + `]*[:=][\s"'` + "`" + `]*([A-Za-z0-9/+=]{40})(?:[^A-Za-z0-9/+=]|$)`),
	},
	{
		provider:      "aliyun",
		idPattern:     regexp.MustCompile(`\b(LTAI[A-Za-z0-9]{16,22})\b`),
		secretPattern: regexp.MustCompile(`(?i)(?:access[_-]?key[_-]?secret|aliyun[_-]?(?:access[_-]?)?secret|ali[_-]?secret|oss[_-]?(?:access[_-]?)?secret|access[_-]?secret|secret[_-]?key)[\s"'` + "`" + `]*[:=][\s"'` + "`" + `]*([A-Za-z0-9]{24,35})(?:[^A-Za-z0-9]|$)`),
	},
	{
		provider:      "tencent",
		idPattern:     regexp.MustCompile(`\b(AKID[A-Za-z0-9]{32})\b`),
		secretPattern: regexp.MustCompile(`(?i)(?:tencent(?:cloud)?[_-]?secret[_-]?key|qcloud[_-]?secret[_-]?key|cos[_-]?secret[_-]?key|secret[_-]?key)[\s"'` + "`" + `]*[:=][\s"'` + "`" + `]*([A-Za-z0-9]{32})(?:[^A-Za-z0-9]|$)`),
	},
	{
		provider:       "coupang",
		contextPattern: regexp.MustCompile(`(?i)coupang`),
		idPattern:      regexp.MustCompile(`(?i)(?:coupang[_-]?)?access[_-]?key[\s"'` + "`" + `]*[:=][\s"'` + "`" + `]*([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:[^0-9a-f-]|$)`),
		secretPattern:  regexp.MustCompile(`(?i)(?:coupang[_-]?)?secret[_-]?key[\s"'` + "`" + `]*[:=][\s"'` + "`" + `]*([0-9a-f]{40})(?:[^0-9a-f]|$)`),
	},
}

// ValidateSearchResultKeys detects supported keys in a result and validates
// them with the owning provider using strictly read-only endpoints.
func ValidateSearchResultKeys(result model.SearchResult) (string, error) {
	outcome, err := ValidateSearchResultKeysDetailed(result)
	return outcome.Status, err
}

// ValidateSearchResultKeysDetailed validates detected keys and returns both status
// and a non-secret verified identity summary (e.g. AWS ARN, Slack team, GitHub user).
func ValidateSearchResultKeysDetailed(result model.SearchResult) (KeyValidationResult, error) {
	keys := detectKeys(SearchResultFullContent(result))
	if len(keys) == 0 {
		return KeyValidationResult{Status: ValidationSkipped}, nil
	}

	var deferredErr error
	for _, key := range keys {
		outcome, err := validateKey(context.Background(), key)
		if outcome.Status == ValidationValid {
			return outcome, nil
		}
		if outcome.Status == ValidationDeferred || err != nil {
			if err == nil {
				err = errors.New("validation deferred")
			}
			deferredErr = fmt.Errorf("%s key validation failed: %w", key.provider, err)
		}
	}
	if deferredErr != nil {
		return KeyValidationResult{Status: ValidationDeferred}, deferredErr
	}
	return KeyValidationResult{Status: ValidationInvalid}, nil
}

type positionedToken struct {
	value string
	pos   int
}

func detectKeys(content string) []detectedKey {
	seen := make(map[detectedKey]struct{})
	keys := make([]detectedKey, 0)
	for _, detector := range keyDetectors {
		for _, value := range detector.pattern.FindAllString(content, -1) {
			key := detectedKey{provider: detector.provider, value: value}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			keys = append(keys, key)
		}
	}
	for _, detector := range pairedKeyDetectors {
		if detector.contextPattern != nil && !detector.contextPattern.MatchString(content) {
			continue
		}
		ids := findPositionedSubmatch(detector.idPattern, content)
		secrets := findPositionedSubmatch(detector.secretPattern, content)
		if len(ids) == 0 || len(secrets) == 0 {
			continue
		}
		added := 0
		for _, id := range ids {
			if added >= maxPairedChecks {
				break
			}
			bestSecret := nearestSecret(id, secrets)
			if bestSecret == "" {
				continue
			}
			key := detectedKey{provider: detector.provider, value: id.value, secret: bestSecret}
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			keys = append(keys, key)
			added++
		}
	}
	return keys
}

func findPositionedSubmatch(re *regexp.Regexp, content string) []positionedToken {
	matches := re.FindAllStringSubmatchIndex(content, -1)
	tokens := make([]positionedToken, 0, len(matches))
	for _, idx := range matches {
		if len(idx) < 4 || idx[2] < 0 || idx[3] < 0 {
			continue
		}
		tokens = append(tokens, positionedToken{
			value: content[idx[2]:idx[3]],
			pos:   idx[2],
		})
	}
	return tokens
}

func nearestSecret(id positionedToken, secrets []positionedToken) string {
	bestVal := ""
	bestDist := -1
	for _, sec := range secrets {
		if sec.value == "" || sec.value == id.value {
			continue
		}
		dist := sec.pos - id.pos
		if dist < 0 {
			dist = -dist
		}
		if bestDist < 0 || dist < bestDist {
			bestDist = dist
			bestVal = sec.value
		}
	}
	return bestVal
}

func validateKey(ctx context.Context, key detectedKey) (KeyValidationResult, error) {
	switch key.provider {
	case "aws":
		return validateAWSKey(ctx, key.value, key.secret)
	case "aliyun":
		return validateAliyunKey(ctx, key.value, key.secret)
	case "tencent":
		return validateTencentKey(ctx, key.value, key.secret)
	case "coupang":
		return validateCoupangKey(ctx, key.value, key.secret)
	}

	req, err := buildTokenValidationRequest(ctx, key.provider, key.value)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: key.provider}, err
	}
	resp, err := keyValidationClient.Do(req)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: key.provider}, err
	}
	defer resp.Body.Close()
	responseBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: key.provider}, readErr
	}
	return interpretTokenValidationResponse(key.provider, key.value, resp.StatusCode, responseBody)
}

func buildTokenValidationRequest(ctx context.Context, provider, key string) (*http.Request, error) {
	endpoint, headers, err := validationEndpoint(provider, key)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	var body io.Reader
	switch provider {
	case "sourcegraph":
		method = http.MethodPost
		payload, marshalErr := json.Marshal(map[string]string{"query": "query { currentUser { username } }"})
		if marshalErr != nil {
			return nil, marshalErr
		}
		body = bytes.NewReader(payload)
	case "slack":
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	for _, header := range headers {
		req.Header.Set(header[0], header[1])
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GShark-key-validator")
	if provider == "sourcegraph" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func interpretTokenValidationResponse(provider, key string, statusCode int, responseBody []byte) (KeyValidationResult, error) {
	switch provider {
	case "slack":
		if statusCode >= 200 && statusCode < 300 {
			var payload struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
				Team  string `json:"team"`
				User  string `json:"user"`
			}
			if err := json.Unmarshal(responseBody, &payload); err != nil {
				return KeyValidationResult{Status: ValidationDeferred, Provider: provider}, fmt.Errorf("invalid Slack auth.test response: %w", err)
			}
			if payload.OK {
				detail := formatProviderIdentity("slack", payload.Team, payload.User)
				return KeyValidationResult{Status: ValidationValid, Provider: provider, Detail: detail}, nil
			}
			switch payload.Error {
			case "invalid_auth", "not_authed", "token_revoked", "token_expired", "account_inactive", "invalid_arg_name":
				return KeyValidationResult{Status: ValidationInvalid, Provider: provider}, nil
			default:
				return KeyValidationResult{Status: ValidationDeferred, Provider: provider}, fmt.Errorf("Slack auth.test returned error %q", payload.Error)
			}
		}
		if statusCode == http.StatusUnauthorized {
			return KeyValidationResult{Status: ValidationInvalid, Provider: provider}, nil
		}
		return KeyValidationResult{Status: ValidationDeferred, Provider: provider}, fmt.Errorf("validation API returned HTTP %d", statusCode)

	case "stripe":
		switch {
		case statusCode >= 200 && statusCode < 300:
			var acct struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(responseBody, &acct)
			return KeyValidationResult{Status: ValidationValid, Provider: provider, Detail: formatProviderIdentity("stripe", acct.ID, "live_key")}, nil
		case statusCode == http.StatusUnauthorized:
			return KeyValidationResult{Status: ValidationInvalid, Provider: provider}, nil
		case statusCode == http.StatusForbidden && strings.HasPrefix(key, "rk_live_"):
			return KeyValidationResult{Status: ValidationValid, Provider: provider, Detail: "stripe:restricted_live_key"}, nil
		default:
			return KeyValidationResult{Status: ValidationDeferred, Provider: provider}, fmt.Errorf("validation API returned HTTP %d", statusCode)
		}

	case "openai":
		switch {
		case statusCode >= 200 && statusCode < 300:
			return KeyValidationResult{Status: ValidationValid, Provider: provider, Detail: "openai:live_key"}, nil
		case statusCode == http.StatusUnauthorized:
			return KeyValidationResult{Status: ValidationInvalid, Provider: provider}, nil
		case statusCode == http.StatusForbidden:
			bodyLower := strings.ToLower(string(responseBody))
			if strings.Contains(bodyLower, "insufficient permissions") || strings.Contains(bodyLower, "missing scope") {
				return KeyValidationResult{Status: ValidationValid, Provider: provider, Detail: "openai:restricted_live_key"}, nil
			}
			return KeyValidationResult{Status: ValidationDeferred, Provider: provider}, fmt.Errorf("validation API returned HTTP %d", statusCode)
		default:
			return KeyValidationResult{Status: ValidationDeferred, Provider: provider}, fmt.Errorf("validation API returned HTTP %d", statusCode)
		}

	default:
		switch {
		case statusCode >= 200 && statusCode < 300:
			if provider == "sourcegraph" {
				var payload struct {
					Data struct {
						CurrentUser *struct {
							Username string `json:"username"`
						} `json:"currentUser"`
					} `json:"data"`
					Errors []json.RawMessage `json:"errors"`
				}
				if json.Unmarshal(responseBody, &payload) != nil || len(payload.Errors) > 0 || payload.Data.CurrentUser == nil {
					return KeyValidationResult{Status: ValidationInvalid, Provider: provider}, nil
				}
				return KeyValidationResult{
					Status:   ValidationValid,
					Provider: provider,
					Detail:   formatProviderIdentity("sourcegraph", payload.Data.CurrentUser.Username, ""),
				}, nil
			}
			return KeyValidationResult{
				Status:   ValidationValid,
				Provider: provider,
				Detail:   extractGenericIdentity(provider, responseBody),
			}, nil
		case statusCode == http.StatusUnauthorized:
			return KeyValidationResult{Status: ValidationInvalid, Provider: provider}, nil
		default:
			return KeyValidationResult{Status: ValidationDeferred, Provider: provider}, fmt.Errorf("validation API returned HTTP %d", statusCode)
		}
	}
}

func extractGenericIdentity(provider string, body []byte) string {
	switch provider {
	case "github":
		var u struct {
			Login string `json:"login"`
		}
		if json.Unmarshal(body, &u) == nil && u.Login != "" {
			return "github:" + u.Login
		}
		return "github:live_token"
	case "gitlab":
		var u struct {
			Username string `json:"username"`
		}
		if json.Unmarshal(body, &u) == nil && u.Username != "" {
			return "gitlab:" + u.Username
		}
		return "gitlab:live_token"
	case "postman":
		var p struct {
			User struct {
				Username string `json:"username"`
			} `json:"user"`
		}
		if json.Unmarshal(body, &p) == nil && p.User.Username != "" {
			return "postman:" + p.User.Username
		}
		return "postman:live_key"
	case "anthropic":
		return "anthropic:live_key"
	default:
		return provider + ":valid"
	}
}

func formatProviderIdentity(provider, primary, secondary string) string {
	primary = strings.TrimSpace(primary)
	secondary = strings.TrimSpace(secondary)
	if primary != "" && secondary != "" && secondary != "live_key" {
		return fmt.Sprintf("%s:%s/%s", provider, primary, secondary)
	}
	if primary != "" {
		return fmt.Sprintf("%s:%s", provider, primary)
	}
	if secondary != "" {
		return fmt.Sprintf("%s:%s", provider, secondary)
	}
	return provider + ":valid"
}

func validationEndpoint(provider, key string) (string, [][2]string, error) {
	switch provider {
	case "github":
		if strings.HasPrefix(key, "ghr_") {
			return "", nil, errors.New("GitHub refresh tokens cannot authenticate REST API requests")
		}
		if strings.HasPrefix(key, "ghs_") {
			return "https://api.github.com/installation/repositories", [][2]string{{"Authorization", "Bearer " + key}}, nil
		}
		return "https://api.github.com/user", [][2]string{{"Authorization", "Bearer " + key}}, nil
	case "gitlab":
		base := strings.TrimRight(strings.TrimSpace(global.GVA_CONFIG.System.GitlabBase), "/")
		if base == "" {
			base = "https://gitlab.com"
		}
		return base + "/api/v4/user", [][2]string{{"PRIVATE-TOKEN", key}}, nil
	case "sourcegraph":
		base := strings.TrimRight(strings.TrimSpace(global.GVA_CONFIG.Search.SourcegraphURL), "/")
		if base == "" {
			base = "https://sourcegraph.com"
		}
		return base + "/.api/graphql", [][2]string{{"Authorization", "token " + key}}, nil
	case "postman":
		return "https://api.getpostman.com/me", [][2]string{{"X-Api-Key", key}}, nil
	case "slack":
		return "https://slack.com/api/auth.test", [][2]string{{"Authorization", "Bearer " + key}}, nil
	case "stripe":
		return "https://api.stripe.com/v1/account", [][2]string{{"Authorization", "Bearer " + key}}, nil
	case "openai":
		return "https://api.openai.com/v1/models", [][2]string{{"Authorization", "Bearer " + key}}, nil
	case "anthropic":
		return "https://api.anthropic.com/v1/models", [][2]string{
			{"x-api-key", key},
			{"anthropic-version", "2023-06-01"},
		}, nil
	default:
		return "", nil, fmt.Errorf("unsupported key validation provider %q", provider)
	}
}

func validateAWSKey(ctx context.Context, accessKeyID, secretAccessKey string) (KeyValidationResult, error) {
	const (
		host        = "sts.amazonaws.com"
		region      = "us-east-1"
		serviceName = "sts"
		payload     = "Action=GetCallerIdentity&Version=2011-06-15"
		contentType = "application/x-www-form-urlencoded"
	)
	now := keyValidationNow()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\nx-amz-date:%s\n", contentType, host, amzDate)
	signedHeaders := "content-type;host;x-amz-date"
	canonicalRequest := fmt.Sprintf("POST\n/\n\n%s\n%s\n%s", canonicalHeaders, signedHeaders, sha256Hex(payload))
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, serviceName)
	stringToSign := fmt.Sprintf("AWS4-HMAC-SHA256\n%s\n%s\n%s", amzDate, credentialScope, sha256Hex(canonicalRequest))

	kDate := hmacSHA256([]byte("AWS4"+secretAccessKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, serviceName)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+host+"/", strings.NewReader(payload))
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "aws"}, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKeyID, credentialScope, signedHeaders, signature))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GShark-key-validator")

	resp, err := keyValidationClient.Do(req)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "aws"}, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "aws"}, readErr
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		detail := "aws:valid"
		if arn := awsARNExtractRe.FindString(string(body)); arn != "" {
			detail = "aws:" + arn
		}
		return KeyValidationResult{Status: ValidationValid, Provider: "aws", Detail: detail}, nil
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		bodyStr := string(body)
		if strings.Contains(bodyStr, "InvalidClientTokenId") ||
			strings.Contains(bodyStr, "SignatureDoesNotMatch") ||
			strings.Contains(bodyStr, "UnrecognizedClientException") {
			return KeyValidationResult{Status: ValidationInvalid, Provider: "aws"}, nil
		}
	}
	return KeyValidationResult{Status: ValidationDeferred, Provider: "aws"}, fmt.Errorf("AWS STS returned HTTP %d", resp.StatusCode)
}

func validateAliyunKey(ctx context.Context, accessKeyID, accessKeySecret string) (KeyValidationResult, error) {
	nonce, err := randomHexNonce(12)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "aliyun"}, err
	}
	params := map[string]string{
		"AccessKeyId":      accessKeyID,
		"Action":           "GetCallerIdentity",
		"Format":           "JSON",
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureNonce":   nonce,
		"SignatureVersion": "1.0",
		"Timestamp":        keyValidationNow().Format("2006-01-02T15:04:05Z"),
		"Version":          "2015-04-01",
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, aliyunPercentEncode(k)+"="+aliyunPercentEncode(params[k]))
	}
	canonicalQuery := strings.Join(parts, "&")
	stringToSign := "GET&%2F&" + aliyunPercentEncode(canonicalQuery)

	mac := hmac.New(sha1.New, []byte(accessKeySecret+"&"))
	mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	endpoint := "https://sts.aliyuncs.com/?" + canonicalQuery + "&Signature=" + aliyunPercentEncode(signature)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "aliyun"}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GShark-key-validator")

	resp, err := keyValidationClient.Do(req)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "aliyun"}, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "aliyun"}, readErr
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var okResp struct {
			Arn       string `json:"Arn"`
			AccountId string `json:"AccountId"`
		}
		_ = json.Unmarshal(body, &okResp)
		detail := formatProviderIdentity("aliyun", okResp.Arn, okResp.AccountId)
		return KeyValidationResult{Status: ValidationValid, Provider: "aliyun", Detail: detail}, nil
	}
	var errResp struct {
		Code string `json:"Code"`
	}
	if json.Unmarshal(body, &errResp) == nil {
		if strings.HasPrefix(errResp.Code, "InvalidAccessKeyId") || errResp.Code == "SignatureDoesNotMatch" {
			return KeyValidationResult{Status: ValidationInvalid, Provider: "aliyun"}, nil
		}
	}
	return KeyValidationResult{Status: ValidationDeferred, Provider: "aliyun"}, fmt.Errorf("Aliyun STS returned HTTP %d", resp.StatusCode)
}

func validateTencentKey(ctx context.Context, secretID, secretKey string) (KeyValidationResult, error) {
	const (
		host        = "sts.tencentcloudapi.com"
		serviceName = "sts"
		action      = "GetCallerIdentity"
		version     = "2018-08-13"
		payload     = "{}"
		contentType = "application/json; charset=utf-8"
	)
	now := keyValidationNow()
	timestamp := strconv.FormatInt(now.Unix(), 10)
	date := now.Format("2006-01-02")

	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\n", contentType, host)
	signedHeaders := "content-type;host"
	canonicalRequest := fmt.Sprintf("POST\n/\n\n%s\n%s\n%s", canonicalHeaders, signedHeaders, sha256Hex(payload))
	credentialScope := fmt.Sprintf("%s/%s/tc3_request", date, serviceName)
	stringToSign := fmt.Sprintf("TC3-HMAC-SHA256\n%s\n%s\n%s", timestamp, credentialScope, sha256Hex(canonicalRequest))

	secretDate := hmacSHA256([]byte("TC3"+secretKey), date)
	secretService := hmacSHA256(secretDate, serviceName)
	secretSigning := hmacSHA256(secretService, "tc3_request")
	signature := hex.EncodeToString(hmacSHA256(secretSigning, stringToSign))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+host+"/", strings.NewReader(payload))
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "tencent"}, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", version)
	req.Header.Set("X-TC-Timestamp", timestamp)
	req.Header.Set("Authorization", fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		secretID, credentialScope, signedHeaders, signature))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GShark-key-validator")

	resp, err := keyValidationClient.Do(req)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "tencent"}, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "tencent"}, readErr
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var result struct {
			Response struct {
				Arn       string `json:"Arn"`
				AccountId string `json:"AccountId"`
				Error     *struct {
					Code string `json:"Code"`
				} `json:"Error"`
			} `json:"Response"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return KeyValidationResult{Status: ValidationDeferred, Provider: "tencent"}, fmt.Errorf("invalid Tencent STS response: %w", err)
		}
		if result.Response.Error != nil {
			if strings.HasPrefix(result.Response.Error.Code, "AuthFailure.") {
				return KeyValidationResult{Status: ValidationInvalid, Provider: "tencent"}, nil
			}
			return KeyValidationResult{Status: ValidationDeferred, Provider: "tencent"}, fmt.Errorf("Tencent STS returned error %q", result.Response.Error.Code)
		}
		if result.Response.Arn != "" || result.Response.AccountId != "" {
			detail := formatProviderIdentity("tencent", result.Response.Arn, result.Response.AccountId)
			return KeyValidationResult{Status: ValidationValid, Provider: "tencent", Detail: detail}, nil
		}
		return KeyValidationResult{Status: ValidationDeferred, Provider: "tencent"}, errors.New("Tencent STS returned empty identity")
	}
	return KeyValidationResult{Status: ValidationDeferred, Provider: "tencent"}, fmt.Errorf("Tencent STS returned HTTP %d", resp.StatusCode)
}

func validateCoupangKey(ctx context.Context, accessKey, secretKey string) (KeyValidationResult, error) {
	const (
		domain = "https://api-gateway.coupang.com"
		path   = "/v2/providers/affiliate_open_api/apis/openapi/products/search"
		query  = "keyword=laptop&limit=1"
	)
	signedDate := keyValidationNow().Format("060102T150405Z")
	message := signedDate + http.MethodGet + path + query
	signature := hex.EncodeToString(hmacSHA256([]byte(secretKey), message))
	authHeader := fmt.Sprintf("CEA algorithm=HmacSHA256,access-key=%s,signed-date=%s,signature=%s",
		accessKey, signedDate, signature)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, domain+path+"?"+query, nil)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "coupang"}, err
	}
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("User-Agent", "GShark-key-validator")

	resp, err := keyValidationClient.Do(req)
	if err != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "coupang"}, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return KeyValidationResult{Status: ValidationDeferred, Provider: "coupang"}, readErr
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var payload struct {
			RCode string `json:"rCode"`
			Data  struct {
				LandingURL string `json:"landingUrl"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &payload); err == nil && payload.RCode == "0" {
			detail := "coupang:valid"
			if m := coupangLptagRe.FindStringSubmatch(payload.Data.LandingURL); len(m) == 2 {
				detail = "coupang:lptag=" + m[1]
			}
			return KeyValidationResult{Status: ValidationValid, Provider: "coupang", Detail: detail}, nil
		}
		return KeyValidationResult{Status: ValidationDeferred, Provider: "coupang"}, fmt.Errorf("unexpected Coupang API response: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return KeyValidationResult{Status: ValidationInvalid, Provider: "coupang"}, nil
	}
	if resp.StatusCode == http.StatusForbidden {
		// 403 may indicate a valid Wing/Seller or IP-restricted key without
		// affiliate API permission; skip instead of falsely discarding it.
		return KeyValidationResult{Status: ValidationSkipped, Provider: "coupang"}, nil
	}
	return KeyValidationResult{Status: ValidationDeferred, Provider: "coupang"}, fmt.Errorf("Coupang API returned HTTP %d", resp.StatusCode)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func aliyunPercentEncode(s string) string {
	escaped := url.QueryEscape(s)
	escaped = strings.ReplaceAll(escaped, "+", "%20")
	escaped = strings.ReplaceAll(escaped, "*", "%2A")
	escaped = strings.ReplaceAll(escaped, "%7E", "~")
	return escaped
}

func randomHexNonce(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
