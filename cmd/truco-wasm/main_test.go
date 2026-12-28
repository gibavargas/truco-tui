//go:build js && wasm

package main

import (
	"encoding/json"
	"errors"
	"syscall/js"
	"testing"

	"truco-tui/internal/truco"
)

// Keeps the browser-local solo engine on the same seat names as the server
// (browser-edition/cmd/httpapi.offlinePlayers, test of the same name there).
func TestOfflinePlayersUseFriendlyAndOpponentCPUNames(t *testing.T) {
	names2, cpus2 := offlinePlayers("Joao", 2, "pt-BR")
	want2 := []string{"Joao", "CPU-adv-1"}
	if len(names2) != len(want2) || len(cpus2) != len(want2) {
		t.Fatalf("2p len mismatch: names=%v cpus=%v", names2, cpus2)
	}
	for i := range want2 {
		if names2[i] != want2[i] {
			t.Fatalf("2p names[%d] = %q, want %q", i, names2[i], want2[i])
		}
	}

	names4, cpus4 := offlinePlayers("  Joao  ", 4, "pt-BR")
	want4 := []string{"Joao", "CPU-adv-1", "CPU-amiga", "CPU-adv-2"}
	if len(names4) != len(want4) || len(cpus4) != len(want4) {
		t.Fatalf("4p len mismatch: names=%v cpus=%v", names4, cpus4)
	}
	for i := range want4 {
		if names4[i] != want4[i] {
			t.Fatalf("4p names[%d] = %q, want %q", i, names4[i], want4[i])
		}
	}
	if cpus4[0] || !cpus4[1] || !cpus4[2] || !cpus4[3] {
		t.Fatalf("4p cpu flags = %v, want [false true true true]", cpus4)
	}

	blank, _ := offlinePlayers("", 2, "pt-BR")
	if got := blank[0]; got != "Voce" {
		t.Fatalf("empty name fallback = %q, want Voce", got)
	}
}

// Mirrors httpapi.TestOfflinePlayersLocalizedNames: seat names follow the
// session locale (the CPU seat is the chat author).
func TestOfflinePlayersLocalizedNames(t *testing.T) {
	namesEN, _ := offlinePlayers("", 4, "en-US")
	wantEN := []string{"You", "CPU-opp-1", "CPU-partner", "CPU-opp-2"}
	for i, want := range wantEN {
		if namesEN[i] != want {
			t.Errorf("en-US seat %d = %q, want %q", i, namesEN[i], want)
		}
	}
	namesPT, _ := offlinePlayers("", 4, "pt-BR")
	wantPT := []string{"Voce", "CPU-adv-1", "CPU-amiga", "CPU-adv-2"}
	for i, want := range wantPT {
		if namesPT[i] != want {
			t.Errorf("pt-BR seat %d = %q, want %q", i, namesPT[i], want)
		}
	}
}

// The bridge must apply the locale the page set with setLocale to the seat
// names of a solo match started afterwards (default pt-BR after init).
func TestStartGameUsesSessionLocaleForSeatNames(t *testing.T) {
	defer closeGame(js.Undefined(), nil)
	names := func(res map[string]any) []string {
		out := []string{}
		for _, p := range dig(t, res, "bundle", "match", "Players").([]any) {
			out = append(out, dig(t, map[string]any{"p": p}, "p", "Name").(string))
		}
		return out
	}

	initGame(js.Undefined(), nil)
	started := dispatchJSON(t, "startGame", `{"name":"","numPlayers":4}`)
	if got, want := names(started), []string{"Voce", "CPU-adv-1", "CPU-amiga", "CPU-adv-2"}; !namesEq(got, want) {
		t.Fatalf("default locale names = %v, want %v", got, want)
	}

	if got := dispatchJSON(t, "setLocale", `{"locale":"en-US"}`); got["ok"] != true {
		t.Fatalf("setLocale(en-US) failed: %v", got["error"])
	}
	started = dispatchJSON(t, "startGame", `{"name":"","numPlayers":4}`)
	if got, want := names(started), []string{"You", "CPU-opp-1", "CPU-partner", "CPU-opp-2"}; !namesEq(got, want) {
		t.Fatalf("en-US names = %v, want %v", got, want)
	}
	started = dispatchJSON(t, "startGame", `{"name":"Joao","numPlayers":2}`)
	if got, want := names(started), []string{"Joao", "CPU-opp-1"}; !namesEq(got, want) {
		t.Fatalf("en-US 2p names = %v, want %v", got, want)
	}

	if got := dispatchJSON(t, "setLocale", `{"locale":"pt-BR"}`); got["ok"] != true {
		t.Fatalf("setLocale(pt-BR) failed: %v", got["error"])
	}
	started = dispatchJSON(t, "startGame", `{"name":"","numPlayers":2}`)
	if got, want := names(started), []string{"Voce", "CPU-adv-1"}; !namesEq(got, want) {
		t.Fatalf("pt-BR names after switching back = %v, want %v", got, want)
	}
}

