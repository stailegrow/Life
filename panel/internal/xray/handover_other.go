//go:build !linux

package xray

func (p *Process) Detach() (Handover, error) { return Handover{}, ErrHandoverUnsupported }

func Adopt(*Config, Handover) (*Process, error) { return nil, ErrHandoverUnsupported }
