package netp2p

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"truco-tui/internal/truco"
)

func TestClientCloseWithNilConnDoesNotPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := &ClientSession{
		ctx:    ctx,
		cancel: cancel,
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close() error = %v, want nil", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("second Close() error = %v, want nil", err)
	}
}

func TestClientSendWithoutConnectionReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &ClientSession{
		ctx:    ctx,
		cancel: cancel,
	}
	err := c.send(Message{Type: "ping"})
	if err == nil {
		t.Fatalf("send() error = nil, want error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "conex") {
		t.Fatalf("send() error = %q, want connection-related error", err.Error())
	}
}

func TestReadMessageKeepsDeadlineWhileReadingLongLine(t *testing.T) {
	conn := &deadlineProbeConn{
		payload: bytes.Repeat([]byte("a"), scannerInitialBuffer+8),
	}
	reader := newConnReader(conn)
	_, _ = readMessage(conn, reader)
	if conn.readCalls < 2 {
		t.Fatalf("expected at least 2 reads, got %d", conn.readCalls)
	}
	if !conn.secondReadHadDeadline {
		t.Fatalf("expected deadline to remain active for continuation reads")
	}
}

func TestReplacementInviteRemainsValidAfterJoinAckFailure(t *testing.T) {
	host, key, err := NewHostSession("127.0.0.1:0", "Host", 2)
	if err != nil {
		t.Fatalf("NewHostSession: %v", err)
	}
	defer host.Close()

	guest, err := JoinSession(key, "Guest", "auto")
	if err != nil {
		t.Fatalf("JoinSession guest: %v", err)
	}
	defer guest.Close()

	waitUntil(t, 2*time.Second, host.IsFull, "host lobby full")
	if err := host.StartGame(); err != nil {
		t.Fatalf("StartGame: %v", err)
	}
	_ = guest.Close()
	waitUntil(t, 2*time.Second, func() bool { return !host.IsSeatConnected(1) }, "seat 2 should disconnect")

	replKey, err := host.RequestReplacementInvite(0, 1)
	if err != nil {
		t.Fatalf("RequestReplacementInvite: %v", err)
	}
	inv, err := DecodeInviteKey(replKey)
	if err != nil {
		t.Fatalf("DecodeInviteKey(replacement): %v", err)
	}

	serverConn, clientConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		host.handleConn(&failWriteConn{Conn: serverConn})
		close(done)
	}()

	if err := writeMessage(clientConn, Message{
		Type:            "join",
		ProtocolVersion: protocolVersion,
		Token:           inv.Token,
		Name:            "FlakySub",
		DesiredRole:     "auto",
		ReplaceToken:    inv.ReplaceToken,
	}); err != nil {
		t.Fatalf("writeMessage(join replacement): %v", err)
	}
	closeConnWithLog(clientConn, "test replacement ack failure")

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("timeout waiting failed replacement join")
	}

	sub, err := JoinSession(replKey, "Sub", "auto")
	if err != nil {
		t.Fatalf("replacement invite should remain valid after failed handshake: %v", err)
	}
	defer sub.Close()
	if got := sub.AssignedSeat(); got != 1 {
		t.Fatalf("replacement seat = %d, want 1", got)
	}
}

type failWriteConn struct {
	net.Conn
}

func (c *failWriteConn) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

type deadlineProbeConn struct {
	payload               []byte
	readCalls             int
	readDeadline          time.Time
	secondReadHadDeadline bool
}

func (c *deadlineProbeConn) Read(p []byte) (int, error) {
	switch c.readCalls {
	case 0:
		c.readCalls++
		n := copy(p, c.payload[:scannerInitialBuffer])
		c.payload = c.payload[n:]
		return n, nil
	case 1:
		c.readCalls++
		c.secondReadHadDeadline = !c.readDeadline.IsZero()
		return 0, io.EOF
	default:
		c.readCalls++
		return 0, io.EOF
	}
}

