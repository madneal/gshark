package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/model/request"
)

const (
	githubUserAPIURL       = "https://api.github.com/user"
	githubUserFetchTimeout = 5 * time.Second
)

var githubUserHTTPClient = &http.Client{
	Timeout: githubUserFetchTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func fetchGitHubUsername(ctx context.Context, tokenStr string) string {
	tokenStr = strings.TrimSpace(tokenStr)
	if tokenStr == "" {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, githubUserFetchTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubUserAPIURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+tokenStr)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GShark")

	resp, err := githubUserHTTPClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	var user struct {
		Login string `json:"login"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&user); err != nil {
		return ""
	}
	return strings.TrimSpace(user.Login)
}

func resolveTokenUsername(token *model.Token) {
	if strings.EqualFold(token.Type, "github") && strings.TrimSpace(token.Content) != "" {
		token.Username = fetchGitHubUsername(context.Background(), token.Content)
		return
	}
	token.Username = ""
}

func CreateToken(token model.Token) (err error) {
	resolveTokenUsername(&token)
	return Create(&token)
}

func DeleteToken(token model.Token) (err error) {
	return Delete(&token)
}

func DeleteTokenByIds(ids request.IdsReq) (err error) {
	return DeleteByIds[model.Token](ids)
}

func UpdateToken(token model.Token) (err error) {
	resolveTokenUsername(&token)
	return Update(&token)
}

func GetToken(id uint) (err error, token model.Token) {
	token, err = GetByID[model.Token](id)
	return
}

func ListTokenByType(tokenType string) (err error, tokens []model.Token) {
	err = global.GVA_DB.Where("type = ?", tokenType).Order("id desc").
		Find(&tokens).Error
	return err, tokens
}

func GetTokenInfoList(info request.TokenSearch) (err error, list interface{}, total int64) {
	db := global.GVA_DB.Model(&model.Token{})
	var tokens []model.Token
	total, err = Paginate(db, info.Page, info.PageSize, &tokens, "")
	return err, tokens, total
}
