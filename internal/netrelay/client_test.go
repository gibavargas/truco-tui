package netrelay

import (
	"crypto/tls"
	"testing"
)

func TestRelayTLSConfigEnforcesPQHybridKeyExchange(t *testing.T) {
	cfg := relayTLSConfig(ClientSecurity{ServerName: "relay.example.com"})
	if cfg.MinVersion != tls.VersionTLS13 {
		t.Fatalf("MinVersion = %v, want TLS 1.3", cfg.MinVersion)
	}
	if len(cfg.CurvePreferences) != 1 || cfg.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("CurvePreferences = %v, want [X25519MLKEM768]", cfg.CurvePreferences)
	}
	if len(cfg.NextProtos) != 1 || cfg.NextProtos[0] != TunnelProto {
		t.Fatalf("NextProtos = %v, want [%s]", cfg.NextProtos, TunnelProto)
	}
}
