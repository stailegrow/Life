//go:build linux

package xray

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Detach stops reading the core's log pipe and returns what the next panel
// image needs to keep supervising the core; the pipe stays open across exec.
func (p *Process) Detach() (Handover, error) {
	p.mu.RLock()
	cmd, r, done := p.cmd, p.logPipe, p.logsDone
	p.mu.RUnlock()
	if !p.IsRunning() || r == nil {
		return Handover{}, ErrXrayNotRunning
	}
	p.intentionalStop.Store(true)
	if err := r.SetReadDeadline(time.Now()); err != nil {
		return Handover{}, err
	}
	<-done
	fd, err := syscall.Dup(int(r.Fd()))
	if err != nil {
		return Handover{}, err
	}
	return Handover{Pid: cmd.Process.Pid, LogFD: fd}, nil
}

func parentOf(pid int) (int, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, err
	}
	// The command name may hold spaces, so fields start after its closing paren.
	_, rest, ok := strings.Cut(string(data), ") ")
	fields := strings.Fields(rest)
	if !ok || len(fields) < 2 {
		return 0, fmt.Errorf("unreadable /proc/%d/stat", pid)
	}
	return strconv.Atoi(fields[1])
}

// Adopt resumes supervision of a core the previous image of this panel
// started; after exec the core is still this process's child.
func Adopt(config *Config, h Handover) (*Process, error) {
	syscall.CloseOnExec(h.LogFD)
	ppid, err := parentOf(h.Pid)
	if err == nil && ppid != os.Getpid() {
		err = fmt.Errorf("its parent is %d", ppid)
	}
	if err != nil {
		_ = syscall.Close(h.LogFD)
		return nil, fmt.Errorf("handed-over core %d is not a child of this panel: %w", h.Pid, err)
	}
	// Nonblocking before NewFile, so reads go through the poller and can be cut by a deadline.
	if err := syscall.SetNonblock(h.LogFD, true); err != nil {
		_ = syscall.Close(h.LogFD)
		return nil, err
	}
	logs := os.NewFile(uintptr(h.LogFD), "xray-log")
	proc, err := os.FindProcess(h.Pid)
	if err != nil {
		_ = logs.Close()
		return nil, err
	}
	p := &Process{newProcess(config)}
	p.mu.Lock()
	p.cmd = &exec.Cmd{Process: proc}
	p.done = make(chan struct{})
	done := p.done
	p.mu.Unlock()
	p.readLogs(logs)
	go p.waitForCommand(p.cmd, done)
	if config != nil {
		p.refreshVersion()
		p.refreshAPIPort()
	}
	return p, nil
}
