//go:build cgo

package truco

import "testing"

// TestCppEngineABIMatches fails loudly when the linked libtruco_ai.so was not
// built from this package's TrucoAIState layout. A stale library reads shifted
// fields and segfaults inside truco_ai_decide (issue #348); CI builds the
// library from the same tree, so this must always hold there.
func TestCppEngineABIMatches(t *testing.T) {
	libVer, libSize, bindVer, bindSize := engineABIInfo()
	if !cppEngineABI {
		t.Fatalf("libtruco_ai ABI mismatch (library v%d/%d bytes, binding v%d/%d bytes): rebuild with `make -C native/ai-engine`",
			libVer, libSize, bindVer, bindSize)
	}
	if bindSize <= 0 {
		t.Fatalf("binding sizeof(TrucoAIState) = %d", bindSize)
	}
}

// TestStaleEngineFallsBackToGoHeuristic pins the contract DecideCPUActionCpp
// relies on: it must return a legal action with either engine, and when the
// native one is refused the personality name must say so (no panic, no cgo
// call into a mismatched library).
func TestStaleEngineFallsBackToGoHeuristic(t *testing.T) {
	g, err := NewGame([]string{"P1", "P2"}, []bool{false, false})
	if err != nil {
		t.Fatalf("NewGame() error = %v", err)
	}
	action := DecideCPUActionCpp(g, 0)
	if action.Kind == "" {
		t.Fatalf("DecideCPUActionCpp returned an empty action (cppEngineABI=%v)", cppEngineABI)
	}
	if !cppEngineABI && CPUPersonalityName(1) != "Go heuristic (stale libtruco_ai)" {
		t.Fatalf("stale engine must be reported in the personality name, got %q", CPUPersonalityName(1))
	}
	if cppEngineABI && CPUPersonalityName(1) == "" {
		t.Fatalf("engine personality name is empty")
	}
}
