package netp2p

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"math/big"
	"net"
	"net/url"
	"strings"
	"time"

	"truco-tui/internal/netrelay"
)

func normalizeFingerprint(fp string) string {
	fp = strings.TrimSpace(strings.ToLower(fp))
	fp = strings.ReplaceAll(fp, ":", "")
	return fp
}

type RelayReconnectState struct {
	PeerID              string
	PeerCredential      string
	QuicAddr            string
	TCPAddr             string
	AuthorityPeer       string
	TailnetNodeName     string
	TailnetControlURL   string
	TailnetCoordinator  string
	TailnetAuthority    string
	TailnetServicePort  int
	TailnetConnectedP2P bool
}

func buildTLSConfig(tlsSeed string) (*tls.Config, string, time.Time, error) {
	priv, err := deterministicECDSAKey(tlsSeed)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	windowStart := time.Now().UTC().Truncate(72 * time.Hour)
	serial := deterministicSerial(tlsSeed)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		NotBefore:             windowStart.Add(-time.Hour),
		NotAfter:              windowStart.Add(72 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
	spki, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	sum := sha256.Sum256(spki)
	fingerprint := hex.EncodeToString(sum[:])
	cfg := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		Certificates:     []tls.Certificate{cert},
	}
	return cfg, fingerprint, tmpl.NotAfter, nil
}

func deterministicECDSAKey(seed string) (*ecdsa.PrivateKey, error) {
	if strings.TrimSpace(seed) == "" {
		return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	}
	curve := elliptic.P256()
	params := curve.Params()
	sum := sha256.Sum256([]byte(seed))
	n := new(big.Int).Sub(params.N, big.NewInt(1))
	d := new(big.Int).SetBytes(sum[:])
	d.Mod(d, n)
	d.Add(d, big.NewInt(1))
	// Pad d to 32 bytes (P-256 scalar size)
	dBytes := d.Bytes()
	if len(dBytes) < 32 {
		padded := make([]byte, 32)
		copy(padded[32-len(dBytes):], dBytes)
		dBytes = padded
	}
	ecdhKey, err := ecdh.P256().NewPrivateKey(dBytes)
	if err != nil {
		return nil, errors.New("falha ao derivar chave TLS determinística")
	}
	// Convert crypto/ecdh key back to *ecdsa.PrivateKey
	ecdsaKey, err := ecdhToECDSA(ecdhKey)
	if err != nil {
		return nil, err
	}
	return ecdsaKey, nil
}

func ecdhToECDSA(key *ecdh.PrivateKey) (*ecdsa.PrivateKey, error) {
	rawPub := key.PublicKey().Bytes()
	// rawPub is uncompressed: 0x04 || X(32) || Y(32) = 65 bytes for P-256
	if len(rawPub) != 65 || rawPub[0] != 0x04 {
		return nil, errors.New("falha ao converter chave ECDH para ECDSA")
	}
	x := new(big.Int).SetBytes(rawPub[1:33])
	y := new(big.Int).SetBytes(rawPub[33:65])
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     x,
			Y:     y,
		},
		D: new(big.Int).SetBytes(key.Bytes()),
	}, nil
}

func deterministicSerial(seed string) *big.Int {
	sum := sha256.Sum256([]byte("serial:" + seed))
	serial := new(big.Int).SetBytes(sum[:16])
	if serial.Sign() <= 0 {
		return big.NewInt(1)
	}
	return serial
}

func randomTLSSeed() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func tlsClientConfig(inv InviteKey) (*tls.Config, error) {
	want := normalizeFingerprint(inv.Fingerprint)
	if want == "" {
		return nil, errors.New("fingerprint TLS ausente")
	}
	cfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		CurvePreferences:   []tls.CurveID{tls.X25519MLKEM768},
		InsecureSkipVerify: true,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("certificado TLS ausente")
			}
			parsed, err := x509.ParseCertificate(rawCerts[0])
			if err != nil {
				return errors.New("certificado TLS inválido")
			}
			gotSPKI := sha256.Sum256(parsed.RawSubjectPublicKeyInfo)
			gotDER := sha256.Sum256(rawCerts[0])
			if hex.EncodeToString(gotSPKI[:]) != want && hex.EncodeToString(gotDER[:]) != want {
				return errors.New("fingerprint TLS inválido")
			}
			return nil
		},
	}
	return cfg, nil
}

func dialSessionConn(inv InviteKey, timeout time.Duration) (net.Conn, error) {
	conn, _, err := dialSessionConnWithRelayState(inv, timeout, "", "", "", nil)
	return conn, err
}

