// Package trafficlog records which client opened which connection, from the
// Xray access log, into a week-long store the panel's traffic analysis reads.
package trafficlog

import (
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	NetworkTCP = 0
	NetworkUDP = 1
)

// Conn is one accepted client connection as Xray logged it.
type Conn struct {
	TS       int64
	Email    string
	Host     string
	Port     int
	Network  int
	Source   string
	Inbound  string
	Outbound string
}

const accessTimeLayout = "2006/01/02 15:04:05"

// ParseLine reads one Xray access-log line. Xray writes the time in the
// server's local zone with no offset, so loc must be the zone Xray runs in.
func ParseLine(line string, loc *time.Location) (Conn, bool) {
	var c Conn
	head, rest, ok := strings.Cut(line, " accepted ")
	if !ok {
		return c, false
	}
	headParts := strings.Fields(head)
	if len(headParts) != 4 || headParts[2] != "from" {
		return c, false
	}
	stamp, _, _ := strings.Cut(headParts[1], ".")
	at, err := time.ParseInLocation(accessTimeLayout, headParts[0]+" "+stamp, loc)
	if err != nil {
		return c, false
	}
	c.TS = at.Unix()
	c.Source = sourceHost(headParts[3])

	target, detour, ok := strings.Cut(rest, " [")
	if !ok {
		return c, false
	}
	detour, tail, ok := strings.Cut(detour, "]")
	if !ok {
		return c, false
	}
	email, ok := strings.CutPrefix(strings.TrimSpace(tail), "email: ")
	if !ok || email == "" {
		return c, false
	}
	c.Email = email

	in, out, ok := strings.Cut(detour, " >> ")
	if !ok {
		in, out, ok = strings.Cut(detour, " -> ")
	}
	if !ok {
		return c, false
	}
	c.Inbound, c.Outbound = in, out

	switch {
	case strings.HasPrefix(target, "udp:"):
		c.Network, target = NetworkUDP, target[4:]
	case strings.HasPrefix(target, "tcp:"):
		target = target[4:]
	}
	host, port, err := net.SplitHostPort(strings.TrimLeft(target, "/"))
	if err != nil || host == "" {
		return c, false
	}
	c.Port, err = strconv.Atoi(port)
	if err != nil {
		return c, false
	}
	c.Host = strings.ToLower(host)
	return c, true
}

func sourceHost(from string) string {
	from = strings.TrimPrefix(strings.TrimPrefix(from, "tcp:"), "udp:")
	if host, _, err := net.SplitHostPort(from); err == nil {
		return host
	}
	return from
}
