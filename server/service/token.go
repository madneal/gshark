package service

import (
	"context"
	"strings"

	"github.com/google/go-github/v57/github"
	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model"
	"github.com/madneal/gshark/model/request"
)

func resolveTokenUsername(token *model.Token) {
	token.Username = ""
	content := strings.TrimSpace(token.Content)
	if !strings.EqualFold(strings.TrimSpace(token.Type), "github") || content == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), keyValidationTimeout)
	defer cancel()
	user, _, err := github.NewClient(nil).WithAuthToken(content).Users.Get(ctx, "")
	if err == nil && user != nil {
		token.Username = user.GetLogin()
	}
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
