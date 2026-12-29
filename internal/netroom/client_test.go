package netroom

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNetRoomHostJoinSSEAndActions(t *testing.T) {
	var mu sync.Mutex
	var lastAction string
	var gotCode string
	var gotCard int = -1
	sseReady := make(chan struct{}, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/createSession", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"sessionId":   "SID1",
			"resumeToken": "TOK1",
		})
	})
	mux.HandleFunc("/api/setLocale", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "mode": "idle"})
	})
	mux.HandleFunc("/api/startOnlineHost", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"rev":     "rev1",
			"mode":    "host_lobby",
			"variant": "mineiro",
			"session": map[string]any{
				"roomCode":     "K7M9P2",
				"assignedSeat": 0,
				"hostSeat":     0,
				"numPlayers":   2,
				"slots":        []string{"Ana", ""},
				"connected":    []bool{true, false},
				"started":      false,
			},
		})
	})
	mux.HandleFunc("/api/joinOnline", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		gotCode, _ = body["code"].(string)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"rev":     "rev2",
			"mode":    "client_lobby",
			"variant": "mineiro",
			"session": map[string]any{
				"assignedSeat": 1,
				"hostSeat":     0,
				"numPlayers":   2,
				"slots":        []string{"Ana", "Beto"},
				"connected":    []bool{true, true},
				"started":      false,
			},
		})
	})
	mux.HandleFunc("/api/play", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		lastAction = "play"
		if n, ok := body["cardIndex"].(float64); ok {
			gotCard = int(n)
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "rev": "rev3", "mode": "client_match"})
	})
	mux.HandleFunc("/api/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		payload := `{"ok":true,"rev":"rev4","mode":"host_match","variant":"mineiro","session":{"roomCode":"K7M9P2","assignedSeat":0,"hostSeat":0,"numPlayers":2,"slots":["Ana","Beto"],"connected":[true,true],"started":true}}`
		fmt.Fprintf(w, "event: state\ndata: %s\n\n", payload)
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case sseReady <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	})
	mux.HandleFunc("/api/closeSession", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	cli := NewClient(ts.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	code, shareURL, u, err := cli.HostRoom(ctx, "Ana", 2, "mineiro")
	if err != nil {
		t.Fatalf("HostRoom: %v", err)
	}
	if code != "K7M9P2" || !strings.Contains(shareURL, "?convite=K7M9P2") || u.Variant != "mineiro" {
		t.Fatalf("unexpected HostRoom result: code=%q share=%q variant=%q", code, shareURL, u.Variant)
	}

	if _, err := cli.JoinRoom(ctx, ts.URL+"/?convite=K7M9P2#anfitriao=Ana", "Beto", "auto"); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}
	mu.Lock()
	if gotCode != "K7M9P2" {
		mu.Unlock()
		t.Fatalf("JoinRoom code=%q want K7M9P2", gotCode)
	}
	mu.Unlock()

	if _, err := cli.Play(ctx, 1, false); err != nil {
		t.Fatalf("Play: %v", err)
	}
	mu.Lock()
	if lastAction != "play" || gotCard != 1 {
		mu.Unlock()
		t.Fatalf("Play action=%q card=%d", lastAction, gotCard)
	}
	mu.Unlock()

	cli.StartStream(ctx)
	select {
	case <-sseReady:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE stream never sent initial event")
	}
	deadline := time.After(2 * time.Second)
	gotSSE := false
	for !gotSSE {
		select {
		case up := <-cli.Updates():
			if up.Mode == "host_match" && up.Started {
				gotSSE = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for SSE host_match update")
		}
	}

	if err := cli.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
