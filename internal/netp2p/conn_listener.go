package netp2p

import (
	"errors"
	"net"
	"sync"
	"time"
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
	return l.pushWithTimeout(c, 0)
}

func (l *connListener) pushWithTimeout(c net.Conn, timeout time.Duration) error {
	select {
	case <-l.closed:
		return errors.New("listener fechado")
	default:
	}
	if timeout <= 0 {
		select {
		case l.ch <- c:
			return nil
		case <-l.closed:
			return errors.New("listener fechado")
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case l.ch <- c:
		return nil
	case <-l.closed:
		return errors.New("listener fechado")
	case <-timer.C:
		return errors.New("timeout ao conectar ao listener")
	}
}

func (l *connListener) Accept() (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, errors.New("listener fechado")
	default:
	}
	select {
	case <-l.closed:
		return nil, errors.New("listener fechado")
	case c, ok := <-l.ch:
		if !ok {
			return nil, errors.New("listener fechado")
		}
		return c, nil
	}
}

func (l *connListener) Close() error {
	l.closeOnce.Do(func() {
		close(l.closed)
		for {
			select {
			case c := <-l.ch:
				if c != nil {
					_ = c.Close()
				}
			default:
				return
			}
		}
	})
	return nil
}

func (l *connListener) Addr() net.Addr {
	return l.addr
}
