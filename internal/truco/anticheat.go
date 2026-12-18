package truco

import (
	cryptorand "crypto/rand"
	"crypto/sha3"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
)

const (
	pqHandCommitDomain = "truco-pq-hand-commit-sha3-512-v1"
	pqSeatCommitDomain = "truco-pq-seat-commit-sha3-512-v1"
)

// HandReveal contém os dados revelados apenas ao término da mão para auditoria
// pós-quântica (SHA3-512) do baralho distribuído pelo host.
type HandReveal struct {
	NonceHex string `json:"nonce_hex"`
	Dealer   int    `json:"dealer"`
	// Variant é aditivo: ausência significa paulista (revelações antigas).
	// No mineiro, Vira/Manilha ficam vazios (manilhas fixas, sem vira).
	Variant      Variant      `json:"variant,omitempty"`
	Vira         Card         `json:"vira"`
	Manilha      Rank         `json:"manilha"`
	InitialHands [][]Card     `json:"initial_hands"`
	PlayedCards  []PlayedCard `json:"played_cards,omitempty"`
}

// HandAudit carrega o compromisso pós-quântico da mão (publicado no início) e a
// revelação verificável (publicada somente após o encerramento da mão).
type HandAudit struct {
	HandNumber      int         `json:"hand_number"`
	Commitment      string      `json:"commitment"`
	SeatCommitments []string    `json:"seat_commitments,omitempty"`
	Reveal          *HandReveal `json:"reveal,omitempty"`
}

func newHandAudit(variant Variant, handNumber, dealer int, vira Card, manilha Rank, players []Player) (HandAudit, HandReveal) {
	nonce := make([]byte, 32)
	if _, err := cryptorand.Read(nonce); err != nil {
		// Fallback determinístico em caso extremo de erro do CSPRNG.
		binary.BigEndian.PutUint64(nonce[0:8], uint64(handNumber))
		binary.BigEndian.PutUint64(nonce[8:16], uint64(dealer))
	}
	hands := make([][]Card, len(players))
	for i := range players {
		hands[i] = append([]Card(nil), players[i].Hand...)
	}
	return BuildHandAuditForVariant(variant, handNumber, dealer, vira, manilha, hands, nonce)
}

// BuildHandAudit calcula os compromissos SHA3-512 da mão completa e de cada
// assento no Truco Paulista.
func BuildHandAudit(handNumber, dealer int, vira Card, manilha Rank, initialHands [][]Card, nonce []byte) (HandAudit, HandReveal) {
	return BuildHandAuditForVariant(VariantPaulista, handNumber, dealer, vira, manilha, initialHands, nonce)
}

// BuildHandAuditForVariant é BuildHandAudit na variante indicada. No
// mineiro vira/manilha devem vir vazios; a variante entra no compromisso
// (exceto no paulista, cujo hash histórico é preservado byte a byte).
func BuildHandAuditForVariant(variant Variant, handNumber, dealer int, vira Card, manilha Rank, initialHands [][]Card, nonce []byte) (HandAudit, HandReveal) {
	variant = variant.Normalize()
	nonceHex := hex.EncodeToString(nonce)
	commitment := computeDeckCommitment(variant, handNumber, dealer, vira, manilha, initialHands, nonce)
	seatCommits := make([]string, len(initialHands))
	for seat, hand := range initialHands {
		seatCommits[seat] = computeSeatCommitment(handNumber, seat, hand, nonce)
	}
	handsCopy := cloneInitialHands(initialHands)
	reveal := HandReveal{
		NonceHex:     nonceHex,
		Dealer:       dealer,
		Variant:      variant,
		Vira:         vira,
		Manilha:      manilha,
		InitialHands: handsCopy,
	}
	audit := HandAudit{
		HandNumber:      handNumber,
		Commitment:      commitment,
		SeatCommitments: seatCommits,
	}
	return audit, reveal
}

