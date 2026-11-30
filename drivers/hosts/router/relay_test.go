package router

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

// echo is a pretend slot: it answers each line with its name and the line.
func echo(t *testing.T, name string) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				lines := bufio.NewScanner(conn)
				for lines.Scan() {
					fmt.Fprintf(conn, "%s %s\n", name, lines.Text())
				}
				_ = lines.Err() // a pretend service: the test reads what it said
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// freePort is a port nothing listens on now.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// dial connects to a relay, waiting the moment it takes to start listening.
func dial(t *testing.T, port int) (net.Conn, *bufio.Reader) {
	t.Helper()
	for range 200 {
		if conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			return conn, bufio.NewReader(conn)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing listens on %d", port)
	return nil, nil
}

func say(t *testing.T, conn net.Conn, in *bufio.Reader, line string) string {
	t.Helper()
	fmt.Fprintln(conn, line)
	got, err := in.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(got)
}

func TestAMoveSendsNewConnectionsToTheNewSlotAndLetsOpenOnesFinish(t *testing.T) {
	old, next, platform := echo(t, "old"), echo(t, "next"), freePort(t)
	ctx := t.Context()
	open := &relays{log: slog.New(slog.NewTextHandler(io.Discard, nil)), open: map[string]*relay{}}
	at := fmt.Sprintf("127.0.0.1:%d", platform)
	defer open.close()

	open.follow(ctx, map[string]int{at: old})
	before, beforeIn := dial(t, platform)
	defer before.Close()
	if got := say(t, before, beforeIn, "ping"); got != "old ping" {
		t.Fatalf("got %q through the relay", got)
	}

	open.follow(ctx, map[string]int{at: next})
	after, afterIn := dial(t, platform)
	defer after.Close()
	if got := say(t, after, afterIn, "ping"); got != "next ping" {
		t.Fatalf("a new connection after the move got %q, want the new slot", got)
	}
	if got := say(t, before, beforeIn, "still"); got != "old still" {
		t.Fatalf("the connection open before the move got %q, want it to finish on the old slot", got)
	}

	open.follow(ctx, map[string]int{})
	if l, err := net.Listen("tcp", fmt.Sprintf(":%d", platform)); err != nil {
		t.Fatalf("a relay no longer wanted still holds its port: %v", err)
	} else {
		_ = l.Close()
	}
}
