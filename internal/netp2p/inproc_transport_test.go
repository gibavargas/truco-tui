package netp2p

import (
	"testing"
	"time"
)

func TestInProcTransportJoinChatAndCleanup(t *testing.T) {
	host, key, err := NewHostSessionWithConfig("", "HostInProc", 2, HostConfig{
		Variant:       "paulista",
		TransportMode: TransportInProc,
	})
	if err != nil {
		t.Fatalf("NewHostSessionWithConfig: %v", err)
	}
	inv, err := DecodeInviteKey(key)
	if err != nil {
		_ = host.Close()
		t.Fatalf("DecodeInviteKey: %v", err)
	}
	if inv.Transport != TransportInProc {
		_ = host.Close()
		t.Fatalf("transport = %q, want %q", inv.Transport, TransportInProc)
	}
	if !inProcListenerExists(inv.Addr) {
		_ = host.Close()
		t.Fatalf("expected inproc listener %q to be registered", inv.Addr)
	}

	cli, err := JoinSession(key, "GuestInProc", "auto")
	if err != nil {
		_ = host.Close()
		t.Fatalf("JoinSession: %v", err)
	}
	defer cli.Close()

	if cli.AssignedSeat() != 1 {
		_ = host.Close()
		t.Fatalf("assigned seat = %d, want 1", cli.AssignedSeat())
	}

	// Verify chat flows across the in-memory TLS 1.3 pipe.
	if err := cli.SendChat("salve!"); err != nil {
		_ = host.Close()
		t.Fatalf("SendChat: %v", err)
	}
	gotChat := false
	deadline := time.After(2 * time.Second)
	for !gotChat {
		select {
		case ev := <-host.Events():
			if ev != "" && containsSubstr(ev, "salve!") {
				gotChat = true
			}
		case <-deadline:
			_ = host.Close()
			t.Fatal("timed out waiting for chat event over inproc transport")
		}
	}

	// Closing the host must unregister the listener cleanly.
	if err := host.Close(); err != nil {
		t.Fatalf("host.Close: %v", err)
	}
	if inProcListenerExists(inv.Addr) {
		t.Fatalf("inproc listener %q leaked after host.Close()", inv.Addr)
	}
	if _, err := dialInProc(inv.Addr, 500*time.Millisecond); err == nil {
		t.Fatal("expected dialInProc after host.Close() to fail")
	}
}

func containsSubstr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexSubstr(s, sub) >= 0)
}

func indexSubstr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
