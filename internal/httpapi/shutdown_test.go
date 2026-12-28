package httpapi_test

import (
	"net"
	"testing"
	"time"
)

// Browsers open spare connections and may never use them. One of those must not
// keep the process alive.
func TestShutdown_DoesNotWaitForSilentConnections(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	time.Sleep(100 * time.Millisecond) // let the server accept it

	done := make(chan error, 1)
	go func() { done <- srv.Shutdown() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown is waiting for a silent connection")
	}
}