func dialSessionConnWithRelayState(inv InviteKey, timeout time.Duration, playerName, desiredRole, playerSession string, cachedRelayState *RelayReconnectState) (net.Conn, *RelayReconnectState, error) {
	transport := strings.TrimSpace(inv.Transport)
	if transport == "" {
		transport = TransportTCPTLS
	}
	if transport == TransportInProc {
		raw, err := dialInProc(inv.Addr, timeout)
		if err != nil {
			return nil, nil, err
		}
		conn, err := wrapTLSClient(raw, inv)
		if err != nil {
			return nil, nil, err
		}
		return conn, nil, nil
	}
	if transport == TransportTailnetTSNetV1 {
		return dialTailnetSessionConn(inv, timeout, playerName, desiredRole, playerSession, cachedRelayState)
	}
	if transport == TransportRelayQUICV2 {
		sec := relaySecurityFromInvite(inv)
		tcpAddr := relayTCPAddrFromURL(inv.RelayURL)
		if cachedRelayState != nil &&
			strings.TrimSpace(cachedRelayState.PeerID) != "" &&
			strings.TrimSpace(cachedRelayState.PeerCredential) != "" &&
			(strings.TrimSpace(cachedRelayState.QuicAddr) != "" || strings.TrimSpace(cachedRelayState.TCPAddr) != "") {
			target := strings.TrimSpace(cachedRelayState.AuthorityPeer)
			if target == "" {
				target = strings.TrimSpace(inv.RelayAuthorityPeer)
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			useTCP := firstNonEmpty(cachedRelayState.TCPAddr, tcpAddr)
			raw, err := netrelay.OpenPeerTunnel(ctx, sec, cachedRelayState.QuicAddr, useTCP, inv.RelaySessionID, cachedRelayState.PeerID, cachedRelayState.PeerCredential, target)
			if err != nil {
				return nil, nil, err
			}
			conn, err := wrapTLSClient(raw, inv)
			if err != nil {
				return nil, nil, err
			}
			state := RelayReconnectState{
				PeerID:         cachedRelayState.PeerID,
				PeerCredential: cachedRelayState.PeerCredential,
				QuicAddr:       cachedRelayState.QuicAddr,
				TCPAddr:        firstNonEmpty(cachedRelayState.TCPAddr, tcpAddr),
				AuthorityPeer:  target,
			}
			return conn, &state, nil
		}

		joinResp, err := netrelay.JoinSession(inv.RelayURL, sec, netrelay.JoinSessionRequest{
			SessionID:     inv.RelaySessionID,
			JoinTicket:    inv.RelayJoinTicket,
			PlayerName:    playerName,
			DesiredRole:   desiredRole,
			PlayerSession: playerSession,
		})
		if err != nil {
			return nil, nil, err
		}
		target := strings.TrimSpace(joinResp.AuthorityPeerID)
		if target == "" {
			target = strings.TrimSpace(inv.RelayAuthorityPeer)
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		raw, err := netrelay.OpenPeerTunnel(ctx, sec, joinResp.QuicAddr, firstNonEmpty(joinResp.TCPAddr, tcpAddr), inv.RelaySessionID, joinResp.PeerID, joinResp.PeerCredential, target)
		if err != nil {
			return nil, nil, err
		}
		conn, err := wrapTLSClient(raw, inv)
		if err != nil {
			return nil, nil, err
		}
		state := RelayReconnectState{
			PeerID:         joinResp.PeerID,
			PeerCredential: joinResp.PeerCredential,
			QuicAddr:       joinResp.QuicAddr,
			TCPAddr:        firstNonEmpty(joinResp.TCPAddr, tcpAddr),
			AuthorityPeer:  target,
		}
		return conn, &state, nil
	}

	dialer := &net.Dialer{Timeout: timeout}
	raw, err := dialer.Dial("tcp", inv.Addr)
	if err != nil {
		return nil, nil, err
	}
	conn, err := wrapTLSClient(raw, inv)
	if err != nil {
		return nil, nil, err
	}
	return conn, nil, nil
}

func relaySecurityFromInvite(inv InviteKey) netrelay.ClientSecurity {
	sec := netrelay.ClientSecurity{
		RelaySPKIPin: strings.TrimSpace(inv.RelaySPKIPin),
	}
	if u, err := url.Parse(strings.TrimSpace(inv.RelayURL)); err == nil {
		sec.ServerName = strings.TrimSpace(u.Hostname())
	}
	return sec
}

func wrapTLSClient(raw net.Conn, inv InviteKey) (net.Conn, error) {
	cfg, err := tlsClientConfig(inv)
	if err != nil {
		closeConnWithLog(raw, "wrap tls config failure")
		return nil, err
	}
	tconn := tls.Client(raw, cfg)
	_ = tconn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := tconn.Handshake(); err != nil {
		closeConnWithLog(raw, "tls client handshake")
		return nil, err
	}
	_ = tconn.SetDeadline(time.Time{})
	return tconn, nil
}
