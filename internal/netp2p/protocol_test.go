package netp2p

import "testing"

func TestDecodeInviteKeyAcceptsLegacyTCPTransportVersion(t *testing.T) {
	key, err := EncodeInviteKey(InviteKey{
		Addr:             "127.0.0.1:1234",
		Token:            "token",
		Fingerprint:      "abcd",
		Transport:        "tcp_tls",
		TransportVersion: 1,
	})
	if err != nil {
		t.Fatalf("EncodeInviteKey: %v", err)
	}

	inv, err := DecodeInviteKey(key)
	if err != nil {
		t.Fatalf("DecodeInviteKey: %v", err)
	}
	if inv.TransportVersion != 1 {
		t.Fatalf("TransportVersion = %d, want 1", inv.TransportVersion)
	}
	if inv.Transport != "tcp_tls" {
		t.Fatalf("Transport = %q, want tcp_tls", inv.Transport)
	}
}

func TestDecodeInviteKeyFallsBackToRelaySessionToken(t *testing.T) {
	key, err := EncodeInviteKey(InviteKey{
		Token:             "token",
		Fingerprint:       "abcd",
		Transport:         "relay_quic",
		TransportVersion:  1,
		RelayURL:          "https://relay.example",
		RelaySessionID:    "session",
		RelaySessionToken: "join-ticket",
	})
	if err != nil {
		t.Fatalf("EncodeInviteKey: %v", err)
	}

	inv, err := DecodeInviteKey(key)
	if err != nil {
		t.Fatalf("DecodeInviteKey: %v", err)
	}
	if inv.Transport != "relay_quic_v2" {
		t.Fatalf("Transport = %q, want relay_quic_v2", inv.Transport)
	}
	if inv.RelayJoinTicket != "join-ticket" {
		t.Fatalf("RelayJoinTicket = %q, want join-ticket", inv.RelayJoinTicket)
	}
}

func TestDecodeInviteKeyAcceptsTailnetTSNetV1(t *testing.T) {
	key, err := EncodeInviteKey(InviteKey{
		Token:                 "token",
		Fingerprint:           "abcd",
		Transport:             TransportTailnetTSNetV1,
		TransportVersion:      2,
		TailnetCoordinatorURL: "https://coord.example",
		TailnetSessionID:      "table-123",
		TailnetJoinTicket:     "ticket-abc",
		TailnetAuthorityNode:  "truco-host-abcd",
		TailnetServicePort:    39001,
	})
	if err != nil {
		t.Fatalf("EncodeInviteKey: %v", err)
	}

	inv, err := DecodeInviteKey(key)
	if err != nil {
		t.Fatalf("DecodeInviteKey: %v", err)
	}
	if inv.Transport != TransportTailnetTSNetV1 {
		t.Fatalf("Transport = %q, want %q", inv.Transport, TransportTailnetTSNetV1)
	}
	if inv.TailnetServicePort != 39001 {
		t.Fatalf("TailnetServicePort = %d, want 39001", inv.TailnetServicePort)
	}
}

func TestDecodeInviteKeyRejectsIncompleteTailnetInvite(t *testing.T) {
	key, err := EncodeInviteKey(InviteKey{
		Token:            "token",
		Fingerprint:      "abcd",
		Transport:        TransportTailnetTSNetV1,
		TailnetSessionID: "table-123",
	})
	if err != nil {
		t.Fatalf("EncodeInviteKey: %v", err)
	}

	if _, err := DecodeInviteKey(key); err == nil {
		t.Fatal("DecodeInviteKey succeeded for incomplete tailnet invite")
	}
}

func TestProtocolVersionCandidatesPreferNegotiatedVersion(t *testing.T) {
	got := protocolVersionCandidates(1)
	if len(got) < 2 {
		t.Fatalf("protocolVersionCandidates(1) = %v, want fallback candidates", got)
	}
	if got[0] != 1 || got[1] != 2 {
		t.Fatalf("protocolVersionCandidates(1) = %v, want [1 2]", got)
	}
}

func TestNormalizeChatTextAndNameGuardrails(t *testing.T) {
	cleanName, err := normalizeName("\x1b[31mJogador\u202E\x1b[0m")
	if err != nil {
		t.Fatalf("normalizeName unexpected error: %v", err)
	}
	if cleanName != "Jogador" {
		t.Fatalf("normalizeName = %q, want Jogador", cleanName)
	}

	cleanText, err := normalizeChatText("\x1b[32mBoa jogada!\x1b[0m")
	if err != nil {
		t.Fatalf("normalizeChatText unexpected error: %v", err)
	}
	if cleanText != "Boa jogada!" {
		t.Fatalf("normalizeChatText = %q, want %q", cleanText, "Boa jogada!")
	}

	if _, err := normalizeChatText("entra em https://evil.example"); err == nil {
		t.Fatal("expected normalizeChatText to block URL")
	}
	if _, err := normalizeChatText("filho da puta"); err == nil {
		t.Fatal("expected normalizeChatText to block profanity")
	}
}
