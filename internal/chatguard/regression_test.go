package chatguard

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestValidateTextCombiningMarksSeparatedSlursAndFalsePositives(t *testing.T) {
	// Combined marks above the per-character threshold (<=2 allowed) fail, while normal accents pass.
	if got, err := ValidateText("Bom jogo, parceiro! Atenção!"); err != nil || got == "" {
		t.Fatalf("expected valid accented PT-BR text, got (%q, %v)", got, err)
	}
	if _, err := ValidateText("o\u0301\u0302\u0303i"); err == nil {
		t.Fatal("expected Zalgo combining marks (>2) to fail")
	}

	// Separator-obfuscated slurs must be caught.
	for _, msg := range []string{"f.u.c.k", "p u t a", "f-d-p"} {
		_, err := ValidateText(msg)
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeAbusiveContent {
			t.Fatalf("ValidateText(%q) = %v, want CodeAbusiveContent", msg, err)
		}
	}

	// Normal PT-BR expressions that shouldn't false-positive.
	for _, okMsg := range []string{"essa mão rola fácil", "que jogada massa", "vai seis?"} {
		if _, err := ValidateText(okMsg); err != nil {
			t.Fatalf("unexpected block on benign text %q: %v", okMsg, err)
		}
	}
}

func TestValidateTextBlocksBypassLinksAndShorteners(t *testing.T) {
	links := []string{
		"entra em bit.ly/truco",
		"confira 10.bet/promo agora",
		"confira bet365.bet agora",
		"entra em http://evil.example e discord.gg/room",
	}
	for _, msg := range links {
		_, err := ValidateText(msg)
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeLinksNotAllowed {
			t.Fatalf("ValidateText(%q) = %v, want CodeLinksNotAllowed", msg, err)
		}
	}
}

func TestLimiterDuplicateLimitOneAndSenderMapPruning(t *testing.T) {
	now := time.Unix(2000, 0)
	pol := DefaultPolicy()
	pol.DuplicateLimit = 1
	lim := newLimiterWithClock(pol, func() time.Time { return now })

	if _, err := lim.CheckAndRecord("seat:0", "Truco!"); err != nil {
		t.Fatalf("first message unexpected error: %v", err)
	}
	if _, err := lim.CheckAndRecord("seat:0", "truco!"); err == nil {
		t.Fatal("expected immediate duplicate block when DuplicateLimit == 1")
	} else {
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeDuplicateSpam {
			t.Fatalf("got %v, want CodeDuplicateSpam", err)
		}
	}

	// Populate >64 stale senders then advance beyond windows to verify pruning shrinks map.
	lim2 := newLimiterWithClock(DefaultPolicy(), func() time.Time { return now })
	for i := 0; i < 70; i++ {
		if _, err := lim2.CheckAndRecord(fmt.Sprintf("stale:%d", i), fmt.Sprintf("oi %d", i)); err != nil {
			t.Fatalf("stale sender %d failed: %v", i, err)
		}
	}
	now = now.Add(2 * time.Minute)
	if _, err := lim2.CheckAndRecord("active:0", "oi"); err != nil {
		t.Fatalf("active sender failed: %v", err)
	}
	if len(lim2.senders) > 10 {
		t.Fatalf("expected stale senders to be pruned, remaining=%d", len(lim2.senders))
	}
}
