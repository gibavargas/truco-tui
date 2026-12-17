package chatguard

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	MaxMessageLen           = 256
	MaxRepeatedChars        = 8
	MaxCombiningMarksPerRune = 2
)

const (
	CodeEmpty           = "chat_empty"
	CodeTooLong         = "chat_too_long"
	CodeInvalidChars    = "chat_invalid_chars"
	CodeRepetitiveSpam  = "chat_repetitive_spam"
	CodeLinksNotAllowed = "chat_links_not_allowed"
	CodeAbusiveContent  = "chat_abusive_content"
	CodeRateLimited     = "chat_rate_limited"
	CodeDuplicateSpam   = "chat_duplicate_spam"
	CodeMuted           = "chat_muted"
)

// GuardError represents a rejected chat message with a machine-readable code
// and a user-facing explanation.
type GuardError struct {
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *GuardError) Error() string {
	return e.Message
}

// Policy configures content validation, rate limiting, duplicate detection, and
// temporary muting for chat senders.
type Policy struct {
	MaxLen            int
	MaxRepeatedChars  int
	MaxCombiningMarks int
	BurstLimit        int
	BurstWindow       time.Duration
	SustainedLimit    int
	SustainedWindow   time.Duration
	DuplicateLimit    int
	DuplicateWindow   time.Duration
	ViolationLimit    int
	ViolationWindow   time.Duration
	MuteDuration      time.Duration
}

// DefaultPolicy returns the default chat guardrail policy.
func DefaultPolicy() Policy {
	return Policy{
		MaxLen:            MaxMessageLen,
		MaxRepeatedChars:  MaxRepeatedChars,
		MaxCombiningMarks: MaxCombiningMarksPerRune,
		BurstLimit:        4,
		BurstWindow:       5 * time.Second,
		SustainedLimit:    12,
		SustainedWindow:   30 * time.Second,
		DuplicateLimit:    3,
		DuplicateWindow:   15 * time.Second,
		ViolationLimit:    3,
		ViolationWindow:   60 * time.Second,
		MuteDuration:      15 * time.Second,
	}
}

func isBiDiControl(r rune) bool {
	if r == 0x061C || r == 0x200E || r == 0x200F {
		return true
	}
	if r >= 0x202A && r <= 0x202E {
		return true
	}
	return r >= 0x2066 && r <= 0x2069
}

func isCombiningMark(r rune) bool {
	return unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r)
}

// stripANSI removes CSI, OSC, and 2-byte ESC terminal escape sequences.
func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			i++
			continue
		}
		next := s[i+1]
		switch next {
		case '[': // CSI: ESC [ params intermediate final(@-~)
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				j++
			}
			i = j
		case ']': // OSC: ESC ] ... (BEL or ESC \)
			j := i + 2
			for j < len(s) {
				if s[j] == 0x07 {
					j++
					break
				}
				if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			i = j
		default:
			if next >= '@' && next <= '_' {
				i += 2
			} else {
				i += 2
			}
		}
	}
	return b.String()
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// SanitizeName cleans player/sender display names against ANSI, BiDi, and
// invisible control characters.
func SanitizeName(name string) string {
	cleaned := stripANSI(name)
	var b strings.Builder
	b.Grow(len(cleaned))
	for _, r := range cleaned {
		if isBiDiControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return collapseSpaces(b.String())
}

// SanitizeText strips unsafe terminal/BiDi/control sequences and rejects
// Zalgo-style excessive combining marks.
func SanitizeText(raw string) (string, error) {
	return sanitizeTextWithMaxMarks(raw, MaxCombiningMarksPerRune)
}

func sanitizeTextWithMaxMarks(raw string, maxMarks int) (string, error) {
	if maxMarks <= 0 {
		maxMarks = MaxCombiningMarksPerRune
	}
	cleaned := stripANSI(raw)
	var b strings.Builder
	b.Grow(len(cleaned))
	combiningStreak := 0
	hasBase := false
	for _, r := range cleaned {
		if r == unicode.ReplacementChar && !strings.ContainsRune(raw, unicode.ReplacementChar) {
			continue
		}
		if isBiDiControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			combiningStreak = 0
			hasBase = false
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		if isCombiningMark(r) {
			if !hasBase {
				return "", &GuardError{
					Code:    CodeInvalidChars,
					Message: "mensagem bloqueada: caracteres inválidos",
				}
			}
			combiningStreak++
			if combiningStreak > maxMarks {
				return "", &GuardError{
					Code:    CodeInvalidChars,
					Message: "mensagem bloqueada: caracteres inválidos",
				}
			}
			b.WriteRune(r)
			continue
		}
		combiningStreak = 0
		hasBase = !unicode.IsSpace(r)
		b.WriteRune(r)
	}
	return collapseSpaces(b.String()), nil
}

// SanitizeDisplay performs defense-in-depth sanitization on inbound chat text
// before rendering to any UI surface.
func SanitizeDisplay(raw string) string {
	cleaned := stripANSI(raw)
	var b strings.Builder
	b.Grow(len(cleaned))
	combiningStreak := 0
	hasBase := false
	for _, r := range cleaned {
		if isBiDiControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			combiningStreak = 0
			hasBase = false
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		if isCombiningMark(r) {
			if !hasBase {
				continue
			}
			combiningStreak++
			if combiningStreak > MaxCombiningMarksPerRune {
				continue
			}
			b.WriteRune(r)
			continue
		}
		combiningStreak = 0
		hasBase = !unicode.IsSpace(r)
		b.WriteRune(r)
	}
	out := collapseSpaces(b.String())
	runes := []rune(out)
	if len(runes) > MaxMessageLen {
		out = string(runes[:MaxMessageLen])
	}
	return out
}

func hasExcessiveRepetition(s string, maxRepeat int) bool {
	if maxRepeat <= 0 {
		return false
	}
	var last rune
	streak := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			last = 0
			streak = 0
			continue
		}
		if isCombiningMark(r) {
			continue
		}
		lr := unicode.ToLower(r)
		if lr == last {
			streak++
			if streak > maxRepeat {
				return true
			}
		} else {
			last = lr
			streak = 1
		}
	}
	return false
}