// VerifyHandAudit verifica criptograficamente se a revelação ao fim da mão bate
// com o compromisso SHA3-512 publicado no início, sem duplicatas e consistente
// com todas as cartas jogadas.
func VerifyHandAudit(expectedCommitment string, audit HandAudit, playedCards []PlayedCard) error {
	if expectedCommitment == "" {
		expectedCommitment = audit.Commitment
	}
	if expectedCommitment == "" {
		return errors.New("compromisso pós-quântico ausente")
	}
	if audit.Reveal == nil {
		return errors.New("revelação da mão ausente")
	}
	nonce, err := hex.DecodeString(audit.Reveal.NonceHex)
	if err != nil || len(nonce) < 16 {
		return errors.New("nonce de auditoria inválido")
	}
	variant, err := ParseVariant(string(audit.Reveal.Variant))
	if err != nil {
		return err
	}
	recomputed := computeDeckCommitment(
		variant,
		audit.HandNumber,
		audit.Reveal.Dealer,
		audit.Reveal.Vira,
		audit.Reveal.Manilha,
		audit.Reveal.InitialHands,
		nonce,
	)
	if subtle.ConstantTimeCompare([]byte(expectedCommitment), []byte(recomputed)) != 1 {
		return errors.New("compromisso SHA3-512 do baralho não confere com a revelação")
	}
	if len(audit.SeatCommitments) > 0 {
		if len(audit.SeatCommitments) != len(audit.Reveal.InitialHands) {
			return errors.New("quantidade de compromissos por assento divergente")
		}
		for seat, hand := range audit.Reveal.InitialHands {
			gotSeat := computeSeatCommitment(audit.HandNumber, seat, hand, nonce)
			if subtle.ConstantTimeCompare([]byte(audit.SeatCommitments[seat]), []byte(gotSeat)) != 1 {
				return fmt.Errorf("compromisso SHA3-512 do assento %d não confere", seat)
			}
		}
	}

	// Verifica unicidade e validade das cartas distribuídas + vira no baralho de 40 cartas.
	seen := make(map[Card]bool, 16)
	if variant.IsMineiro() {
		// Sem vira no mineiro: qualquer vira/manilha revelada é inconsistente.
		if audit.Reveal.Vira != (Card{}) || audit.Reveal.Manilha != "" {
			return errors.New("revelação mineira não deve trazer vira/manilha")
		}
	} else {
		if !isValidTrucoCard(audit.Reveal.Vira) {
			return errors.New("carta vira inválida na revelação")
		}
		seen[audit.Reveal.Vira] = true
		if NextRank(audit.Reveal.Vira.Rank) != audit.Reveal.Manilha {
			return errors.New("manilha inconsistente com a vira revelada")
		}
	}
	seatRemaining := make([]map[Card]int, len(audit.Reveal.InitialHands))
	for seat, hand := range audit.Reveal.InitialHands {
		if len(hand) != 3 {
			return fmt.Errorf("assento %d recebeu %d cartas (esperado 3)", seat, len(hand))
		}
		seatRemaining[seat] = make(map[Card]int, 3)
		for _, c := range hand {
			if !isValidTrucoCard(c) {
				return fmt.Errorf("carta inválida na mão revelada do assento %d", seat)
			}
			if seen[c] {
				return fmt.Errorf("carta duplicada detectada no baralho: %s", c)
			}
			seen[c] = true
			seatRemaining[seat][c]++
		}
	}

	// Verifica se toda carta jogada aberta pertence à mão comprometida do jogador.
	for _, pc := range playedCards {
		if pc.FaceDown || (pc.Card.Suit == "" && pc.Card.Rank == "") {
			continue
		}
		if pc.PlayerID < 0 || pc.PlayerID >= len(seatRemaining) {
			return fmt.Errorf("jogador inválido %d em carta jogada", pc.PlayerID)
		}
		if seatRemaining[pc.PlayerID][pc.Card] <= 0 {
			return fmt.Errorf("carta jogada %s não pertence à mão comprometida do assento %d", pc.Card, pc.PlayerID)
		}
		seatRemaining[pc.PlayerID][pc.Card]--
	}
	return nil
}

