package router

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"time"
)

// relay joins every connection to one address of the machine to the port
// of the slot that runs the service now, byte for byte, whatever it speaks.
// Moving it to another slot changes where new connections go; the ones
// already joined run to their end on the old one.
type relay struct {
	listen string // host and port
	to     atomic.Int64
	log    *slog.Logger
	stop   context.CancelFunc
	done   chan struct{}
}

// relays keeps one relay per address the routes name, starting the new
// ones and stopping the ones that are gone. Only serve's goroutine uses it.
type relays struct {
	log  *slog.Logger
	open map[string]*relay
}

// follow makes the open relays what want says: listen address to slot port.
func (rs *relays) follow(ctx context.Context, want map[string]int) {
	for listen, r := range rs.open {
		if _, kept := want[listen]; !kept {
			r.stop()
			<-r.done
			delete(rs.open, listen)
		}
	}
	for listen, to := range want {
		r, ok := rs.open[listen]
		if !ok {
			ctx, stop := context.WithCancel(ctx)
			r = &relay{listen: listen, log: rs.log, stop: stop, done: make(chan struct{})}
			rs.open[listen] = r
			r.to.Store(int64(to))
			go r.run(ctx)
			continue
		}
		r.to.Store(int64(to))
	}
}

// close stops every relay and waits for their listeners to close.
func (rs *relays) close() {
	for _, r := range rs.open {
		r.stop()
		<-r.done
	}
}

// run listens on the relay's port until ctx ends. While another program
// holds the port, as a container published on it before there were relays
// does until its next release, it waits for it.
func (r *relay) run(ctx context.Context) {
	defer close(r.done)
	address := r.listen
	socket, err := net.Listen("tcp", address)
	for tries := 0; err != nil; tries++ {
		if tries%60 == 0 {
			r.log.Warn("waiting for the port", "listen", address, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
			socket, err = net.Listen("tcp", address)
		}
	}
	go func() {
		<-ctx.Done()
		_ = socket.Close() // ends Accept below; joined connections go on
	}()
	for {
		conn, err := socket.Accept()
		if err != nil {
			return
		}
		// Not waited for: a pool's connection may stay open for good, and a
		// relay that stops (its service moved or gone) mustn't hang on it.
		// Each ends when either side closes.
		go r.join(conn, int(r.to.Load()))
	}
}

// join copies a connection to the slot's port and back until either side
// closes. Reaching the slot has a 5 second timeout; once joined there is
// none, so a long stream or a pool's idle connection lasts.
func (r *relay) join(conn net.Conn, to int) {
	defer conn.Close()
	slot, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", to), 5*time.Second)
	if err != nil {
		r.log.Warn("a service didn't take a connection", "listen", r.listen, "to", to, "err", err)
		return
	}
	defer slot.Close()
	both := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(slot, conn); closeWrite(slot); both <- struct{}{} }()
	go func() { _, _ = io.Copy(conn, slot); closeWrite(conn); both <- struct{}{} }()
	<-both
	<-both
}

// closeWrite tells the other side nothing more is coming, so a protocol
// that reads to the end of the stream ends.
func closeWrite(conn net.Conn) {
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.CloseWrite() // the copy that called this has ended either way
	}
}
