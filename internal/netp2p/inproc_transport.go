package netp2p

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"sync"
	"time"
)

type inprocAddr string

func (a inprocAddr) Network() string { return TransportInProc }
func (a inprocAddr) String() string  { return string(a) }

var (
	inprocMu        sync.Mutex
	inprocListeners = map[string]*connListener{}
)

type inprocListener struct {
	*connListener
	id        string
	closeOnce sync.Once
}

func (l *inprocListener) Close() error {
	var err error
	l.closeOnce.Do(func() {
		inprocMu.Lock()
		delete(inprocListeners, l.id)
		inprocMu.Unlock()
		err = l.connListener.Close()
	})
	return err
}

func newInProcListener() (*inprocListener, string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, "", err
	}
	id := "inproc-" + hex.EncodeToString(b[:])
	cl := newConnListener(inprocAddr(id))
	inprocMu.Lock()
	inprocListeners[id] = cl
	inprocMu.Unlock()
	return &inprocListener{connListener: cl, id: id}, id, nil
}

func dialInProc(id string, timeout time.Duration) (net.Conn, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("endereço inproc inválido")
	}
	inprocMu.Lock()
	cl := inprocListeners[id]
	inprocMu.Unlock()
	if cl == nil {
		return nil, errors.New("mesa inproc encerrada ou inexistente")
	}
	serverConn, clientConn := net.Pipe()
	if err := cl.pushWithTimeout(serverConn, timeout); err != nil {
		_ = serverConn.Close()
		_ = clientConn.Close()
		return nil, err
	}
	return clientConn, nil
}

func inProcListenerExists(id string) bool {
	inprocMu.Lock()
	_, ok := inprocListeners[strings.TrimSpace(id)]
	inprocMu.Unlock()
	return ok
}
