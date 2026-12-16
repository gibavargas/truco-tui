package netp2p

import (
	"crypto/tls"
	"testing"

	"truco-tui/internal/truco"
)

func TestMLKEM768HandshakeAndPQActionMAC(t *testing.T) {
	dk, ekB64, err := generateClientMLKEM768()
	if err != nil {
		t.Fatalf("generateClientMLKEM768: %v", err)
	}
	hostSecret, ctB64, err := encapsulateHostMLKEM768(ekB64)
	if err != nil {
		t.Fatalf("encapsulateHostMLKEM768: %v", err)
	}
	clientSecret, err := decapsulateClientMLKEM768(dk, ctB64)
	if err != nil {
		t.Fatalf("decapsulateClientMLKEM768: %v", err)
	}

	hostKey := derivePQActionKey(hostSecret, "room-token-1", "seat-session-1")
	clientKey := derivePQActionKey(clientSecret, "room-token-1", "seat-session-1")

	tag := computePQActionTag(clientKey, 1, 1, "play", 2, true)
	if !verifyPQActionTag(hostKey, 1, 1, "play", 2, true, tag) {
		t.Fatalf("verifyPQActionTag falhou para ação legítima")
	}
	// Adulteração de carta, faceDown, sequência ou assento deve falhar.
	if verifyPQActionTag(hostKey, 1, 1, "play", 0, true, tag) {
		t.Fatalf("verifyPQActionTag deveria rejeitar cardIndex adulterado")
	}
	if verifyPQActionTag(hostKey, 1, 1, "play", 2, false, tag) {
		t.Fatalf("verifyPQActionTag deveria rejeitar faceDown adulterado")
	}
	if verifyPQActionTag(hostKey, 1, 2, "play", 2, true, tag) {
		t.Fatalf("verifyPQActionTag deveria rejeitar seq adulterada")
	}
	if verifyPQActionTag(hostKey, 2, 1, "play", 2, true, tag) {
		t.Fatalf("verifyPQActionTag deveria rejeitar seat adulterado")
	}
}

func TestTrimSnapshotForFailoverRedactsHandsAndFaceDownCards(t *testing.T) {
	g, err := truco.NewGameWithSeed([]string{"Host", "Guest"}, []bool{false, false}, 101, 202)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	full := g.AuthoritativeSnapshot()
	full.CurrentHand.RoundCards = append(full.CurrentHand.RoundCards, truco.PlayedCard{
		PlayerID: 0,
		Card:     truco.Card{Suit: truco.Clubs, Rank: truco.R4},
		FaceDown: true,
	})

	trimmed := trimSnapshotForFailover(full)
	for i, p := range trimmed.Players {
		if len(p.Hand) != 0 {
			t.Fatalf("trimSnapshotForFailover vazou mão do jogador %d: %+v", i, p.Hand)
		}
	}
	for _, rc := range trimmed.CurrentHand.RoundCards {
		if rc.FaceDown && (rc.Card.Suit != "" || rc.Card.Rank != "") {
			t.Fatalf("trimSnapshotForFailover vazou carta coberta: %+v", rc)
		}
	}
	if trimmed.HandAudit != nil && trimmed.HandAudit.Reveal != nil {
		t.Fatalf("trimSnapshotForFailover não deve expor Reveal antes do fim da mão")
	}
}

func TestTLSConfigsEnforcePQHybridKeyExchange(t *testing.T) {
	serverCfg, fp, _, err := buildTLSConfig("test-seed")
	if err != nil {
		t.Fatalf("buildTLSConfig: %v", err)
	}
	if serverCfg.MinVersion != tls.VersionTLS13 {
		t.Fatalf("server MinVersion = %v, want TLS 1.3", serverCfg.MinVersion)
	}
	if len(serverCfg.CurvePreferences) != 1 || serverCfg.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("server CurvePreferences = %v, want [X25519MLKEM768]", serverCfg.CurvePreferences)
	}

	clientCfg, err := tlsClientConfig(InviteKey{Fingerprint: fp})
	if err != nil {
		t.Fatalf("tlsClientConfig: %v", err)
	}
	if clientCfg.MinVersion != tls.VersionTLS13 {
		t.Fatalf("client MinVersion = %v, want TLS 1.3", clientCfg.MinVersion)
	}
	if len(clientCfg.CurvePreferences) != 1 || clientCfg.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("client CurvePreferences = %v, want [X25519MLKEM768]", clientCfg.CurvePreferences)
	}
}
