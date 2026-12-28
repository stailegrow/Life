package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func (a *NodeController) sharedRouting(c *gin.Context) {
	plan, err := a.nodeService.SharedRoutingPlan()
	jsonObj(c, plan, err)
}
func (a *NodeController) saveSharedRouting(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	var plan service.SharedRoutingPlan
	if err := c.ShouldBindJSON(&plan); err != nil {
		jsonObj(c, nil, err)
		return
	}
	jsonObj(c, nil, a.nodeService.SaveSharedRouting(plan))
}
func (a *NodeController) applySharedRouting(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	var push runtime.SharedRoutingPush
	if err := c.ShouldBindJSON(&push); err != nil {
		jsonObj(c, nil, err)
		return
	}
	result, err := a.nodeService.ApplySharedRouting(push)
	jsonObj(c, result, err)
}
