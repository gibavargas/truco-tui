package netp2p

import (
	"errors"
	"net"
	"sync"
)

// connListener implementa net.Listener sobre um canal de conexões.
type connListener struct {
	addr      net.Addr
	ch        chan net.Conn
	closed    chan struct{}
	closeOnce sync.Once
}

func newConnListener(addr net.Addr) *connListener {
	return &connListener{
		addr:   addr,
		ch:     make(chan net.Conn, 64),
		closed: make(chan struct{}),
	}
}

func (l *connListener) push(c net.Conn) error {
	select {
	case <-l.closed:
		return errors.New("listener fechado")
	default:
	}
	select {
	case l.ch <- c:
		return nil
	case <-l.closed:
		return errors.New("listener fechado")
	}
}

func (l *connListener) Accept() (net.Conn, error) {
	select {
	case c, ok := <-l.ch:
		if !ok {
			return nil, errors.New("listener fechado")
		}
		return c, nil
	case <-l.closed:
		return nil, errors.New("listener fechado")
	}
}

func (l *connListener) Close() error {
	l.closeOnce.Do(func() {
		close(l.closed)
	})
	return nil
}

func (l *connListener) Addr() net.Addr {
	return l.addr
}
