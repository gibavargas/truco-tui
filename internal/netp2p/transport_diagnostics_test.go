package netp2p

import "testing"

func TestHostConfigAutoFallbackOrder(t *testing.T) {
	withRelay := (HostConfig{
		TransportMode: TransportAuto,
		RelayURL:      "https://relay.example",
	}).normalized()
	if withRelay.TransportMode != TransportRelayQUICV2 {
		t.Fatalf("TransportMode with relay = %q, want %q", withRelay.TransportMode, TransportRelayQUICV2)
	}

	localOnly := (HostConfig{
		TransportMode: TransportAuto,
	}).normalized()
	if localOnly.TransportMode != TransportTCPTLS {
		t.Fatalf("TransportMode without relay = %q, want %q", localOnly.TransportMode, TransportTCPTLS)
	}
}

func TestTailnetTransportRejected(t *testing.T) {
	_, _, err := NewHostSessionWithConfig("127.0.0.1:0", "Host", 2, HostConfig{
		TransportMode: TransportTailnetTSNetV1,
	})
	if err == nil {
		t.Fatal("expected NewHostSessionWithConfig to reject removed tailnet_tsnet_v1 transport")
	}
}
