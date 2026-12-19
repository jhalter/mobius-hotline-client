package internal

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
)

type dialContextFunc func(context.Context, string, string) (net.Conn, error)

func defaultDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	var dialer net.Dialer
	return dialer.DialContext(ctx, network, address)
}

func (m *Model) resolvedDialContext() dialContextFunc {
	if m.networkDial != nil {
		return m.networkDial
	}
	return defaultDialContext
}

func (m *Model) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return m.resolvedDialContext()(ctx, network, address)
}

// transferDialContext returns the dialer for a session's file transfers. A
// server reached over TLS takes its transfers over TLS too, on the port after
// its TLS port, and closes plain connections to that port unanswered.
func (m *Model) transferDialContext(session *ServerSession) dialContextFunc {
	dial := m.resolvedDialContext()
	if session != nil && session.useTLS {
		return tlsDialContext(dial)
	}
	return dial
}

// tlsDialContext wraps dial so that the connections it returns have completed a
// TLS handshake. As with the session connection, the server's certificate is
// not verified: Hotline servers commonly use self-signed certificates.
func tlsDialContext(dial dialContextFunc) dialContextFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("TLS handshake: %w", err)
		}
		return tlsConn, nil
	}
}
