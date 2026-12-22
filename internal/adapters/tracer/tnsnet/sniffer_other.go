//go:build !windows

package tnsnet

import (
	"fmt"

	"opstool/internal/adapters/tracer"
)

type sniffStats struct {
	sockets, serverPort               int64
	ipPkts, tcpSegments, portSegments int64
	reasmBytes, captured              int64
}

type sniffer struct{}

func startSniffer(cfg Config, emit func(ev tracer.TraceEvent), onEncrypt func()) (*sniffer, error) {
	return nil, fmt.Errorf("网络嗅探仅支持 Windows")
}

func (s *sniffer) stop()                {}
func (s *sniffer) snapshot() sniffStats { return sniffStats{} }