func namesEq(a, b []string) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// dispatchJSON drives the bridge the way the page does and decodes the JSON
// the browser would receive, so the test sees exactly the contract the
// client reads (bundle.variant, bundle.match, error_code).
func dispatchJSON(t *testing.T, action, payloadJSON string) map[string]any {
	t.Helper()
	raw, ok := dispatch(js.Undefined(), []js.Value{js.ValueOf(action), js.ValueOf(payloadJSON)}).(string)
	if !ok {
		t.Fatalf("dispatch(%s) did not return a JSON string", action)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("dispatch(%s) returned invalid JSON %q: %v", action, raw, err)
	}
	return out
}

func dig(t *testing.T, node map[string]any, path ...string) any {
	t.Helper()
	var cur any = node
	for _, key := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("path %v: %q is not an object (%T)", path, key, cur)
		}
		cur = m[key]
	}
	return cur
}

// The browser's solo startGame always goes through this bridge, so the
// Paulista/Mineiro selector only works offline if the variant reaches the
// engine here exactly as on the server (httpapi startGame →
// appcore.NewOfflineGamePayload.Variant → truco.NewGameWithVariant).
func TestStartGameAppliesVariant(t *testing.T) {
	defer closeGame(js.Undefined(), nil)

	initGame(js.Undefined(), nil)
	if got := bundle().Variant; got != string(truco.VariantPaulista) {
		t.Fatalf("idle bundle variant = %q, want paulista", got)
	}

	// Mineiro: fixed manilhas, no vira, hand worth 2 — on the bundle and
	// inside the match snapshot (the table UI follows match.Variant).
	started := dispatchJSON(t, "startGame", `{"name":"Joao","numPlayers":2,"variant":"mineiro"}`)
	if started["ok"] != true {
		t.Fatalf("startGame(mineiro) failed: %v", started["error"])
	}
	if got := dig(t, started, "bundle", "variant"); got != "mineiro" {
		t.Fatalf("bundle.variant = %v, want mineiro", got)
	}
	if got := dig(t, started, "bundle", "match", "Variant"); got != "mineiro" {
		t.Fatalf("match.Variant = %v, want mineiro", got)
	}
	if got := dig(t, started, "bundle", "match", "CurrentHand", "Stake"); got != float64(2) {
		t.Fatalf("mineiro CurrentHand.Stake = %v, want 2", got)
	}
	if got := dig(t, started, "bundle", "match", "CurrentHand", "Vira", "Rank"); got != "" {
		t.Fatalf("mineiro Vira.Rank = %v, want empty (no vira)", got)
	}
	if got := dispatchJSON(t, "snapshot", ""); dig(t, got, "bundle", "variant") != "mineiro" {
		t.Fatalf("snapshot after mineiro start: bundle.variant = %v, want mineiro", dig(t, got, "bundle", "variant"))
	}

	// Paulista stays the default when the field is absent, empty or null.
	for _, payload := range []string{
		`{"name":"Joao","numPlayers":4}`,
		`{"name":"Joao","numPlayers":4,"variant":""}`,
		`{"name":"Joao","numPlayers":4,"variant":null}`,
		`{"name":"Joao","numPlayers":4,"variant":"Paulista"}`,
	} {
		got := dispatchJSON(t, "startGame", payload)
		if got["ok"] != true {
			t.Fatalf("startGame(%s) failed: %v", payload, got["error"])
		}
		if v := dig(t, got, "bundle", "variant"); v != "paulista" {
			t.Fatalf("startGame(%s): bundle.variant = %v, want paulista", payload, v)
		}
		if v := dig(t, got, "bundle", "match", "Variant"); v != "paulista" {
			t.Fatalf("startGame(%s): match.Variant = %v, want paulista", payload, v)
		}
		if s := dig(t, got, "bundle", "match", "CurrentHand", "Stake"); s != float64(1) {
			t.Fatalf("startGame(%s): CurrentHand.Stake = %v, want 1", payload, s)
		}
		if r := dig(t, got, "bundle", "match", "CurrentHand", "Vira", "Rank"); r == "" {
			t.Fatalf("startGame(%s): Vira.Rank is empty, want the turned-up vira", payload)
		}
	}

	// The server trims and lower-cases before validating.
	if got := dispatchJSON(t, "startGame", `{"name":"Joao","numPlayers":2,"variant":" Mineiro "}`); dig(t, got, "bundle", "match", "Variant") != "mineiro" {
		t.Fatalf(`startGame(" Mineiro "): match.Variant = %v, want mineiro`, dig(t, got, "bundle", "match", "Variant"))
	}

	// Unknown or non-string variants fail with the server's error code and
	// leave the match in progress untouched.
	before := game
	for _, payload := range []string{`{"variant":"carioca"}`, `{"variant":3}`} {
		got := dispatchJSON(t, "startGame", payload)
		if got["ok"] != false {
			t.Fatalf("startGame(%s) = ok, want failure", payload)
		}
		if code := got["error_code"]; code != "invalid_variant" {
			t.Fatalf("startGame(%s): error_code = %v, want invalid_variant", payload, code)
		}
	}
	if game == nil || game != before {
		t.Fatalf("a rejected variant replaced the running match")
	}
	_, err := parseVariant(map[string]any{"variant": "carioca"})
	if !errors.Is(err, errInvalidVariant) {
		t.Fatalf("parseVariant(carioca) error = %v, want one wrapping errInvalidVariant", err)
	}

	// Closing the session goes back to paulista, like the server's reset.
	if got := dispatchJSON(t, "closeSession", ""); got["sessionClosed"] != true {
		t.Fatalf("closeSession: sessionClosed = %v, want true", got["sessionClosed"])
	}
	if got := bundle().Variant; got != string(truco.VariantPaulista) {
		t.Fatalf("bundle variant after closeSession = %q, want paulista", got)
	}
}

