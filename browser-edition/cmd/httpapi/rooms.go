package main

import (
	"crypto/rand"
	"math/big"
	"strings"
	"sync"
	"time"
)

const (
	// Unambiguous 32-character alphabet (no 0/O, 1/I). 32^6 = 1,073,741,824 codes.
	roomCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	roomCodeLength   = 6

	roomJoinLimitPerSession = 20
	roomJoinLimitPerIP      = 120
	roomJoinRateWindow      = time.Minute
)

type roomEntry struct {
	hostSessionID string
	rawInviteKey  string
	isPrimary     bool
	createdAt     time.Time
}

type roomRateWindow struct {
	start time.Time
	count int
}

// roomRegistry maps short 6-character human-friendly room codes to internal
// host sessions and their inproc invite keys. Raw invite keys never leave
// the server; clients only ever see and submit 6-character codes over HTTPS.
type roomRegistry struct {
	mu          sync.Mutex
	codeToEntry map[string]*roomEntry
	hostToCodes map[string][]string
	joinRates   map[string]*roomRateWindow
	now         func() time.Time
}

func newRoomRegistry() *roomRegistry {
	return &roomRegistry{
		codeToEntry: map[string]*roomEntry{},
		hostToCodes: map[string][]string{},
		joinRates:   map[string]*roomRateWindow{},
		now:         time.Now,
	}
}

func normalizeRoomCode(raw string) string {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	if len(cleaned) != roomCodeLength {
		return ""
	}
	for i := 0; i < len(cleaned); i++ {
		if !strings.ContainsRune(roomCodeAlphabet, rune(cleaned[i])) {
			return ""
		}
	}
	return cleaned
}

func generateRoomCodeLocked(existing map[string]*roomEntry) string {
	alphaLen := big.NewInt(int64(len(roomCodeAlphabet)))
	for attempt := 0; attempt < 64; attempt++ {
		var b strings.Builder
		b.Grow(roomCodeLength)
		for i := 0; i < roomCodeLength; i++ {
			n, err := rand.Int(rand.Reader, alphaLen)
			if err != nil {
				panic("entropy source failed")
			}
			b.WriteByte(roomCodeAlphabet[n.Int64()])
		}
		code := b.String()
		if _, exists := existing[code]; !exists {
			return code
		}
	}
	panic("failed to generate unique room code")
}

func (rr *roomRegistry) registerHostRoom(hostSessionID, rawInviteKey string) string {
	hostSessionID = strings.TrimSpace(hostSessionID)
	rawInviteKey = strings.TrimSpace(rawInviteKey)
	if hostSessionID == "" || rawInviteKey == "" {
		return ""
	}
	rr.mu.Lock()
	defer rr.mu.Unlock()
	// Remove any previous codes owned by this host session.
	rr.removeHostLocked(hostSessionID)
	code := generateRoomCodeLocked(rr.codeToEntry)
	rr.codeToEntry[code] = &roomEntry{
		hostSessionID: hostSessionID,
		rawInviteKey:  rawInviteKey,
		isPrimary:     true,
		createdAt:     rr.now(),
	}
	rr.hostToCodes[hostSessionID] = []string{code}
	return code
}

func (rr *roomRegistry) registerReplacementCode(hostSessionID, rawInviteKey string) string {
	hostSessionID = strings.TrimSpace(hostSessionID)
	rawInviteKey = strings.TrimSpace(rawInviteKey)
	if hostSessionID == "" || rawInviteKey == "" {
		return ""
	}
	rr.mu.Lock()
	defer rr.mu.Unlock()
	for _, existingCode := range rr.hostToCodes[hostSessionID] {
		if entry := rr.codeToEntry[existingCode]; entry != nil && entry.rawInviteKey == rawInviteKey {
			return existingCode
		}
	}
	code := generateRoomCodeLocked(rr.codeToEntry)
	rr.codeToEntry[code] = &roomEntry{
		hostSessionID: hostSessionID,
		rawInviteKey:  rawInviteKey,
		isPrimary:     false,
		createdAt:     rr.now(),
	}
	rr.hostToCodes[hostSessionID] = append(rr.hostToCodes[hostSessionID], code)
	return code
}

func (rr *roomRegistry) primaryCode(hostSessionID string) string {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	codes := rr.hostToCodes[strings.TrimSpace(hostSessionID)]
	for _, code := range codes {
		if entry := rr.codeToEntry[code]; entry != nil && entry.isPrimary {
			return code
		}
	}
	return ""
}

func (rr *roomRegistry) resolve(raw string) (hostSessionID, rawInviteKey string, ok bool) {
	code := normalizeRoomCode(raw)
	if code == "" {
		return "", "", false
	}
	rr.mu.Lock()
	defer rr.mu.Unlock()
	entry := rr.codeToEntry[code]
	if entry == nil {
		return "", "", false
	}
	return entry.hostSessionID, entry.rawInviteKey, true
}

func (rr *roomRegistry) removeHost(hostSessionID string) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	rr.removeHostLocked(strings.TrimSpace(hostSessionID))
}

func (rr *roomRegistry) removeHostLocked(hostSessionID string) {
	if hostSessionID == "" {
		return
	}
	for _, code := range rr.hostToCodes[hostSessionID] {
		delete(rr.codeToEntry, code)
	}
	delete(rr.hostToCodes, hostSessionID)
}

func (rr *roomRegistry) allowJoin(sessionID, ip string) bool {
	now := rr.now()
	rr.mu.Lock()
	defer rr.mu.Unlock()
	// Lazy sweep of stale windows.
	if len(rr.joinRates) > 1024 {
		for k, w := range rr.joinRates {
			if now.Sub(w.start) >= roomJoinRateWindow {
				delete(rr.joinRates, k)
			}
		}
	}
	check := func(key string, limit int) bool {
		if key == "" {
			return true
		}
		w := rr.joinRates[key]
		if w == nil || now.Sub(w.start) >= roomJoinRateWindow {
			rr.joinRates[key] = &roomRateWindow{start: now, count: 1}
			return true
		}
		if w.count >= limit {
			return false
		}
		w.count++
		return true
	}
	if !check("s:"+strings.TrimSpace(sessionID), roomJoinLimitPerSession) {
		return false
	}
	if ip := strings.TrimSpace(ip); ip != "" && !check("ip:"+ip, roomJoinLimitPerIP) {
		return false
	}
	return true
}