func (c *deadlineProbeConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *deadlineProbeConn) Close() error                { return nil }
func (c *deadlineProbeConn) LocalAddr() net.Addr         { return staticAddr("local") }
func (c *deadlineProbeConn) RemoteAddr() net.Addr        { return staticAddr("remote") }
func (c *deadlineProbeConn) SetDeadline(t time.Time) error {
	c.readDeadline = t
	return nil
}
func (c *deadlineProbeConn) SetReadDeadline(t time.Time) error {
	c.readDeadline = t
	return nil
}
func (c *deadlineProbeConn) SetWriteDeadline(time.Time) error { return nil }

type staticAddr string

func (a staticAddr) Network() string { return "probe" }
func (a staticAddr) String() string  { return string(a) }

func TestRotateFailoverSnapshotEdgeCases(t *testing.T) {
	// Short Players slice must fail cleanly rather than panicking.
	bad := truco.Snapshot{
		NumPlayers: 4,
		Players:    []truco.Player{{ID: 0, Name: "A"}, {ID: 1, Name: "B"}},
	}
	if _, err := RotateFailoverSnapshot(bad, 1); err == nil {
		t.Fatal("expected error for short Players slice")
	}

	origHand := []truco.Card{{Rank: truco.R4, Suit: truco.Clubs}}
	in := truco.Snapshot{
		NumPlayers: 2,
		Players: []truco.Player{
			{ID: 0, Name: "A", Hand: origHand},
			{ID: 1, Name: "B"},
		},
		HandAudit:     &truco.HandAudit{HandNumber: 2, Commitment: "c2"},
		LastHandAudit: &truco.HandAudit{HandNumber: 1, Commitment: "c1"},
	}
	out, err := RotateFailoverSnapshot(in, 1)
	if err != nil {
		t.Fatalf("RotateFailoverSnapshot: %v", err)
	}
	if out.HandAudit != nil || out.LastHandAudit != nil {
		t.Fatalf("expected rotated failover snapshot to clear audits")
	}
	origHand[0].Rank = truco.R7
	if out.Players[1].Hand[0].Rank != truco.R4 {
		t.Fatalf("expected defensive copy of hand cards, got %+v", out.Players[1].Hand)
	}
}

func TestTrimSnapshotForWireRespectsBudget(t *testing.T) {
	snap := truco.Snapshot{
		NumPlayers: 2,
		Players:    []truco.Player{{ID: 0, Name: "A"}, {ID: 1, Name: "B"}},
		Logs: []string{
			strings.Repeat("a", 300),
			strings.Repeat("b", 300),
			strings.Repeat("c", 300),
			strings.Repeat("d", 300),
			strings.Repeat("e", 300),
			strings.Repeat("f", 300),
		},
		LastTrickCards: []truco.PlayedCard{{PlayerID: 0, Card: truco.Card{Rank: truco.RA, Suit: truco.Spades}}},
	}
	if got := snapshotWireSize(snap); got <= 1300 {
		t.Fatalf("setup snapshot too small: %d", got)
	}
	trimmed := trimSnapshotForWire(snap, 1300)
	if got := snapshotWireSize(trimmed); got > 1300 {
		t.Fatalf("trimmed snapshot wire size = %d, want <= 1300", got)
	}
}

func TestParseRelayHostPortAndNormalizeAdvertiseHost(t *testing.T) {
	if got := parseRelayHostPort("https://relay.example.com", "9444"); got != "relay.example.com:9444" {
		t.Fatalf("parseRelayHostPort default https = %q", got)
	}
	if got := parseRelayHostPort("relay.example.com:8443", "9444"); got != "relay.example.com:8443" {
		t.Fatalf("parseRelayHostPort explicit port = %q", got)
	}
	if got := parseRelayHostPort("https://[2001:db8::1]/path", "9445"); got != "[2001:db8::1]:9445" {
		t.Fatalf("parseRelayHostPort ipv6 = %q", got)
	}
	if got := normalizeAdvertiseHost("[2001:db8::2]:9000"); got != "2001:db8::2" {
		t.Fatalf("normalizeAdvertiseHost ipv6 = %q", got)
	}
	if got := normalizeAdvertiseHost("0.0.0.0:7777"); got != "" {
		t.Fatalf("normalizeAdvertiseHost unspecified = %q, want empty", got)
	}
}