// ValidateText sanitizes and validates a chat message using DefaultPolicy.
func ValidateText(raw string) (string, error) {
	return ValidateTextWithPolicy(raw, DefaultPolicy())
}

// ValidateTextWithPolicy sanitizes and validates a chat message against policy.
func ValidateTextWithPolicy(raw string, policy Policy) (string, error) {
	if policy.MaxLen <= 0 {
		policy.MaxLen = MaxMessageLen
	}
	if policy.MaxRepeatedChars <= 0 {
		policy.MaxRepeatedChars = MaxRepeatedChars
	}
	if policy.MaxCombiningMarks <= 0 {
		policy.MaxCombiningMarks = MaxCombiningMarksPerRune
	}

	sanitized, err := sanitizeTextWithMaxMarks(raw, policy.MaxCombiningMarks)
	if err != nil {
		return "", err
	}
	if sanitized == "" {
		return "", &GuardError{
			Code:    CodeEmpty,
			Message: "mensagem vazia",
		}
	}
	if len([]rune(sanitized)) > policy.MaxLen {
		return "", &GuardError{
			Code:    CodeTooLong,
			Message: fmt.Sprintf("mensagem muito longa (máx %d)", policy.MaxLen),
		}
	}
	if hasExcessiveRepetition(sanitized, policy.MaxRepeatedChars) {
		return "", &GuardError{
			Code:    CodeRepetitiveSpam,
			Message: "mensagem bloqueada: repetição excessiva de caracteres",
		}
	}
	if containsBlockedLink(sanitized) {
		return "", &GuardError{
			Code:    CodeLinksNotAllowed,
			Message: "mensagem bloqueada: links não são permitidos no chat",
		}
	}
	if containsAbusiveLanguage(sanitized) {
		return "", &GuardError{
			Code:    CodeAbusiveContent,
			Message: "mensagem bloqueada: linguagem imprópria não permitida",
		}
	}
	return sanitized, nil
}

type messageRecord struct {
	at   time.Time
	norm string
}

type senderState struct {
	messages   []messageRecord
	violations []time.Time
	mutedUntil time.Time
}

// Limiter enforces per-sender rate limits, duplicate detection, content
// moderation, and temporary mutes on repeated infractions.
type Limiter struct {
	mu      sync.Mutex
	policy  Policy
	now     func() time.Time
	senders map[string]*senderState
}

// NewDefaultLimiter creates a Limiter configured with DefaultPolicy.
func NewDefaultLimiter() *Limiter {
	return NewLimiter(DefaultPolicy())
}

// NewLimiter creates a Limiter with the supplied policy.
func NewLimiter(policy Policy) *Limiter {
	return newLimiterWithClock(policy, time.Now)
}

func newLimiterWithClock(policy Policy, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{
		policy:  policy,
		now:     now,
		senders: make(map[string]*senderState),
	}
}

// ResetSender clears rate-limit, duplicate, and mute state for senderID.
func (l *Limiter) ResetSender(senderID string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.senders, senderID)
}