func computeDeckCommitment(variant Variant, handNumber, dealer int, vira Card, manilha Rank, hands [][]Card, nonce []byte) string {
	h := sha3.New512()
	_, _ = h.Write([]byte(pqHandCommitDomain))
	var hdr [16]byte
	binary.BigEndian.PutUint64(hdr[0:8], uint64(handNumber))
	binary.BigEndian.PutUint64(hdr[8:16], uint64(dealer))
	_, _ = h.Write(hdr[:])
	if variant.Normalize().IsMineiro() {
		// Domain separation da variante sem alterar o hash paulista histórico.
		writeStringHash(h, string(VariantMineiro))
	}
	writeCardHash(h, vira)
	writeStringHash(h, string(manilha))
	var nSeats [4]byte
	binary.BigEndian.PutUint32(nSeats[:], uint32(len(hands)))
	_, _ = h.Write(nSeats[:])
	for seat, hand := range hands {
		var seatBuf [8]byte
		binary.BigEndian.PutUint32(seatBuf[0:4], uint32(seat))
		binary.BigEndian.PutUint32(seatBuf[4:8], uint32(len(hand)))
		_, _ = h.Write(seatBuf[:])
		for _, c := range hand {
			writeCardHash(h, c)
		}
	}
	writeBytesHash(h, nonce)
	return hex.EncodeToString(h.Sum(nil))
}

func computeSeatCommitment(handNumber, seat int, hand []Card, nonce []byte) string {
	h := sha3.New512()
	_, _ = h.Write([]byte(pqSeatCommitDomain))
	var hdr [16]byte
	binary.BigEndian.PutUint64(hdr[0:8], uint64(handNumber))
	binary.BigEndian.PutUint64(hdr[8:16], uint64(seat))
	_, _ = h.Write(hdr[:])
	var nCards [4]byte
	binary.BigEndian.PutUint32(nCards[:], uint32(len(hand)))
	_, _ = h.Write(nCards[:])
	for _, c := range hand {
		writeCardHash(h, c)
	}
	writeBytesHash(h, nonce)
	return hex.EncodeToString(h.Sum(nil))
}

func writeCardHash(h interface{ Write([]byte) (int, error) }, c Card) {
	writeStringHash(h, string(c.Suit))
	writeStringHash(h, string(c.Rank))
}

func writeStringHash(h interface{ Write([]byte) (int, error) }, s string) {
	writeBytesHash(h, []byte(s))
}

func writeBytesHash(h interface{ Write([]byte) (int, error) }, b []byte) {
	var lb [4]byte
	binary.BigEndian.PutUint32(lb[:], uint32(len(b)))
	_, _ = h.Write(lb[:])
	_, _ = h.Write(b)
}

func isValidTrucoCard(c Card) bool {
	validSuit := false
	for _, s := range allSuits {
		if c.Suit == s {
			validSuit = true
			break
		}
	}
	if !validSuit {
		return false
	}
	for _, r := range allRanks {
		if c.Rank == r {
			return true
		}
	}
	return false
}

func cloneInitialHands(in [][]Card) [][]Card {
	out := make([][]Card, len(in))
	for i := range in {
		out[i] = append([]Card(nil), in[i]...)
	}
	return out
}

// CloneHandAudit retorna uma cópia profunda de *HandAudit.
func CloneHandAudit(in *HandAudit) *HandAudit {
	if in == nil {
		return nil
	}
	out := *in
	if in.SeatCommitments != nil {
		out.SeatCommitments = append([]string(nil), in.SeatCommitments...)
	}
	if in.Reveal != nil {
		rev := *in.Reveal
		rev.InitialHands = cloneInitialHands(in.Reveal.InitialHands)
		rev.PlayedCards = append([]PlayedCard(nil), in.Reveal.PlayedCards...)
		out.Reveal = &rev
	}
	return &out
}
