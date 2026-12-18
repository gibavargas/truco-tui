//go:build js && wasm

package main

import "testing"

// Keeps the browser-local solo engine on the same seat names as the server
// (browser-edition/cmd/httpapi.offlinePlayers, test of the same name there).
func TestOfflinePlayersUseFriendlyAndOpponentCPUNames(t *testing.T) {
	names2, cpus2 := offlinePlayers("Joao", 2)
	want2 := []string{"Joao", "CPU-adv-1"}
	if len(names2) != len(want2) || len(cpus2) != len(want2) {
		t.Fatalf("2p len mismatch: names=%v cpus=%v", names2, cpus2)
	}
	for i := range want2 {
		if names2[i] != want2[i] {
			t.Fatalf("2p names[%d] = %q, want %q", i, names2[i], want2[i])
		}
	}

	names4, cpus4 := offlinePlayers("  Joao  ", 4)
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

	blank, _ := offlinePlayers("", 2)
	if got := blank[0]; got != "Voce" {
		t.Fatalf("empty name fallback = %q, want Voce", got)
	}
}
