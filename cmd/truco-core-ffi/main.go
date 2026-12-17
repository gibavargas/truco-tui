package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"sync"
	"unsafe"

	"truco-tui/internal/appcore"
	"truco-tui/internal/netp2p"
)

var (
	handleMu   sync.Mutex
	nextHandle uintptr = 1
	runtimes           = map[uintptr]*appcore.Runtime{}
)

func main() {}

func createRuntimeHandle() uintptr {
	id, _ := createRuntimeHandleWithConfig("")
	return id
}

func createRuntimeHandleWithConfig(payload string) (uintptr, error) {
	var config appcore.RuntimeConfig
	if payload != "" {
		if err := json.Unmarshal([]byte(payload), &config); err != nil {
			return 0, err
		}
	}
	rt := appcore.NewRuntimeWithConfig(config)
	handleMu.Lock()
	id := nextHandle
	nextHandle++
	runtimes[id] = rt
	handleMu.Unlock()
	return id, nil
}

func destroyRuntimeHandle(handle uintptr) {
	handleMu.Lock()
	rt := runtimes[handle]
	delete(runtimes, handle)
	handleMu.Unlock()
	if rt != nil {
		_ = rt.Close()
	}
}

func dispatchIntentJSON(handle uintptr, payload string) *C.char {
	rt := getRuntime(handle)
	if rt == nil {
		return encodeError("invalid_handle", "runtime não encontrado")
	}
	var intent appcore.AppIntent
	if err := json.Unmarshal([]byte(payload), &intent); err != nil {
		return encodeError("invalid_json", err.Error())
	}
	if err := rt.DispatchIntent(intent); err != nil {
		code := "dispatch_failed"
		if snap := rt.SnapshotBundle(); snap.Connection.LastError != nil && snap.Connection.LastError.Code != "" {
			code = snap.Connection.LastError.Code
		}
		return encodeError(code, err.Error())
	}
	return nil
}

func pollEventJSON(handle uintptr) *C.char {
	rt := getRuntime(handle)
	if rt == nil {
		return encodeError("invalid_handle", "runtime não encontrado")
	}
	ev, ok := rt.PollEvent()
	if !ok {
		return nil
	}
	return mustJSON(ev)
}

func snapshotJSON(handle uintptr) *C.char {
	rt := getRuntime(handle)
	if rt == nil {
		return encodeError("invalid_handle", "runtime não encontrado")
	}
	s, err := rt.SnapshotJSON()
	if err != nil {
		return encodeError("snapshot_failed", err.Error())
	}
	return C.CString(s)
}

func versionsJSON() *C.char {
	return mustJSON(appcore.CoreVersions{
		CoreAPIVersion:  appcore.CoreAPIVersion,
		ProtocolVersion: netp2p.ProtocolVersion,
		SnapshotSchema:  appcore.SnapshotSchemaMajor,
	})
}

func consumeCString(ptr *C.char) string {
	if ptr == nil {
		return ""
	}
	defer TrucoCoreFreeString(ptr)
	return C.GoString(ptr)
}

//export TrucoCoreCreate
func TrucoCoreCreate() C.uintptr_t {
	return C.uintptr_t(createRuntimeHandle())
}

//export TrucoCoreCreateWithConfigJSON
func TrucoCoreCreateWithConfigJSON(payload *C.char) C.uintptr_t {
	configJSON := ""
	if payload != nil {
		configJSON = C.GoString(payload)
	}
	id, err := createRuntimeHandleWithConfig(configJSON)
	if err != nil {
		return 0
	}
	return C.uintptr_t(id)
}

//export TrucoCoreDestroy
func TrucoCoreDestroy(handle C.uintptr_t) {
	destroyRuntimeHandle(uintptr(handle))
}

//export TrucoCoreDispatchIntentJSON
func TrucoCoreDispatchIntentJSON(handle C.uintptr_t, payload *C.char) *C.char {
	if payload == nil {
		return encodeError("invalid_json", "payload nulo")
	}
	return dispatchIntentJSON(uintptr(handle), C.GoString(payload))
}

//export TrucoCorePollEventJSON
func TrucoCorePollEventJSON(handle C.uintptr_t) *C.char {
	return pollEventJSON(uintptr(handle))
}

//export TrucoCoreSnapshotJSON
func TrucoCoreSnapshotJSON(handle C.uintptr_t) *C.char {
	return snapshotJSON(uintptr(handle))
}

//export TrucoCoreVersionsJSON
func TrucoCoreVersionsJSON() *C.char {
	return versionsJSON()
}

//export TrucoCoreFreeString
func TrucoCoreFreeString(ptr *C.char) {
	if ptr == nil {
		return
	}
	C.free(unsafe.Pointer(ptr))
}

func getRuntime(handle uintptr) *appcore.Runtime {
	handleMu.Lock()
	defer handleMu.Unlock()
	return runtimes[handle]
}

func mustJSON(v any) *C.char {
	b, err := json.Marshal(v)
	if err != nil {
		return encodeError("marshal_failed", err.Error())
	}
	return C.CString(string(b))
}

func encodeError(code, message string) *C.char {
	return mustJSON(map[string]string{
		"code":    code,
		"message": message,
	})
}
