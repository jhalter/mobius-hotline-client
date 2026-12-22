package internal

import (
	"context"
	"net"
	"syscall"
	"testing"
	"time"
)

// The probe settings must reach the socket on plain and TLS sessions alike.
func TestSessionsSetTCPKeepaliveProbes(t *testing.T) {
	const tcpKeepIntvl, tcpKeepCnt = 0x101, 0x102 // missing from syscall

	for _, useTLS := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "tls"}[useTLS], func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()

			dialed := make(chan *net.TCPConn, 1)
			dial := func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := defaultDialContext(ctx, network, address)
				if err != nil {
					return nil, err
				}
				dialed <- conn.(*net.TCPConn)
				return conn, nil
			}

			// The client's first bytes, a handshake of either kind, come once
			// the connection is set up. Hanging up then ends the attempt.
			got := make(chan [3]int, 1)
			go func() {
				defer close(got)
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				if _, err := conn.Read(make([]byte, 1)); err != nil {
					return
				}
				raw, err := (<-dialed).SyscallConn()
				if err != nil {
					return
				}
				_ = raw.Control(func(fd uintptr) {
					var values [3]int
					for i, option := range []int{syscall.TCP_KEEPALIVE, tcpKeepIntvl, tcpKeepCnt} {
						values[i], _ = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, option)
					}
					got <- values
				})
			}()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			m := newTestModel(t)
			if attempt := m.connectServer(ctx, testConnectRequest(listener.Addr().String(), useTLS), dial); attempt.err == nil {
				t.Fatal("connected to a server that hung up")
			}
			_ = listener.Close()
			if values := <-got; values != [3]int{60, 75, 8} {
				t.Fatalf("idle, interval, count = %v, want [60 75 8]", values)
			}
		})
	}
}
