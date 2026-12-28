package controller

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// TrafficController serves the traffic analysis page: who connected where.
type TrafficController struct {
	svc service.TrafficLogService
}

type trafficBlocklistRequest struct {
	Patterns []string `json:"patterns"`
}

func NewTrafficController(g *gin.RouterGroup) *TrafficController {
	a := &TrafficController{}
	g.GET("/status", a.status)
	g.GET("/clients", a.clients)
	g.GET("/blocklist", a.blocklist)
	g.GET("/export", a.export)
	g.GET("/servers", a.servers)
	g.GET("/pull", a.pull)
	g.POST("/summary", a.summary)
	g.POST("/connections", a.connections)
	g.POST("/sessions", a.sessions)
	g.POST("/presence", a.presence)
	g.POST("/presence-stats", a.presenceStats)
	g.POST("/sources", a.sources)
	g.POST("/reach", a.reach)
	g.POST("/blocklist", a.setBlocklist)
	return a
}

func (a *TrafficController) status(c *gin.Context) {
	st, err := a.svc.Status(c.Request.Context())
	jsonObj(c, st, err)
}

func (a *TrafficController) clients(c *gin.Context) {
	clients, err := a.svc.Clients(c.Request.Context())
	jsonObj(c, clients, err)
}

func (a *TrafficController) servers(c *gin.Context) {
	servers, err := a.svc.Servers(c.Request.Context())
	jsonObj(c, servers, err)
}

// pull hands the master this node's own connections after a row id.
func (a *TrafficController) pull(c *gin.Context) {
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	limit, _ := strconv.Atoi(c.Query("limit"))
	page, err := a.svc.Pull(c.Request.Context(), after, limit)
	jsonObj(c, page, err)
}

func (a *TrafficController) blocklist(c *gin.Context) {
	patterns, err := a.svc.Blocklist()
	jsonObj(c, patterns, err)
}

func (a *TrafficController) setBlocklist(c *gin.Context) {
	var req trafficBlocklistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.blocklistSaveError"), err)
		return
	}
	patterns, err := a.svc.SetBlocklist(c.Request.Context(), req.Patterns)
	jsonObj(c, patterns, err)
}

func (a *TrafficController) summary(c *gin.Context) {
	var f trafficlog.TrafficFilter
	if err := c.ShouldBindJSON(&f); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.loadError"), err)
		return
	}
	sum, err := a.svc.Summary(c.Request.Context(), f)
	jsonObj(c, sum, err)
}

func (a *TrafficController) connections(c *gin.Context) {
	var req service.TrafficLogPageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.loadError"), err)
		return
	}
	page, err := a.svc.Connections(c.Request.Context(), req)
	jsonObj(c, page, err)
}

func (a *TrafficController) export(c *gin.Context) {
	f := trafficlog.TrafficFilter{
		Email: c.Query("email"), Host: c.Query("host"), Server: c.Query("server"), FlaggedOnly: c.Query("flaggedOnly") == "true",
		Category: c.Query("category"),
	}
	f.From, _ = strconv.ParseInt(c.Query("from"), 10, 64)
	f.To, _ = strconv.ParseInt(c.Query("to"), 10, 64)

	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=traffic-"+time.Now().Format("20060102-1504")+".csv")
	c.Status(http.StatusOK)
	// Excel decodes a BOM-less CSV in the system code page and garbles Cyrillic.
	_, _ = c.Writer.WriteString("\ufeff")
	if err := a.svc.Export(c.Request.Context(), c.Writer, f); err != nil {
		_ = c.Error(err)
	}
}

func (a *TrafficController) sessions(c *gin.Context) {
	var req service.TrafficLogPageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.loadError"), err)
		return
	}
	page, err := a.svc.Sessions(c.Request.Context(), req)
	jsonObj(c, page, err)
}

func (a *TrafficController) presenceStats(c *gin.Context) {
	var f trafficlog.TrafficFilter
	if err := c.ShouldBindJSON(&f); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.loadError"), err)
		return
	}
	st, err := a.svc.PresenceStats(c.Request.Context(), f)
	jsonObj(c, st, err)
}

func (a *TrafficController) sources(c *gin.Context) {
	var f trafficlog.TrafficFilter
	if err := c.ShouldBindJSON(&f); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.loadError"), err)
		return
	}
	report, err := a.svc.Sources(c.Request.Context(), f)
	jsonObj(c, report, err)
}

func (a *TrafficController) reach(c *gin.Context) {
	var f trafficlog.TrafficFilter
	if err := c.ShouldBindJSON(&f); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.loadError"), err)
		return
	}
	report, err := a.svc.Reachability(c.Request.Context(), f)
	jsonObj(c, report, err)
}

func (a *TrafficController) presence(c *gin.Context) {
	var f trafficlog.TrafficFilter
	if err := c.ShouldBindJSON(&f); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.traffic.loadError"), err)
		return
	}
	rows, err := a.svc.Presence(c.Request.Context(), f)
	jsonObj(c, rows, err)
}