func TestSendChatBlocksMultilingualAbuseInWasm(t *testing.T) {
	defer closeGame(js.Undefined(), nil)
	initGame(js.Undefined(), nil)
	if started := dispatchJSON(t, "startGame", `{"name":"Joao","numPlayers":4}`); started["ok"] != true {
		t.Fatalf("startGame failed: %v", started["error"])
	}

	if okRes := dispatchJSON(t, "sendChat", `{"message":"Boa mão, parceiro!"}`); okRes["ok"] != true {
		t.Fatalf("benign chat rejected in wasm: %v", okRes["error"])
	}

	for _, abusive := range []string{
		`{"message":"vai tomar no cu"}`,
		`{"message":"@$$h073"}`,
		`{"message":"eres un gilipollas"}`,
		`{"message":"ты блять"}`,
		`{"message":"你这个傻逼"}`,
	} {
		res := dispatchJSON(t, "sendChat", abusive)
		if res["ok"] != false {
			t.Fatalf("expected wasm sendChat(%s) to be rejected", abusive)
		}
		if res["error_code"] != "send_chat_failed" {
			t.Fatalf("sendChat(%s): error_code = %v, want send_chat_failed", abusive, res["error_code"])
		}
	}
}

func TestExpansionCPUProfileSignalAndRematch(t *testing.T) {
	defer closeGame(js.Undefined(), nil)
	initGame(js.Undefined(), nil)

	// Invalid cpuProfile fails cleanly with invalid_cpu_profile
	bad := dispatchJSON(t, "startGame", `{"name":"Ana","numPlayers":4,"cpuProfile":"invalido"}`)
	if bad["ok"] != false || bad["error_code"] != "invalid_cpu_profile" {
		t.Fatalf("expected invalid_cpu_profile, got %+v", bad)
	}

	// Valid mineiro + mestre 4p
	ok := dispatchJSON(t, "startGame", `{"name":"Ana","numPlayers":4,"variant":"mineiro","cpuProfile":"mestre"}`)
	if ok["ok"] != true {
		t.Fatalf("startGame failed: %+v", ok)
	}
	if got := dig(t, ok, "bundle", "match", "CPUProfile"); got != "mestre" {
		t.Fatalf("CPUProfile = %v, want mestre", got)
	}
	if got := dig(t, ok, "bundle", "ui", "actions", "can_send_signal"); got != true {
		t.Fatalf("expected can_send_signal=true in 4p active hand, got %v", got)
	}

	// Signal in 4p succeeds and emits partner_signal event
	sig := dispatchJSON(t, "sendSignal", `{"signal":"zap"}`)
	if sig["ok"] != true {
		t.Fatalf("sendSignal failed: %+v", sig)
	}
	found := false
	if evs, ok := sig["events"].([]any); ok {
		for _, e := range evs {
			if m, ok := e.(map[string]any); ok && m["kind"] == "partner_signal" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("expected partner_signal event in %+v", sig["events"])
	}

	// Rematch preserves variant, CPUProfile, and Series object
	rem := dispatchJSON(t, "requestRematch", `{}`)
	if rem["ok"] != true {
		t.Fatalf("requestRematch failed: %+v", rem)
	}
	if got := dig(t, rem, "bundle", "match", "CPUProfile"); got != "mestre" {
		t.Fatalf("rematch CPUProfile = %v, want mestre", got)
	}
	if got := dig(t, rem, "bundle", "variant"); got != "mineiro" {
		t.Fatalf("rematch variant = %v, want mineiro", got)
	}
	if rem["bundle"].(map[string]any)["series"] == nil {
		t.Fatalf("expected series object on rematch bundle")
	}

	// 2p rejects signals
	ok2 := dispatchJSON(t, "startGame", `{"name":"Ana","numPlayers":2,"variant":"paulista"}`)
	if ok2["ok"] != true {
		t.Fatalf("startGame 2p failed: %+v", ok2)
	}
	sig2 := dispatchJSON(t, "sendSignal", `{"signal":"zap"}`)
	if sig2["ok"] != false || sig2["error_code"] != "signal_failed" {
		t.Fatalf("expected signal_failed in 2p, got %+v", sig2)
	}
}
