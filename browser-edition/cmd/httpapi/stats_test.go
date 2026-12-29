package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPingIncludesBuildStamp(t *testing.T) {
	origCommit, origTime := buildCommit, buildTime
	t.Cleanup(func() {
		buildCommit = origCommit
		buildTime = origTime
	})
	buildCommit = "abc1234"
	buildTime = "2026-12-29T14:00:00Z"

	srv := newAPIServer()
	handler := withGzip(srv)

	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/ping status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want empty", got)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode /api/ping: %v", err)
	}
	if payload["ok"] != true {
		t.Fatalf("ok = %v, want true", payload["ok"])
	}
	if payload["commit"] != "abc1234" {
		t.Fatalf("commit = %v, want abc1234", payload["commit"])
	}
	if payload["buildTime"] != "2026-12-29T14:00:00Z" {
		t.Fatalf("buildTime = %v, want 2026-12-29T14:00:00Z", payload["buildTime"])
	}
}

func TestClassifyOriginBucket(t *testing.T) {
	cases := []struct {
		referer string
		host    string
		want    string
	}{
		{"", "truco.jvguidi.com.br", "direct"},
		{"https://truco.jvguidi.com.br/#como-jogar", "truco.jvguidi.com.br", "direct"},
		{"http://127.0.0.1:9090/", "127.0.0.1:9090", "direct"},
		{"https://www.google.com.br/search?q=truco+paulista", "truco.jvguidi.com.br", "search"},
		{"https://duckduckgo.com/?q=truco", "truco.jvguidi.com.br", "search"},
		{"https://web.whatsapp.com/", "truco.jvguidi.com.br", "social"},
		{"https://t.co/xyz", "truco.jvguidi.com.br", "social"},
		{"https://github.com/gibavargas/truco-tui", "truco.jvguidi.com.br", "github"},
		{"https://example.org/blog/post?user=secret", "truco.jvguidi.com.br", "other"},
	}
	for _, tc := range cases {
		if got := classifyOriginBucket(tc.referer, tc.host); got != tc.want {
			t.Errorf("classifyOriginBucket(%q, %q) = %q, want %q", tc.referer, tc.host, got, tc.want)
		}
	}
}

func TestStatsAggregateMatchLifecycleWithoutPII(t *testing.T) {
	srv := newAPIServer()

	// Create session arriving from Google search.
	createReq := httptest.NewRequest(http.MethodPost, "/api/createSession", strings.NewReader(`{}`))
	createReq.Host = "truco.jvguidi.com.br"
	createReq.Header.Set("Referer", "https://www.google.com.br/search?q=jogar+truco+online&secret_param=123")
	createW := httptest.NewRecorder()
	srv.ServeHTTP(createW, createReq)
	if createW.Code != http.StatusOK {
		t.Fatalf("createSession status = %d", createW.Code)
	}
	var createRes map[string]interface{}
	if err := json.Unmarshal(createW.Body.Bytes(), &createRes); err != nil {
		t.Fatalf("decode createSession: %v", err)
	}
	sid := createRes["sessionId"].(string)

	// Start solo mineiro 2p match.
	res := postAction(t, srv, "startGame", sid, map[string]interface{}{
		"name":       "JogadorSecreto",
		"numPlayers": 2,
		"variant":    "mineiro",
	})
	if res["ok"] != true {
		t.Fatalf("startGame failed: %v", res)
	}

	// Play until match completes (autoCpuLoopTick + legal plays/accepts/newHand).
	finished := false
	var lastActions map[string]interface{}
	var lastMatch map[string]interface{}
	var lastRes map[string]interface{}
	for step := 0; step < 900; step++ {
		snapRes := postAction(t, srv, "snapshot", sid, nil)
		bundle := snapRes["bundle"].(map[string]interface{})
		match, _ := bundle["match"].(map[string]interface{})
		if match == nil {
			break
		}
		lastMatch = match
		if mf, _ := match["MatchFinished"].(bool); mf {
			finished = true
			break
		}
		ui, _ := bundle["ui"].(map[string]interface{})
		actions, _ := ui["actions"].(map[string]interface{})
		lastActions = actions
		hand, _ := match["CurrentHand"].(map[string]interface{})
		handFinished, _ := hand["Finished"].(bool)
		maoDeOnze, _ := hand["MaoDeOnzePending"].(bool)
		mustRespond, _ := actions["must_respond"].(bool)
		canAccept, _ := actions["can_accept"].(bool)
		canPlay, _ := actions["can_play_card"].(bool)
		canNewHand, _ := actions["can_new_hand"].(bool)
		if (maoDeOnze || mustRespond) && canAccept {
			lastRes = postAction(t, srv, "accept", sid, nil)
		} else if canPlay {
			lastRes = postAction(t, srv, "play", sid, map[string]interface{}{"cardIndex": 0})
		} else if handFinished && canNewHand {
			lastRes = postAction(t, srv, "newHand", sid, nil)
		} else {
			lastRes = postAction(t, srv, "autoCpuLoopTick", sid, nil)
		}
	}
	if !finished {
		t.Fatalf("solo match did not finish within step budget; actions=%+v points=%+v hand=%+v lastResErr=%v",
			lastActions, lastMatch["MatchPoints"], lastMatch["CurrentHand"], lastRes["error"])
	}

	// Repeated snapshots after match end must NOT double-count completion.
	_ = postAction(t, srv, "snapshot", sid, nil)
	_ = postAction(t, srv, "pollEvents", sid, nil)

	// Query GET /api/stats.
	statsReq := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	statsW := httptest.NewRecorder()
	srv.ServeHTTP(statsW, statsReq)
	if statsW.Code != http.StatusOK {
		t.Fatalf("GET /api/stats status = %d, want 200", statsW.Code)
	}
	rawBody := statsW.Body.String()
	// Verify zero PII or raw referrer leakage.
	for _, forbidden := range []string{"JogadorSecreto", sid, "secret_param", "google.com"} {
		if strings.Contains(rawBody, forbidden) {
			t.Errorf("/api/stats leaked sensitive string %q in %s", forbidden, rawBody)
		}
	}

	var stats map[string]interface{}
	if err := json.Unmarshal(statsW.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode /api/stats: %v", err)
	}
	if stats["matchesStarted"] != float64(1) {
		t.Errorf("matchesStarted = %v, want 1", stats["matchesStarted"])
	}
	if stats["matchesCompleted"] != float64(1) {
		t.Errorf("matchesCompleted = %v, want 1", stats["matchesCompleted"])
	}
	byVariant := stats["byVariant"].(map[string]interface{})
	if byVariant["mineiro"] != float64(1) {
		t.Errorf("byVariant[mineiro] = %v, want 1", byVariant["mineiro"])
	}
	origins := stats["origins"].(map[string]interface{})
	if origins["search"] != float64(1) {
		t.Errorf("origins[search] = %v, want 1", origins["search"])
	}
}
