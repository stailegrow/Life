package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

func (a *NodeController) snapshot(c *gin.Context) {
	svc := service.InboundService{}
	user := session.GetLoginUser(c)
	if user == nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	inbounds, err := svc.GetInbounds(user.Id)
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	if inbounds == nil {
		inbounds = []*model.Inbound{}
	}
	last, err := svc.GetClientsLastOnline()
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	if last == nil {
		last = map[string]int64{}
	}
	snap := runtime.TrafficSnapshot{Inbounds: inbounds, LastOnlineMap: last, OnlineTree: svc.GetOnlineClientsByGuid(), ActiveInboundTree: svc.GetActiveInboundsByGuid()}
	if len(snap.OnlineTree) == 0 {
		snap.OnlineEmails = svc.GetOnlineClients()
	}
	batch, err := runtime.SnapshotBatch(&snap, c.Query("revision"), c.Request.URL.Query())
	if err != nil {
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return
	}
	jsonObj(c, batch, nil)
}