// CheckAndRecord validates rawText and enforces rate/duplicate/mute limits for senderID.
func (l *Limiter) CheckAndRecord(senderID, rawText string) (string, error) {
	if l == nil {
		return ValidateText(rawText)
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	st := l.senders[senderID]
	if st == nil {
		st = &senderState{}
		l.senders[senderID] = st
	}

	if !st.mutedUntil.IsZero() && now.Before(st.mutedUntil) {
		rem := st.mutedUntil.Sub(now)
		secs := int((rem + time.Second - 1) / time.Second)
		if secs < 1 {
			secs = 1
		}
		return "", &GuardError{
			Code:       CodeMuted,
			Message:    fmt.Sprintf("chat temporariamente silenciado por excesso de infrações (aguarde %ds)", secs),
			RetryAfter: rem,
		}
	}

	l.pruneStateLocked(st, now)

	sanitized, err := ValidateTextWithPolicy(rawText, l.policy)
	if err != nil {
		if ge, ok := err.(*GuardError); ok && ge.Code == CodeEmpty {
			return "", err
		}
		l.recordViolationLocked(st, now)
		return "", err
	}

	norm := strings.ToLower(sanitized)

	if l.policy.DuplicateLimit > 0 && l.policy.DuplicateWindow > 0 {
		dupCutoff := now.Add(-l.policy.DuplicateWindow)
		dupCount := 0
		for _, m := range st.messages {
			if !m.at.Before(dupCutoff) && m.norm == norm {
				dupCount++
			}
		}
		threshold := l.policy.DuplicateLimit - 1
		if threshold < 1 {
			threshold = 1
		}
		if dupCount >= threshold {
			l.recordViolationLocked(st, now)
			return "", &GuardError{
				Code:    CodeDuplicateSpam,
				Message: "mensagem repetida bloqueada",
			}
		}
	}

	if l.policy.BurstLimit > 0 && l.policy.BurstWindow > 0 {
		burstCutoff := now.Add(-l.policy.BurstWindow)
		burstCount := 0
		for _, m := range st.messages {
			if !m.at.Before(burstCutoff) {
				burstCount++
			}
		}
		if burstCount >= l.policy.BurstLimit {
			l.recordViolationLocked(st, now)
			return "", &GuardError{
				Code:       CodeRateLimited,
				Message:    "limite de mensagens excedido; aguarde um pouco",
				RetryAfter: l.policy.BurstWindow,
			}
		}
	}

	if l.policy.SustainedLimit > 0 && l.policy.SustainedWindow > 0 {
		sustainedCutoff := now.Add(-l.policy.SustainedWindow)
		sustainedCount := 0
		for _, m := range st.messages {
			if !m.at.Before(sustainedCutoff) {
				sustainedCount++
			}
		}
		if sustainedCount >= l.policy.SustainedLimit {
			l.recordViolationLocked(st, now)
			return "", &GuardError{
				Code:       CodeRateLimited,
				Message:    "limite de mensagens excedido; aguarde um pouco",
				RetryAfter: l.policy.SustainedWindow,
			}
		}
	}

	st.messages = append(st.messages, messageRecord{at: now, norm: norm})
	if len(l.senders) > 64 {
		for id, other := range l.senders {
			if id == senderID {
				continue
			}
			l.pruneStateLocked(other, now)
			if len(other.messages) == 0 && len(other.violations) == 0 && other.mutedUntil.IsZero() {
				delete(l.senders, id)
			}
		}
	}
	return sanitized, nil
}

func (l *Limiter) pruneStateLocked(st *senderState, now time.Time) {
	maxMsgWindow := l.policy.SustainedWindow
	if l.policy.BurstWindow > maxMsgWindow {
		maxMsgWindow = l.policy.BurstWindow
	}
	if l.policy.DuplicateWindow > maxMsgWindow {
		maxMsgWindow = l.policy.DuplicateWindow
	}
	if maxMsgWindow > 0 {
		cutoff := now.Add(-maxMsgWindow)
		keep := st.messages[:0]
		for _, m := range st.messages {
			if !m.at.Before(cutoff) {
				keep = append(keep, m)
			}
		}
		st.messages = keep
	} else {
		st.messages = nil
	}

	if l.policy.ViolationWindow > 0 {
		vCutoff := now.Add(-l.policy.ViolationWindow)
		keep := st.violations[:0]
		for _, t := range st.violations {
			if !t.Before(vCutoff) {
				keep = append(keep, t)
			}
		}
		st.violations = keep
	} else {
		st.violations = nil
	}

	if !st.mutedUntil.IsZero() && !now.Before(st.mutedUntil) {
		st.mutedUntil = time.Time{}
	}
}

func (l *Limiter) recordViolationLocked(st *senderState, now time.Time) {
	if l.policy.ViolationLimit <= 0 || l.policy.MuteDuration <= 0 {
		return
	}
	st.violations = append(st.violations, now)
	if len(st.violations) >= l.policy.ViolationLimit {
		st.mutedUntil = now.Add(l.policy.MuteDuration)
		st.violations = nil
	}
}
