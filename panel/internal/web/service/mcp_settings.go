package service

import (
	"context"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"sync"
)

// MCP is an independent opt-in, not part of bulk settings or token creation.
// A missing setting (including after a settings reset) is always disabled.
const mcpEnabledKey = "mcpEnabled"

var mcpSettingMu sync.Mutex

func (s *SettingService) MCPEnabled() (bool, error) {
	return s.MCPEnabledContext(context.Background())
}

func (s *SettingService) MCPEnabledContext(ctx context.Context) (bool, error) {
	var row model.Setting
	err := database.GetDB().WithContext(ctx).Model(&model.Setting{}).Where("key = ?", mcpEnabledKey).First(&row).Error
	if database.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return row.Value == "true", nil
}

func (s *SettingService) SetMCPEnabled(enabled bool) error {
	mcpSettingMu.Lock()
	defer mcpSettingMu.Unlock()
	return s.setBool(mcpEnabledKey, enabled)
}
