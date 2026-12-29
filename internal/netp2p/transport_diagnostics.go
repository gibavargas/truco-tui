package netp2p

import (
	"errors"
	"strings"
)

var errTailnetRemoved = errors.New("transporte tailnet_tsnet_v1 foi removido; use tcp_tls, relay_quic_v2 ou código de sala")

type TransportDiagnostics struct {
	RequestedTransport string
	SelectedTransport  string
	DirectPathKnown    bool
	DirectPath         bool
	RelayFallback      bool
	CoordinatorStatus  string
	CoordinatorURL     string
	TailnetNode        string
	TailnetAuthority   string
	TailnetServicePort int
	FallbackReason     string
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
