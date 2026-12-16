package truco

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func jsonResp(status int, body any) *http.Response {
	b, _ := json.Marshal(body)
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(b)),
	}
}

func textResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"text/plain"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestEntropyMixerAllSourcesSuccess(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/randomorg":
				return textResp(http.StatusOK, "0a\n1b\n2c\n3d\nff\n"), nil
			case "/drand":
				return jsonResp(http.StatusOK, map[string]any{
					"round":      12345,
					"randomness": "a87619810b1b41e70a01b8f903cf69977e026f80d9fd5e4c197c298a96c61cfe",
				}), nil
			case "/nist":
				return jsonResp(http.StatusOK, map[string]any{
					"pulse": map[string]any{
						"outputValue": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
					},
				}), nil
			case "/inmetro":
				return jsonResp(http.StatusOK, map[string]any{
					"pulse": map[string]any{
						"localRandomValue": "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
					},
				}), nil
			case "/curby":
				return jsonResp(http.StatusOK, map[string]any{
					"stage": "randomness",
					"randomness": map[string]any{
						"/": map[string]any{
							"bytes": "AQIDBAUGBwgJCgsMDQ4PEA==",
						},
					},
				}), nil
			case "/anu":
				if r.Header.Get("x-api-key") != "anu-secret" {
					return textResp(http.StatusUnauthorized, "unauthorized"), nil
				}
				return jsonResp(http.StatusOK, map[string]any{
					"success": true,
					"data":    []string{"4acd", "629f", "03f1", "5811"},
				}), nil
			case "/outshift":
				if r.Method != http.MethodPost || r.Header.Get("x-id-api-key") != "outshift-secret" {
					return textResp(http.StatusUnauthorized, "unauthorized"), nil
				}
				return jsonResp(http.StatusOK, map[string]any{
					"encoding": "raw",
					"random_numbers": []map[string]string{
						{"hexadecimal": "f1"},
						{"hexadecimal": "a2"},
					},
				}), nil
			default:
				return textResp(http.StatusNotFound, "not found"), nil
			}
		}),
	}

	mixer := NewEntropyMixer(EntropyEndpoints{
		RandomOrgURL:  "https://mock.local/randomorg",
		DrandURL:      "https://mock.local/drand",
		NISTBeaconURL: "https://mock.local/nist",
		InmetroURL:    "https://mock.local/inmetro",
		CURByURL:      "https://mock.local/curby",
		ANUURL:        "https://mock.local/anu",
		ANUAPIKey:     "anu-secret",
		OutshiftURL:   "https://mock.local/outshift",
		OutshiftKey:   "outshift-secret",
	}, client)
	mixer.allowInTests = true

	seed1, used, err := mixer.MixSeed(context.Background())
	if err != nil {
		t.Fatalf("MixSeed() error = %v", err)
	}
	if seed1 == ([32]byte{}) {
		t.Fatalf("expected non-zero seed")
	}

	wantSources := []string{"crypto/rand", "anu-qrng", "curby", "drand", "inmetro", "nist", "outshift-qrng", "random.org"}
	for _, want := range wantSources {
		if !slices.Contains(used, want) {
			t.Errorf("expected source %q in used list %v", want, used)
		}
	}

	seed2, _, err := mixer.MixSeed(context.Background())
	if err != nil {
		t.Fatalf("second MixSeed() error = %v", err)
	}
	if seed1 == seed2 {
		t.Fatalf("expected distinct seeds across calls due to fresh crypto/rand")
	}
}

func TestEntropyMixerPartialFailuresAndTimeout(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/drand":
				return jsonResp(http.StatusOK, map[string]any{
					"randomness": "deadbeefdeadbeefdeadbeefdeadbeef",
				}), nil
			case "/nist":
				return textResp(http.StatusServiceUnavailable, "upstream error"), nil
			case "/slow":
				select {
				case <-r.Context().Done():
					return nil, r.Context().Err()
				case <-time.After(400 * time.Millisecond):
					return textResp(http.StatusOK, "01\n"), nil
				}
			default:
				return textResp(http.StatusNotFound, "not found"), nil
			}
		}),
	}

	mixer := NewEntropyMixer(EntropyEndpoints{
		DrandURL:      "https://mock.local/drand",
		NISTBeaconURL: "https://mock.local/nist",
		RandomOrgURL:  "https://mock.local/slow",
	}, client)
	mixer.allowInTests = true
	mixer.fetchTimeout = 100 * time.Millisecond

	seed, used, err := mixer.MixSeed(context.Background())
	if err != nil {
		t.Fatalf("MixSeed() error = %v", err)
	}
	if seed == ([32]byte{}) {
		t.Fatalf("expected non-zero seed")
	}
	if !slices.Contains(used, "crypto/rand") || !slices.Contains(used, "drand") {
		t.Fatalf("expected crypto/rand and drand in %v", used)
	}
	if slices.Contains(used, "nist") || slices.Contains(used, "random.org") {
		t.Fatalf("did not expect failed/slow sources in %v", used)
	}
}

func TestEntropyMixerOfflineEnvFallback(t *testing.T) {
	var hits atomic.Int32
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hits.Add(1)
			return textResp(http.StatusOK, "aa\n"), nil
		}),
	}

	t.Setenv("TRUCO_OFFLINE_RNG", "1")
	mixer := NewEntropyMixer(EntropyEndpoints{
		RandomOrgURL: "https://mock.local/randomorg",
	}, client)
	mixer.allowInTests = true

	seed, used, err := mixer.MixSeed(context.Background())
	if err != nil {
		t.Fatalf("MixSeed() error = %v", err)
	}
	if seed == ([32]byte{}) {
		t.Fatalf("expected non-zero fallback seed")
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests when TRUCO_OFFLINE_RNG=1, got %d", hits.Load())
	}
	if !slices.Equal(used, []string{"crypto/rand"}) {
		t.Fatalf("expected only [crypto/rand], got %v", used)
	}
}

func TestGameLogsEntropyAndPreservesSeededDeterminism(t *testing.T) {
	g1, err := NewGameWithSeed([]string{"A", "B"}, []bool{false, false}, 42, 99)
	if err != nil {
		t.Fatalf("NewGameWithSeed g1: %v", err)
	}
	g2, err := NewGameWithSeed([]string{"A", "B"}, []bool{false, false}, 42, 99)
	if err != nil {
		t.Fatalf("NewGameWithSeed g2: %v", err)
	}

	s1 := g1.AuthoritativeSnapshot()
	s2 := g2.AuthoritativeSnapshot()
	if s1.CurrentHand.Vira != s2.CurrentHand.Vira {
		t.Fatalf("seeded games diverged: %v vs %v", s1.CurrentHand.Vira, s2.CurrentHand.Vira)
	}

	live, err := NewGame([]string{"A", "B"}, []bool{false, false})
	if err != nil {
		t.Fatalf("NewGame: %v", err)
	}
	snap := live.Snapshot(0)
	foundEntropyLog := false
	for _, entry := range snap.Logs {
		if strings.Contains(entry, "Entropia: ChaCha8+HKDF-SHA256") {
			foundEntropyLog = true
			break
		}
	}
	if !foundEntropyLog {
		t.Fatalf("expected entropy log in game logs, got %v", snap.Logs)
	}
}
