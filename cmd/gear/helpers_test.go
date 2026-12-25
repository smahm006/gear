package main

import (
	"net"
	"sync/atomic"
	"testing"
)

// countConnections listens on a sentinel socket and hangs up on every caller.
func countConnections(t *testing.T, network, address string) (net.Addr, *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen(network, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	count := new(atomic.Int32)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			count.Add(1)
			conn.Close()
		}
	}()
	return listener.Addr(), count
}
