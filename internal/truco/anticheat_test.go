package truco

import "testing"

func TestPQHandAuditCommitRevealLifecycle(t *testing.T) {
	g, err := NewGameWithSeed([]string{"Host", "Guest"}, []bool{false, false}, 42, 99)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}

	// Durante a mão: compromisso publicado, revelação ausente.
	startSnap := g.Snapshot(1)
	if startSnap.HandAudit == nil || startSnap.HandAudit.Commitment == "" {
		t.Fatalf("esperava compromisso SHA3-512 publicado no início da mão")
	}
	if startSnap.HandAudit.Reveal != nil {
		t.Fatalf("revelação não pode ser exposta antes do fim da mão")
	}
	initialCommit := startSnap.HandAudit.Commitment

	// Joga até concluir a primeira mão (quando LastHandAudit da mão 1 é publicado).
	for {
		s := g.Snapshot(0)
		if s.LastHandAudit != nil && s.LastHandAudit.HandNumber == 1 {
			break
		}
		turn := s.CurrentHand.Turn
		if s.CurrentHand.Round >= 2 && len(s.Players[turn].Hand) > 0 {
			if err := g.PlayCardFaceDown(turn, 0); err != nil {
				if err2 := g.PlayCard(turn, 0); err2 != nil {
					t.Fatalf("PlayCard: %v", err2)
				}
			}
		} else {
			if err := g.PlayCard(turn, 0); err != nil {
				t.Fatalf("PlayCard: %v", err)
			}
		}
	}

	endSnap := g.Snapshot(1)
	if endSnap.LastHandAudit == nil || endSnap.LastHandAudit.Reveal == nil {
		t.Fatalf("esperava LastHandAudit com revelação após encerramento da mão 1")
	}
	played := endSnap.LastHandAudit.Reveal.PlayedCards

	if err := VerifyHandAudit(initialCommit, *endSnap.LastHandAudit, played); err != nil {
		t.Fatalf("VerifyHandAudit falhou em mão legítima: %v", err)
	}

	// Adulteração: trocar uma carta na mão revelada deve falhar na verificação SHA3-512.
	tampered := CloneHandAudit(endSnap.LastHandAudit)
	tampered.Reveal.InitialHands[0][0] = Card{Suit: Clubs, Rank: R4}
	if err := VerifyHandAudit(initialCommit, *tampered, played); err == nil {
		t.Fatalf("VerifyHandAudit deveria rejeitar mão revelada adulterada")
	}

	// Adulteração: jogar carta que não pertence à mão comprometida deve falhar.
	fakePlayed := append([]PlayedCard(nil), played...)
	fakePlayed = append(fakePlayed, PlayedCard{
		PlayerID: 0,
		Card:     endSnap.LastHandAudit.Reveal.Vira, // vira nunca pertence à mão de um jogador
	})
	if err := VerifyHandAudit(initialCommit, *endSnap.LastHandAudit, fakePlayed); err == nil {
		t.Fatalf("VerifyHandAudit deveria rejeitar carta jogada fora da mão comprometida")
	}
}

func TestSnapshotMasksFaceDownInTrickPilesAndLastTrick(t *testing.T) {
	g, err := NewGameWithSeed([]string{"Host", "Guest"}, []bool{false, false}, 7, 13)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	// Primeira vaza: cartas abertas.
	for i := 0; i < 2; i++ {
		s := g.Snapshot(0)
		if err := g.PlayCard(s.CurrentHand.Turn, 0); err != nil {
			t.Fatalf("PlayCard round 1: %v", err)
		}
	}
	// Segunda vaza: primeira carta coberta.
	s := g.Snapshot(0)
	if s.CurrentHand.Finished {
		t.Skip("mão terminou antes da segunda vaza")
	}
	if err := g.PlayCardFaceDown(s.CurrentHand.Turn, 0); err != nil {
		t.Fatalf("PlayCardFaceDown: %v", err)
	}
	s = g.Snapshot(0)
	if err := g.PlayCard(s.CurrentHand.Turn, 0); err != nil {
		t.Fatalf("PlayCard round 2: %v", err)
	}

	masked := g.Snapshot(1)
	for _, pc := range masked.LastTrickCards {
		if pc.FaceDown && (pc.Card.Suit != "" || pc.Card.Rank != "") {
			t.Fatalf("carta coberta vazou em LastTrickCards: %+v", pc)
		}
	}
	for _, pile := range masked.TrickPiles {
		for _, pc := range pile.Cards {
			if pc.FaceDown && (pc.Card.Suit != "" || pc.Card.Rank != "") {
				t.Fatalf("carta coberta vazou em TrickPiles: %+v", pc)
			}
		}
	}
}

func TestNewGameFromRedactedFailoverSnapshotRedealsPreservingScore(t *testing.T) {
	g, err := NewGameWithSeed([]string{"Host", "Guest"}, []bool{false, false}, 11, 22)
	if err != nil {
		t.Fatalf("NewGameWithSeed: %v", err)
	}
	snap := g.AuthoritativeSnapshot()
	snap.MatchPoints[0] = 6
	snap.MatchPoints[1] = 3
	// Simula snapshot redatado (sem mãos de nenhum jogador).
	for i := range snap.Players {
		snap.Players[i].Hand = nil
	}

	recovered, err := NewGameFromSnapshot(snap)
	if err != nil {
		t.Fatalf("NewGameFromSnapshot: %v", err)
	}
	recSnap := recovered.AuthoritativeSnapshot()
	if recSnap.MatchPoints[0] != 6 || recSnap.MatchPoints[1] != 3 {
		t.Fatalf("placar não preservado no failover: %+v", recSnap.MatchPoints)
	}
	for i, p := range recSnap.Players {
		if len(p.Hand) != 3 {
			t.Fatalf("esperava nova mão distribuída no failover para seat %d, recebeu %d cartas", i, len(p.Hand))
		}
	}
	if recSnap.HandAudit == nil || recSnap.HandAudit.Commitment == "" {
		t.Fatalf("esperava novo compromisso pós-quântico após redistribuição no failover")
	}
}
