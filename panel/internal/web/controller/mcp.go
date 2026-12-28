package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
)

// Handshake-era Streamable HTTP (MCP 2025-11-25 and earlier). Stateless,
// request/response JSON; no SSE stream, session state, or server-initiated calls.
// Existing API tokens are checked on every single HTTP request. This route
// explicitly does not inherit session-cookie or node-mTLS authentication.
const mcpMaxBody = 16 * 1024
const mcpProtocol = "2025-11-25"

type mcpController struct {
	settings service.SettingService
	tokens   panel.ApiTokenService
	status   func() *service.Status
	audit    func(string)
	slots    chan struct{}
}

func newMCPController(status func() *service.Status) *mcpController {
	return &mcpController{status: status, audit: func(s string) { logger.Info(s) }, slots: make(chan struct{}, 8)}
}
func (m *mcpController) registerEndpoint(g *gin.RouterGroup) {
	// POST is the only supported operation. Explicit rejection handlers maintain
	// the disabled 404 and authenticated 405 contract for GET/DELETE and other
	// verbs instead of treating an unsupported method as a SPA or route miss.
	g.Any("/panel/api/mcp", m.serve)
}
func (m *mcpController) registerSettings(api *gin.RouterGroup) {
	api.GET("/setting/mcp", func(c *gin.Context) {
		enabled, err := m.settings.MCPEnabled()
		if err != nil {
			c.JSON(500, gin.H{"success": false, "msg": "MCP settings unavailable"})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(200, gin.H{"success": true, "obj": gin.H{"enabled": enabled}})
	})
	api.POST("/setting/mcp", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		dec := json.NewDecoder(c.Request.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || req.Enabled == nil || dec.Decode(new(any)) != io.EOF {
			c.JSON(400, gin.H{"success": false, "msg": "Invalid MCP setting"})
			return
		}
		if err := m.settings.SetMCPEnabled(*req.Enabled); err != nil {
			c.JSON(500, gin.H{"success": false, "msg": "MCP settings unavailable"})
			return
		}
		m.audit(fmt.Sprintf("MCP setting changed: enabled=%t", *req.Enabled))
		c.JSON(200, gin.H{"success": true, "obj": gin.H{"enabled": *req.Enabled}})
	})
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func rpcError(c *gin.Context, status int, id json.RawMessage, code int, message string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	c.JSON(status, gin.H{"jsonrpc": "2.0", "id": id, "error": gin.H{"code": code, "message": message}})
}
func rpcResult(c *gin.Context, id json.RawMessage, result any) {
	c.JSON(200, gin.H{"jsonrpc": "2.0", "id": id, "result": result})
}
func mcpSupportedProtocol(v string) bool {
	return v == "2025-03-26" || v == "2025-06-18" || v == mcpProtocol
}
func mcpValidID(id json.RawMessage) bool {
	if len(id) == 0 {
		return true
	}
	var v any
	d := json.NewDecoder(strings.NewReader(string(id)))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return false
	}
	switch x := v.(type) {
	case string:
		return len(x) <= 128
	case json.Number:
		return len(x.String()) <= 64
	default:
		return false
	}
}
func mcpObject(raw json.RawMessage) bool { return len(raw) == 0 || len(raw) > 0 && raw[0] == '{' }
func mcpJSONAccept(header string) bool {
	if header == "" {
		return true
	}
	for _, part := range strings.Split(header, ",") {
		typ, p, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err == nil && p["q"] != "0" && (typ == "application/json" || typ == "application/*" || typ == "*/*") {
			return true
		}
	}
	return false
}
func (m *mcpController) serve(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	default:
		c.Status(429)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	enabled, err := m.settings.MCPEnabledContext(ctx)
	if err != nil || !enabled {
		c.Status(http.StatusNotFound)
		return
	}
	// This endpoint is for native MCP clients; browser origins (even null) are
	// deliberately unsupported. Reject any Origin rather than trusting Host.
	if _, present := c.Request.Header["Origin"]; present {
		c.Status(http.StatusForbidden)
		return
	}
	auth := c.Request.Header.Values("Authorization")
	if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") || len(auth[0]) > 512 {
		c.Header("WWW-Authenticate", "Bearer")
		c.Status(401)
		return
	}
	token, matched := m.tokens.MatchTokenContext(ctx, strings.TrimPrefix(auth[0], "Bearer "))
	if !matched {
		c.Header("WWW-Authenticate", "Bearer")
		c.Status(401)
		return
	}
	if token.Scope != model.ApiScopeMonitor && token.Scope != model.ApiScopeAdmin {
		c.Status(403)
		return
	}
	if c.Request.Method != http.MethodPost {
		c.Header("Allow", "POST")
		c.Status(405)
		return
	}
	typ, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || typ != "application/json" {
		c.Status(415)
		return
	}
	if !mcpJSONAccept(c.GetHeader("Accept")) {
		c.Status(406)
		return
	}
	if v := c.GetHeader("MCP-Protocol-Version"); v != "" && !mcpSupportedProtocol(v) {
		rpcError(c, 400, nil, -32600, "Unsupported protocol version")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, mcpMaxBody)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			c.Status(413)
		} else {
			rpcError(c, 400, nil, -32700, "Parse error")
		}
		return
	}
	var req mcpRequest
	if !json.Valid(body) {
		rpcError(c, 400, nil, -32700, "Parse error")
		return
	}
	if json.Unmarshal(body, &req) != nil || req.JSONRPC != "2.0" || len(req.Method) == 0 || len(req.Method) > 80 || !mcpValidID(req.ID) || !mcpObject(req.Params) {
		rpcError(c, 400, nil, -32600, "Invalid Request")
		return
	}
	// Notifications have no result, and cannot execute any tool.
	if len(req.ID) == 0 {
		c.Status(202)
		return
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
			Capabilities map[string]any `json:"capabilities"`
		}
		if json.Unmarshal(req.Params, &params) != nil || params.ProtocolVersion == "" || params.ClientInfo.Name == "" || params.ClientInfo.Version == "" || params.Capabilities == nil {
			rpcError(c, 200, req.ID, -32602, "Invalid initialize parameters")
			return
		}
		version := params.ProtocolVersion
		if !mcpSupportedProtocol(version) {
			version = mcpProtocol
		}
		rpcResult(c, req.ID, gin.H{"protocolVersion": version, "serverInfo": gin.H{"name": "Life Panel", "version": config.GetPanelVersion()}, "capabilities": gin.H{"tools": gin.H{"listChanged": false}}, "instructions": "Read-only diagnostics. No credentials, configurations, commands or changes."})
	case "ping":
		rpcResult(c, req.ID, gin.H{})
	case "tools/list":
		tools := []mcpTool{}
		for _, tool := range mcpTools() {
			if tool.allowed(token.Scope) {
				tools = append(tools, tool)
			}
		}
		rpcResult(c, req.ID, gin.H{"tools": tools})
	case "tools/call":
		var params struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
			Meta      json.RawMessage            `json:"_meta,omitempty"`
		}
		d := json.NewDecoder(strings.NewReader(string(req.Params)))
		d.DisallowUnknownFields()
		if d.Decode(&params) != nil || len(params.Arguments) != 0 || params.Name == "" {
			rpcError(c, 200, req.ID, -32602, "Invalid tool arguments")
			return
		}
		var selected *mcpTool
		for _, tool := range mcpTools() {
			if tool.Name == params.Name {
				selected = &tool
				break
			}
		}
		if selected == nil {
			m.audit(fmt.Sprintf("MCP tool denied: token_id=%d unknown_tool", token.Id))
			rpcError(c, 200, req.ID, -32602, "Unknown tool")
			return
		}
		if !selected.allowed(token.Scope) {
			m.audit(fmt.Sprintf("MCP tool denied: token_id=%d tool=%s", token.Id, selected.Name))
			rpcError(c, 200, req.ID, -32602, "Tool unavailable for token scope")
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		result, err := m.runTool(ctx, selected.Name)
		if err != nil {
			m.audit(fmt.Sprintf("MCP tool failed: token_id=%d tool=%s", token.Id, selected.Name))
			rpcResult(c, req.ID, gin.H{"isError": true, "content": []gin.H{{"type": "text", "text": "Diagnostic data unavailable"}}})
			return
		}
		data, err := json.Marshal(result)
		if err != nil || len(data) > mcpMaxBody {
			rpcError(c, 200, req.ID, -32603, "Diagnostic data unavailable")
			return
		}
		m.audit(fmt.Sprintf("MCP tool read: token_id=%d tool=%s", token.Id, selected.Name))
		rpcResult(c, req.ID, gin.H{"content": []gin.H{{"type": "text", "text": string(data)}}, "isError": false})
	default:
		rpcError(c, 200, req.ID, -32601, "Method not found")
	}
}

type mcpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema gin.H  `json:"inputSchema"`
	Annotations gin.H  `json:"annotations"`
	AdminOnly   bool   `json:"-"`
}

func (t mcpTool) allowed(scope string) bool {
	return scope == model.ApiScopeAdmin || scope == model.ApiScopeMonitor && !t.AdminOnly
}
func mcpTools() []mcpTool {
	makeTool := func(name, desc string, admin bool) mcpTool {
		return mcpTool{name, desc, gin.H{"type": "object", "properties": gin.H{}, "additionalProperties": false}, gin.H{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}, admin}
	}
	return []mcpTool{
		makeTool("panel_status", "Cached panel and Xray health, resource usage and uptime; no addresses or logs.", false),
		makeTool("node_status", "Counts of registered direct nodes by health; no node identities, endpoints or credentials.", false),
		makeTool("incident_summary", "Current diagnostic incident counters from cached panel and registered-node health; not historical logs.", false),
		makeTool("client_traffic_summary", "Local database aggregate client counts and stored upload/download bytes; no client names, identifiers or credentials.", true),
	}
}
func (m *mcpController) runTool(ctx context.Context, name string) (any, error) {
	db := database.GetDB().WithContext(ctx)
	switch name {
	case "panel_status":
		s := m.status()
		if s == nil {
			return gin.H{"available": false}, nil
		}
		return gin.H{"available": true, "observedAt": s.T.Unix(), "panelVersion": s.PanelVersion, "xrayVersion": s.Xray.Version, "xrayState": s.Xray.State, "cpuPercent": s.Cpu, "memoryUsedBytes": s.Mem.Current, "memoryTotalBytes": s.Mem.Total, "diskUsedBytes": s.Disk.Current, "diskTotalBytes": s.Disk.Total, "uptimeSeconds": s.Uptime}, nil
	case "node_status", "incident_summary":
		var counts struct{ Total, Online, Offline, Unknown, Disabled, XrayUnhealthy, ConfigDirty int64 }
		err := db.Model(&model.Node{}).Select(`COUNT(*) AS total,
   COALESCE(SUM(CASE WHEN enable = TRUE AND status = 'online' THEN 1 ELSE 0 END),0) AS online,
   COALESCE(SUM(CASE WHEN enable = TRUE AND status = 'offline' THEN 1 ELSE 0 END),0) AS offline,
   COALESCE(SUM(CASE WHEN enable = TRUE AND (status IS NULL OR status NOT IN ('online','offline')) THEN 1 ELSE 0 END),0) AS unknown,
   COALESCE(SUM(CASE WHEN enable = FALSE THEN 1 ELSE 0 END),0) AS disabled,
   COALESCE(SUM(CASE WHEN enable = TRUE AND status = 'online' AND xray_state IS NOT NULL AND xray_state NOT IN ('','running') THEN 1 ELSE 0 END),0) AS xray_unhealthy,
   COALESCE(SUM(CASE WHEN enable = TRUE AND config_dirty = TRUE THEN 1 ELSE 0 END),0) AS config_dirty`).Scan(&counts).Error
		if err != nil {
			return nil, err
		}
		if name == "node_status" {
			return gin.H{"registered": counts.Total, "online": counts.Online, "offline": counts.Offline, "unknown": counts.Unknown, "disabled": counts.Disabled}, nil
		}
		s := m.status()
		state := "unknown"
		if s != nil {
			switch s.Xray.State {
			case service.Running:
				state = "healthy"
			case "":
			default:
				state = "unhealthy"
			}
		}
		return gin.H{"localXray": state, "offlineNodes": counts.Offline, "unknownNodes": counts.Unknown, "unhealthyNodeXray": counts.XrayUnhealthy, "pendingNodeConfig": counts.ConfigDirty}, nil
	case "client_traffic_summary":
		var counts struct{ Total, Enabled, Up, Down int64 }
		err := db.Table("clients AS c").Joins("LEFT JOIN client_traffics ct ON ct.email = c.email").Select(`COUNT(*) AS total, COALESCE(SUM(CASE WHEN c.enable = TRUE THEN 1 ELSE 0 END),0) AS enabled, COALESCE(SUM(ct.up),0) AS up, COALESCE(SUM(ct.down),0) AS down`).Scan(&counts).Error
		if err != nil {
			return nil, err
		}
		return gin.H{"totalClients": counts.Total, "enabledClients": counts.Enabled, "storedUploadBytes": counts.Up, "storedDownloadBytes": counts.Down}, nil
	default:
		return nil, errors.New("unsupported tool")
	}
}
