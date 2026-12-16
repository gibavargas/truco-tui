package netp2p

import (
	"crypto/mlkem"
	"crypto/sha3"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
)

const (
	pqKeyDeriveDomain = "truco-pq-session-key-v1"
	pqActionMACDomain = "truco-pq-action-mac-v1"
)

// generateClientMLKEM768 cria um par efêmero ML-KEM-768 (FIPS 203) para o handshake join.
func generateClientMLKEM768() (*mlkem.DecapsulationKey768, string, error) {
	dk, err := mlkem.GenerateKey768()
	if err != nil {
		return nil, "", err
	}
	ekB64 := base64.RawURLEncoding.EncodeToString(dk.EncapsulationKey().Bytes())
	return dk, ekB64, nil
}

// encapsulateHostMLKEM768 encapsula um segredo compartilhado pós-quântico contra a chave pública do cliente.
func encapsulateHostMLKEM768(ekB64 string) ([]byte, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(ekB64)
	if err != nil {
		return nil, "", errors.New("chave ML-KEM-768 inválida")
	}
	ek, err := mlkem.NewEncapsulationKey768(raw)
	if err != nil {
		return nil, "", errors.New("chave ML-KEM-768 malformada")
	}
	sharedSecret, ct := ek.Encapsulate()
	ctB64 := base64.RawURLEncoding.EncodeToString(ct)
	return sharedSecret, ctB64, nil
}

// decapsulateClientMLKEM768 recupera o segredo compartilhado pós-quântico a partir do ciphertext do host.
func decapsulateClientMLKEM768(dk *mlkem.DecapsulationKey768, ctB64 string) ([]byte, error) {
	if dk == nil {
		return nil, errors.New("chave de decapsulamento ML-KEM-768 ausente")
	}
	ct, err := base64.RawURLEncoding.DecodeString(ctB64)
	if err != nil {
		return nil, errors.New("ciphertext ML-KEM-768 inválido")
	}
	return dk.Decapsulate(ct)
}

// derivePQActionKey deriva uma chave de autenticação de 32 bytes via SHAKE256 (FIPS 202)
// ligando o segredo ML-KEM-768 ao token da sala e ao sessionID do assento.
func derivePQActionKey(sharedSecret []byte, roomToken, sessionID string) []byte {
	xof := sha3.NewSHAKE256()
	_, _ = xof.Write([]byte(pqKeyDeriveDomain))
	writeFramedBytes(xof, sharedSecret)
	writeFramedBytes(xof, []byte(roomToken))
	writeFramedBytes(xof, []byte(sessionID))
	key := make([]byte, 32)
	_, _ = xof.Read(key)
	return key
}

// computePQActionTag calcula um MAC pós-quântico (SHA3-512 com chave prefixada e enquadrada)
// sobre uma ação de jogo e seu número de sequência monotônico.
func computePQActionTag(key []byte, seat int, seq uint64, action string, cardIndex int, faceDown bool) string {
	h := sha3.New512()
	_, _ = h.Write([]byte(pqActionMACDomain))
	writeFramedBytes(h, key)
	var numBuf [24]byte
	binary.BigEndian.PutUint64(numBuf[0:8], uint64(seat))
	binary.BigEndian.PutUint64(numBuf[8:16], seq)
	binary.BigEndian.PutUint64(numBuf[16:24], uint64(cardIndex))
	_, _ = h.Write(numBuf[:])
	if faceDown {
		_, _ = h.Write([]byte{1})
	} else {
		_, _ = h.Write([]byte{0})
	}
	writeFramedBytes(h, []byte(action))
	return hex.EncodeToString(h.Sum(nil))
}

func verifyPQActionTag(key []byte, seat int, seq uint64, action string, cardIndex int, faceDown bool, gotHex string) bool {
	if len(key) == 0 || gotHex == "" {
		return false
	}
	expected := computePQActionTag(key, seat, seq, action, cardIndex, faceDown)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(gotHex)) == 1
}

func writeFramedBytes(w interface{ Write([]byte) (int, error) }, data []byte) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
	_, _ = w.Write(lenBuf[:])
	_, _ = w.Write(data)
}
