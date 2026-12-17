package chatguard

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidateTextAllowsNormalAndTrucoMessages(t *testing.T) {
	allowed := []string{
		"Truco, marreco!",
		"boa mao",
		"hello",
		"still connected",
		"hello everyone",
		"kkkkkk",
		"trucooo!",
		"vai seis ou nove?",
		"jogo de paus e copas",
		"zap na mesa, corram!",
		"boa.jogada",
		"Atenção: não corra!",
		"class pass computador",
	}
	for _, msg := range allowed {
		got, err := ValidateText(msg)
		if err != nil {
			t.Fatalf("ValidateText(%q) unexpected error: %v", msg, err)
		}
		if got == "" {
			t.Fatalf("ValidateText(%q) returned empty string", msg)
		}
	}
}

func TestValidateTextSanitizesANSIAndControlChars(t *testing.T) {
	raw := "\x1b[31mTruco\x1b[0m\x1b]0;evil\x07\n\t   parceiro\u202E!"
	got, err := ValidateText(raw)
	if err != nil {
		t.Fatalf("ValidateText(%q) unexpected error: %v", raw, err)
	}
	want := "Truco parceiro!"
	if got != want {
		t.Fatalf("ValidateText = %q, want %q", got, want)
	}
}

func TestValidateTextRejectsOnlyANSIOrWhitespace(t *testing.T) {
	cases := []string{
		"",
		"   \t\n  ",
		"\x1b[2J\x1b[H\u200E\u202E",
	}
	for _, raw := range cases {
		_, err := ValidateText(raw)
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeEmpty {
			t.Fatalf("ValidateText(%q) = %v, want GuardError(%s)", raw, err, CodeEmpty)
		}
	}
}

func TestValidateTextRejectsZalgoAndTooLongAndRepetition(t *testing.T) {
	zalgo := "t\u0301\u0302\u0303\u0304ruco"
	if _, err := ValidateText(zalgo); err == nil {
		t.Fatalf("expected Zalgo text to be rejected")
	} else {
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeInvalidChars {
			t.Fatalf("expected CodeInvalidChars, got %v", err)
		}
	}

	tooLong := strings.Repeat("a", MaxMessageLen+1)
	if _, err := ValidateText(tooLong); err == nil {
		t.Fatalf("expected oversized text to be rejected")
	} else {
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeTooLong {
			t.Fatalf("expected CodeTooLong, got %v", err)
		}
	}

	repeated := "kkkkkkkkk" // 9 > MaxRepeatedChars(8)
	if _, err := ValidateText(repeated); err == nil {
		t.Fatalf("expected repeated char spam to be rejected")
	} else {
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeRepetitiveSpam {
			t.Fatalf("expected CodeRepetitiveSpam, got %v", err)
		}
	}
}

func TestValidateTextBlocksLinks(t *testing.T) {
	links := []string{
		"entra em https://evil.example",
		"http://127.0.0.1/test",
		"acessa www.site.com agora",
		"cola no discord.gg/abc123",
		"chama t.me/grupo",
		"clica bit.ly/xyz",
		"veja aposta.bet",
		"entra em site.com.br!",
	}
	for _, msg := range links {
		_, err := ValidateText(msg)
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeLinksNotAllowed {
			t.Fatalf("ValidateText(%q) = %v, want CodeLinksNotAllowed", msg, err)
		}
	}
}

func TestValidateTextBlocksAbusiveLanguage(t *testing.T) {
	abusive := []string{
		"seu filho da puta",
		"vai tomar no cu",
		"pooorra cara",
		"f0d4-s3 mano",
		"krl",
		"fuck you",
		"sh1t",
		"kill yourself",
		"vc é um otário",
	}
	for _, msg := range abusive {
		_, err := ValidateText(msg)
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeAbusiveContent {
			t.Fatalf("ValidateText(%q) = %v, want CodeAbusiveContent", msg, err)
		}
	}
}

func TestSanitizeNameAndDisplay(t *testing.T) {
	name := "\x1b[32mHost\u202E\x1b[0m\n"
	if got := SanitizeName(name); got != "Host" {
		t.Fatalf("SanitizeName = %q, want Host", got)
	}

	display := "\x1b[31mOi\x1b[0m t\u0301\u0302\u0303\u0304"
	if got := SanitizeDisplay(display); got != "Oi t\u0301\u0302" {
		t.Fatalf("SanitizeDisplay = %q, want %q", got, "Oi t\u0301\u0302")
	}
}

func TestLimiterRateDuplicateAndMuteEscalation(t *testing.T) {
	now := time.Unix(1000, 0)
	lim := newLimiterWithClock(DefaultPolicy(), func() time.Time { return now })

	// Burst limit = 4 in 5s
	for i := 0; i < 4; i++ {
		msg := "mensagem " + string(rune('a'+i))
		if _, err := lim.CheckAndRecord("seat:1", msg); err != nil {
			t.Fatalf("message %d failed unexpectedly: %v", i, err)
		}
		now = now.Add(500 * time.Millisecond)
	}

	// 5th message within 5s should hit rate limit (violation 1)
	if _, err := lim.CheckAndRecord("seat:1", "mensagem e"); err == nil {
		t.Fatal("expected rate limit error on 5th burst message")
	} else {
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeRateLimited {
			t.Fatalf("expected CodeRateLimited, got %v", err)
		}
	}

	// Advance past burst window
	now = now.Add(6 * time.Second)

	// Duplicate limit = 3 (3rd identical message in 15s is blocked)
	if _, err := lim.CheckAndRecord("seat:2", "Truco!"); err != nil {
		t.Fatalf("1st duplicate failed: %v", err)
	}
	if _, err := lim.CheckAndRecord("seat:2", "truco!"); err != nil {
		t.Fatalf("2nd duplicate failed: %v", err)
	}
	if _, err := lim.CheckAndRecord("seat:2", "TRUCO!"); err == nil {
		t.Fatal("expected 3rd duplicate to be blocked")
	} else {
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeDuplicateSpam {
			t.Fatalf("expected CodeDuplicateSpam, got %v", err)
		}
	}

	// Violation escalation to mute (ViolationLimit = 3)
	for i := 0; i < 2; i++ {
		if _, err := lim.CheckAndRecord("seat:3", "https://spam.com"); err == nil {
			t.Fatal("expected link error")
		}
	}
	// Empty messages should NOT trigger violations
	if _, err := lim.CheckAndRecord("seat:3", "   "); err == nil {
		t.Fatal("expected empty error")
	}
	// 3rd violation triggers mute
	if _, err := lim.CheckAndRecord("seat:3", "https://spam.com"); err == nil {
		t.Fatal("expected 3rd link error")
	}
	// Next valid message is muted
	if _, err := lim.CheckAndRecord("seat:3", "oi"); err == nil {
		t.Fatal("expected sender to be muted")
	} else {
		var ge *GuardError
		if !errors.As(err, &ge) || ge.Code != CodeMuted {
			t.Fatalf("expected CodeMuted, got %v", err)
		}
	}

	// After MuteDuration (15s), sender can chat again
	now = now.Add(16 * time.Second)
	if got, err := lim.CheckAndRecord("seat:3", "oi galera"); err != nil || got != "oi galera" {
		t.Fatalf("expected unmuted message to succeed, got (%q, %v)", got, err)
	}
}
