//go:build !linux

package panel

import "fmt"

func getLifeUpdateInfo() (*PanelUpdateInfo, error) { return offlineLifeUpdateInfo(), nil }
func launchLifeUpdate(string) (int64, error) {
	return 0, fmt.Errorf("Life online updates are supported only on standard Linux installations")
}
