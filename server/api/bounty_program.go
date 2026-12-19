package api

import (
	"github.com/gin-gonic/gin"
	"github.com/madneal/gshark/global"
	"github.com/madneal/gshark/model/request"
	"github.com/madneal/gshark/model/response"
	"github.com/madneal/gshark/service"
	"go.uber.org/zap"
)

func DiscoverBountyPrograms(c *gin.Context) {
	var req request.BountyDiscoverReq
	if !bindQuery(c, &req) {
		return
	}
	list, total, h1Configured, err := service.DiscoverBountyPrograms(c.Request.Context(), req)
	if err != nil {
		global.GVA_LOG.Error("发现众测项目失败", zap.Error(err))
		response.FailWithDetailed(gin.H{
			"h1Configured": h1Configured,
		}, err.Error(), c)
		return
	}
	page := req.Page
	if page < 1 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	response.OkWithDetailed(gin.H{
		"list":         list,
		"total":        total,
		"page":         page,
		"pageSize":     pageSize,
		"h1Configured": h1Configured,
	}, "获取成功", c)
}

func ExtractBountyTargets(c *gin.Context) {
	var req request.ExtractTargetsReq
	if !bindJSON(c, &req) {
		return
	}
	targets := service.ExtractScopeTargetsFromText(req.Text)
	response.OkWithDetailed(gin.H{
		"targets": targets,
		"count":   len(targets),
	}, "提取成功", c)
}

func GetBountyProgramList(c *gin.Context) {
	var pageInfo request.BountyProgramSearch
	if !bindQuery(c, &pageInfo) {
		return
	}
	err, list, total := service.GetBountyProgramList(pageInfo)
	respondPage(c, err, list, total, pageInfo.Page, pageInfo.PageSize)
}

func CreateBountyProgram(c *gin.Context) {
	var req request.CreateBountyProgramReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := service.CreateOrImportBountyProgram(c.Request.Context(), req)
	if err != nil {
		global.GVA_LOG.Error("导入众测项目失败", zap.Error(err))
		response.FailWithMessage(err.Error(), c)
		return
	}
	response.OkWithDetailed(result, "导入并同步成功", c)
}

func UpdateBountyProgram(c *gin.Context) {
	var req request.UpdateBountyProgramReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := service.UpdateBountyProgram(req)
	if err != nil {
		global.GVA_LOG.Error("更新众测项目失败", zap.Error(err))
		response.FailWithMessage(err.Error(), c)
		return
	}
	response.OkWithDetailed(result, "更新成功", c)
}

func SyncBountyProgram(c *gin.Context) {
	var req request.SyncBountyProgramReq
	if !bindJSON(c, &req) {
		return
	}
	result, err := service.SyncBountyProgram(c.Request.Context(), req)
	if err != nil {
		global.GVA_LOG.Error("同步众测项目规则失败", zap.Error(err))
		response.FailWithMessage(err.Error(), c)
		return
	}
	response.OkWithDetailed(result, "同步成功", c)
}

func SwitchBountyProgramStatus(c *gin.Context) {
	var req request.SwitchBountyStatusReq
	if !bindJSON(c, &req) {
		return
	}
	respondMutation(c, service.SwitchBountyProgramStatus(req), "切换众测项目状态失败", "切换状态失败", "切换成功")
}

func DeleteBountyProgram(c *gin.Context) {
	var req request.DeleteBountyProgramReq
	if !bindJSON(c, &req) {
		return
	}
	respondMutation(c, service.DeleteBountyProgram(req), "删除众测项目失败", "删除失败", "删除成功")
}
