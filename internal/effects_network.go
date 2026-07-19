package internal

import (
	"context"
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
