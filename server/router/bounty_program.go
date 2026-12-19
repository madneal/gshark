package router

import (
	"github.com/gin-gonic/gin"
	"github.com/madneal/gshark/api"
)

func InitBountyProgramRouter(router *gin.RouterGroup) {
	bountyRouter := router.Group("bounty")
	{
		bountyRouter.GET("discover", api.DiscoverBountyPrograms)
		bountyRouter.POST("extractTargets", api.ExtractBountyTargets)
		bountyRouter.GET("getProgramList", api.GetBountyProgramList)
		bountyRouter.POST("createProgram", api.CreateBountyProgram)
		bountyRouter.PUT("updateProgram", api.UpdateBountyProgram)
		bountyRouter.POST("syncProgram", api.SyncBountyProgram)
		bountyRouter.POST("switchProgramStatus", api.SwitchBountyProgramStatus)
		bountyRouter.DELETE("deleteProgram", api.DeleteBountyProgram)
	}
}
