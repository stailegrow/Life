package xray

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// HandoverEnv carries a running core across a panel exec as "pid:logfd".
const HandoverEnv = "XUI_XRAY_HANDOVER"

// ErrHandoverUnsupported reports a platform where the panel cannot exec in place.
var ErrHandoverUnsupported = errors.New("xray handover is not supported on this platform")

// Handover is a core the previous panel image left running for this one.
type Handover struct {
	Pid   int
	LogFD int
}

func (h Handover) Env() string { return fmt.Sprintf("%s=%d:%d", HandoverEnv, h.Pid, h.LogFD) }

// TakeHandover reads the handover once and drops it from the environment,
// so cores and tools this image starts never inherit a stale one.
func TakeHandover() (Handover, bool) {
	v, ok := os.LookupEnv(HandoverEnv)
	if !ok {
		return Handover{}, false
	}
	_ = os.Unsetenv(HandoverEnv)
	pid, fd, found := strings.Cut(v, ":")
	h := Handover{}
	var err1, err2 error
	h.Pid, err1 = strconv.Atoi(pid)
	h.LogFD, err2 = strconv.Atoi(fd)
	if !found || err1 != nil || err2 != nil || h.Pid <= 0 || h.LogFD < 0 {
		return Handover{}, false
	}
	return h, true
}

// ConfigFileMatches reports whether the main config file holds exactly what
// starting a core with c would write, i.e. a handed-over core already runs c.
func ConfigFileMatches(c *Config) bool {
	want, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return false
	}
	got, err := os.ReadFile(GetConfigPath())
	return err == nil && bytes.Equal(got, want)
}

// ReadConfigFile loads the config a handed-over core was started with.
func ReadConfigFile() (*Config, error) {
	data, err := os.ReadFile(GetConfigPath())
	if err != nil {
		return nil, err
	}
	c := &Config{}
	return c, json.Unmarshal(data, c)
}