func TestExpiredReplacementInviteIsRejectedAndPurged(t *testing.T) {
	host, key, err := NewHostSession("127.0.0.1:0", "Host", 2)
	if err != nil {
		t.Fatalf("NewHostSession: %v", err)
	}
	defer host.Close()

	c, err := JoinSession(key, "Opp", "auto")
	if err != nil {
		t.Fatalf("JoinSession: %v", err)
	}
	waitUntil(t, 2*time.Second, host.IsFull, "host lobby full")
	if err := host.StartGame(); err != nil {
		t.Fatalf("StartGame: %v", err)
	}
	_ = c.Close()
	waitUntil(t, 2*time.Second, func() bool { return !host.IsSeatConnected(1) }, "seat 1 disconnect")

	replKey, err := host.RequestReplacementInvite(0, 1)
	if err != nil {
		t.Fatalf("RequestReplacementInvite: %v", err)
	}
	inv, err := DecodeInviteKey(replKey)
	if err != nil {
		t.Fatalf("DecodeInviteKey: %v", err)
	}

	host.mu.Lock()
	entry := host.replaceInvites[inv.ReplaceToken]
	entry.expiresAt = time.Now().UTC().Add(-time.Minute)
	host.replaceInvites[inv.ReplaceToken] = entry
	host.mu.Unlock()

	if _, err := JoinSession(replKey, "Sub", "auto"); err == nil {
		t.Fatal("expected JoinSession with expired replacement invite to fail")
	}

	host.mu.Lock()
	_, stillPresent := host.replaceInvites[inv.ReplaceToken]
	host.mu.Unlock()
	if stillPresent {
		t.Fatal("expected expired replacement invite to be deleted on attempted use")
	}
}

func TestTLSClientConfigDualAcceptsDERAndSPKI(t *testing.T) {
	srvCfg, spkiFP, _, err := buildTLSConfig("dual-accept-seed")
	if err != nil {
		t.Fatalf("buildTLSConfig: %v", err)
	}
	rawDER := srvCfg.Certificates[0].Certificate[0]
	derSum := sha256.Sum256(rawDER)
	derFP := hex.EncodeToString(derSum[:])
	if derFP == spkiFP {
		t.Fatal("expected DER and SPKI fingerprints to differ")
	}

	// New host SPKI fingerprint must be accepted.
	spkiCfg, err := tlsClientConfig(InviteKey{Fingerprint: spkiFP})
	if err != nil {
		t.Fatalf("tlsClientConfig(SPKI): %v", err)
	}
	if err := spkiCfg.VerifyPeerCertificate([][]byte{rawDER}, nil); err != nil {
		t.Fatalf("expected SPKI fingerprint to be accepted, got %v", err)
	}

	// Legacy host DER fingerprint must also be accepted for backwards compatibility.
	derCfg, err := tlsClientConfig(InviteKey{Fingerprint: derFP})
	if err != nil {
		t.Fatalf("tlsClientConfig(DER): %v", err)
	}
	if err := derCfg.VerifyPeerCertificate([][]byte{rawDER}, nil); err != nil {
		t.Fatalf("expected legacy DER fingerprint to be accepted, got %v", err)
	}

	// Mismatched fingerprint must still be rejected.
	badCfg, err := tlsClientConfig(InviteKey{Fingerprint: strings.Repeat("0", 64)})
	if err != nil {
		t.Fatalf("tlsClientConfig(bad): %v", err)
	}
	if err := badCfg.VerifyPeerCertificate([][]byte{rawDER}, nil); err == nil {
		t.Fatal("expected mismatched fingerprint to be rejected")
	}
}
