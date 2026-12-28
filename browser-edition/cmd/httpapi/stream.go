package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	resumeTokenTTL    = 30 * time.Minute
	maxSSEPerSession  = 2
	ssePollInterval   = 500 * time.Millisecond
	sseKeepaliveEvery = 20 * time.Second
	sseWriteTimeout   = 5 * time.Second
)

func loadOrCreateTokenSecret() []byte {
	if raw := strings.TrimSpace(os.Getenv("TRUCO_SESSION_SECRET")); raw != "" {
		sum := sha256.Sum256([]byte(raw))
		return sum[:]
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		panic("entropy source failed")
	}
	return secret
}

func (srv *apiServer) mintResumeToken(sessionID string, now time.Time) string {
	exp := now.Add(resumeTokenTTL).Unix()
	payload := fmt.Sprintf("%s|%d", sessionID, exp)
	payloadB64 := base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, srv.tokenSecret)
	mac.Write([]byte(payloadB64))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payloadB64 + "." + sigB64
}

func (srv *apiServer) verifyResumeToken(token string, now time.Time) (string, bool) {
	token = strings.TrimSpace(token)
	payloadB64, sigB64, ok := strings.Cut(token, ".")
	if !ok || payloadB64 == "" || sigB64 == "" {
		return "", false
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return "", false
	}
	mac := hmac.New(sha256.New, srv.tokenSecret)
	mac.Write([]byte(payloadB64))
	wantSig := mac.Sum(nil)
	if !hmac.Equal(gotSig, wantSig) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return "", false
	}
	sessionID, expStr, ok := strings.Cut(string(raw), "|")
	if !ok || sessionID == "" {
		return "", false
	}
	expUnix, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || now.Unix() > expUnix {
		return "", false
	}
	return sessionID, true
}

func (srv *apiServer) handleResumeSession(body map[string]interface{}) (int, map[string]interface{}) {
	token := strVal(body, "resumeToken", "")
	if token == "" {
		return http.StatusBadRequest, errResult("missing_resume_token", "resumeToken is required")
	}
	sessionID, ok := srv.verifyResumeToken(token, time.Now())
	if !ok {
		return http.StatusNotFound, errResult("resume_expired", "session expired or unavailable")
	}
	bs := srv.store.get(sessionID)
	if bs == nil {
		return http.StatusNotFound, errResult("resume_expired", "session expired or unavailable")
	}
	opts := requestOptions{slim: true}
	var out map[string]interface{}
	if bs.getSpectateCode() != "" {
		out = srv.spectatorResult(bs, opts, false)
	} else {
		out = srv.enrichedRuntimeResult(sessionID, bs, true, opts, false)
	}
	out["sessionId"] = sessionID
	out["resumeToken"] = srv.mintResumeToken(sessionID, time.Now())
	return http.StatusOK, out
}

type sseSub struct {
	ch   chan struct{}
	done chan struct{}
}

func (bs *browserSession) addSSESub() *sseSub {
	sub := &sseSub{
		ch:   make(chan struct{}, 1),
		done: make(chan struct{}),
	}
	bs.subMu.Lock()
	if len(bs.subs) >= maxSSEPerSession {
		// Evict oldest subscription to bound per-session memory/goroutines.
		oldest := bs.subs[0]
		bs.subs = bs.subs[1:]
		close(oldest.done)
	}
	bs.subs = append(bs.subs, sub)
	bs.subMu.Unlock()
	return sub
}

func (bs *browserSession) removeSSESub(sub *sseSub) {
	bs.subMu.Lock()
	for i, s := range bs.subs {
		if s == sub {
			bs.subs = append(bs.subs[:i], bs.subs[i+1:]...)
			break
		}
	}
	bs.subMu.Unlock()
}

func (bs *browserSession) notify() {
	if bs == nil {
		return
	}
	bs.subMu.Lock()
	for _, s := range bs.subs {
		select {
		case s.ch <- struct{}{}:
		default:
		}
	}
	bs.subMu.Unlock()
}

func (bs *browserSession) closeAllSSESubs() {
	if bs == nil {
		return
	}
	bs.subMu.Lock()
	subs := bs.subs
	bs.subs = nil
	bs.subMu.Unlock()
	for _, s := range subs {
		close(s.done)
	}
}

func (srv *apiServer) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, errResult("method_not_allowed", "only GET is allowed"))
		return
	}
	sessionID := strings.TrimSpace(r.Header.Get("X-Session-ID"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(r.URL.Query().Get("session_id"))
	}
	if sessionID == "" {
		writeJSON(w, http.StatusBadRequest, errResult("missing_session_id", "session_id is required"))
		return
	}
	bs := srv.store.get(sessionID)
	if bs == nil {
		writeJSON(w, http.StatusNotFound, errResult("session_not_found", "session not found"))
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, errResult("stream_unsupported", "streaming unsupported"))
		return
	}

	// Use a short per-write deadline instead of clearing deadlines completely,
	// so half-open/backgrounded connections cannot pin goroutines indefinitely.
	rc := http.NewResponseController(w)
	setWriteDeadline := func() {
		_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	}
	setWriteDeadline()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	slim := strings.TrimSpace(r.URL.Query().Get("slim")) != "0"
	lastSentRev := strings.TrimSpace(r.URL.Query().Get("last_rev"))
	opts := requestOptions{slim: slim, lastStateRev: lastSentRev}

	sub := bs.addSSESub()
	defer bs.removeSSESub(sub)

	sendState := func(force bool) bool {
		cur := srv.store.get(sessionID)
		if cur == nil {
			_, _ = fmt.Fprintf(w, "event: closed\ndata: {\"ok\":true,\"sessionClosed\":true}\n\n")
			flusher.Flush()
			return false
		}
		var out map[string]interface{}
		if cur.getSpectateCode() != "" {
			out = srv.spectatorResult(cur, opts, !force)
		} else {
			out = srv.enrichedRuntimeResult(sessionID, cur, true, opts, !force)
		}
		if unchanged, _ := out["unchanged"].(bool); unchanged && !force {
			return true
		}
		if rev, _ := out["rev"].(string); rev != "" {
			lastSentRev = rev
			opts.lastStateRev = rev
		}
		b, err := json.Marshal(out)
		if err != nil {
			return true
		}
		setWriteDeadline()
		if _, err := fmt.Fprintf(w, "event: state\ndata: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	// Send initial frame immediately so clients see state in <1 RTT.
	if !sendState(lastSentRev == "") {
		return
	}

	pollTicker := time.NewTicker(ssePollInterval)
	defer pollTicker.Stop()
	keepalive := time.NewTicker(sseKeepaliveEvery)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.done:
			_, _ = fmt.Fprintf(w, "event: replaced\ndata: {\"ok\":true}\n\n")
			flusher.Flush()
			return
		case <-sub.ch:
			if !sendState(false) {
				return
			}
		case <-pollTicker.C:
			if !sendState(false) {
				return
			}
		case <-keepalive.C:
			setWriteDeadline()
			if _, err := fmt.Fprintf(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
