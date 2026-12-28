//go:build !linux

package main

import (
	"errors"

	"github.com/mhsanaei/3x-ui/v3/internal/sub"
	"github.com/mhsanaei/3x-ui/v3/internal/web"
)

func upgradeInPlace(string, *web.Server, *sub.Server) error {
	return errors.New("in-place upgrade is only supported on Linux")
}
