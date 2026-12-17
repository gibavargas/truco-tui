package netrelay

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"math/big"
	"testing"
	"time"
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

func TestVerifySPKIPinAcceptsHexAndBase64AndRejectsMismatch(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "relay.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("ParseCertificate: %v", err)
	}
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	pinHex := hex.EncodeToString(sum[:])
	pinB64 := base64.StdEncoding.EncodeToString(sum[:])

	cs := tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	if err := verifySPKIPin(pinHex)(cs); err != nil {
		t.Fatalf("verifySPKIPin(hex) unexpected error: %v", err)
	}
	if err := verifySPKIPin(" " + pinB64 + " ")(cs); err != nil {
		t.Fatalf("verifySPKIPin(base64) unexpected error: %v", err)
	}
	if err := verifySPKIPin("deadbeef")(cs); err == nil {
		t.Fatal("expected SPKI pin mismatch error")
	}
	if err := verifySPKIPin(pinHex)(tls.ConnectionState{}); err == nil {
		t.Fatal("expected missing peer certificate error")
	}
}
