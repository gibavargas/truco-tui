package main

import (
	"encoding/json"
	"testing"

	"truco-tui/internal/appcore"
)

func TestVersionsJSONMatchesRuntimeContract(t *testing.T) {
	var versions appcore.CoreVersions
	if err := json.Unmarshal([]byte(consumeCString(versionsJSON())), &versions); err != nil {
		t.Fatalf("unmarshal versions: %v", err)
	}
	if versions.CoreAPIVersion != appcore.CoreAPIVersion {
		t.Fatalf("core_api_version = %d, want %d", versions.CoreAPIVersion, appcore.CoreAPIVersion)
	}
	if versions.SnapshotSchema != appcore.SnapshotSchemaMajor {
		t.Fatalf("snapshot_schema_version = %d, want %d", versions.SnapshotSchema, appcore.SnapshotSchemaMajor)
	}
}

func TestDispatchIntentJSONErrors(t *testing.T) {
	handle := createRuntimeHandle()
	defer destroyRuntimeHandle(handle)

	tests := []struct {
		name    string
		handle  uintptr
		payload string
		want    string
	}{
		{
			name:    "invalid json",
			handle:  handle,
			payload: "{invalid",
			want:    "invalid_json",
		},
		{
			name:    "invalid handle",
			handle:  999,
			payload: `{"kind": "PlayCard"}`,
			want:    "invalid_handle",
		},
		{
			name:    "unknown intent forwards runtime error code",
			handle:  handle,
			payload: `{"kind": "invalid_intent"}`,
			want:    "unknown_intent",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := consumeCString(dispatchIntentJSON(tt.handle, tt.payload))
			if raw == "" {
				t.Fatalf("expected error JSON, got nil/empty string")
			}
			var out map[string]string
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				t.Fatalf("unmarshal result: %v", err)
			}
			if out["code"] != tt.want {
				t.Fatalf("code = %q, want %q", out["code"], tt.want)
			}
		})
	}
}

func TestCreateRuntimeHandleWithConfigJSON(t *testing.T) {
	handle, err := createRuntimeHandleWithConfig(`{"app_data_dir":"/tmp/truco-test","coordinator_url":"https://coord.example","tailnet_control_url":"https://headscale.example"}`)
	if err != nil {
		t.Fatalf("createRuntimeHandleWithConfig: %v", err)
	}
	defer destroyRuntimeHandle(handle)
	if handle == 0 {
		t.Fatal("configured runtime handle is zero")
	}

	if _, err := createRuntimeHandleWithConfig(`{invalid`); err == nil {
		t.Fatal("createRuntimeHandleWithConfig accepted invalid JSON")
	}
}

func TestFFIRuntimeLifecycleProducesSnapshotAndEvents(t *testing.T) {
	handle := createRuntimeHandle()
	defer destroyRuntimeHandle(handle)

	intent := map[string]any{
		"kind": appcore.IntentNewOfflineGame,
		"payload": map[string]any{
			"player_names": []string{"Ana", "CPU-2"},
			"cpu_flags":    []bool{false, true},
			"seed_lo":      7,
			"seed_hi":      9,
		},
	}
	b, err := json.Marshal(intent)
	if err != nil {
		t.Fatalf("marshal intent: %v", err)
	}
	if got := dispatchIntentJSON(handle, string(b)); got != nil {
		t.Fatalf("dispatch returned error: %s", consumeCString(got))
	}

	var bundle appcore.SnapshotBundle
	if err := json.Unmarshal([]byte(consumeCString(snapshotJSON(handle))), &bundle); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if bundle.Mode != appcore.ModeOfflineMatch {
		t.Fatalf("mode = %q, want %q", bundle.Mode, appcore.ModeOfflineMatch)
	}
	if bundle.Match == nil {
		t.Fatal("match snapshot is nil")
	}

	foundMatchUpdated := false
	foundSessionReady := false
	for {
		raw := consumeCString(pollEventJSON(handle))
		if raw == "" {
			break
		}
		var ev appcore.AppEvent
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		switch ev.Kind {
		case appcore.EventMatchUpdated:
			foundMatchUpdated = true
		case appcore.EventSessionReady:
			foundSessionReady = true
		}
	}
	if !foundMatchUpdated {
		t.Fatal("expected match_updated event")
	}
	if !foundSessionReady {
		t.Fatal("expected session_ready event")
	}
}

func TestFFISnapshotJSONIncludesTrickPilesField(t *testing.T) {
	handle := createRuntimeHandle()
	defer destroyRuntimeHandle(handle)

	intent := map[string]any{
		"kind": appcore.IntentNewOfflineGame,
		"payload": map[string]any{
			"player_names": []string{"Ana", "CPU-2"},
			"cpu_flags":    []bool{false, true},
			"seed_lo":      7,
			"seed_hi":      9,
		},
	}
	b, err := json.Marshal(intent)
	if err != nil {
		t.Fatalf("marshal intent: %v", err)
	}
	if got := dispatchIntentJSON(handle, string(b)); got != nil {
		t.Fatalf("dispatch returned error: %s", consumeCString(got))
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(consumeCString(snapshotJSON(handle))), &raw); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	match, ok := raw["match"].(map[string]any)
	if !ok {
		t.Fatal("match snapshot missing")
	}
	if _, ok := match["TrickPiles"]; !ok {
		t.Fatal("expected TrickPiles field in FFI snapshot JSON")
	}
}

func TestFFINilAndInvalidConfigBoundaries(t *testing.T) {
	// Exporting nil C strings to TrucoCoreDispatchIntentJSON must return invalid_json without panicking.
	raw := consumeCString(TrucoCoreDispatchIntentJSON(0, nil))
	var out map[string]string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("unmarshal nil-payload error: %v", err)
	}
	if out["code"] != "invalid_json" {
		t.Fatalf("code = %q, want invalid_json", out["code"])
	}

	// Destroying handle 0 must be a safe no-op.
	TrucoCoreDestroy(0)

	// Invalid config JSON in create handle should fail cleanly (handle 0).
	if h := TrucoCoreCreateWithConfigJSON(nil); h == 0 {
		t.Fatal("expected nil config JSON to create a valid default runtime handle")
	} else {
		TrucoCoreDestroy(h)
	}
}
