package internal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"syscall"

	"github.com/jhalter/hotline"
)

// defaultTracker is the first of the default trackers, and the example of an
// address in the right form.
const defaultTracker = "hltracker.com:5498"

const trackerRetryAdvice = "Try again later, or choose another tracker in Settings."

// dialTarget is what a failed dial was meant to reach, in the words its error
// uses.
type dialTarget struct {
	kind    string // "tracker" or "server"
	name    string // what the user calls it
	addr    string // its address, as the user entered it
	where   string // where the user enters the address, such as " in Settings"
	example string // an address in the right form
	retry   string // what to do if it is down
}

// errorText describes a failure to connect to the target, with what the user
// can do about it. It shows err only when nothing better describes the failure.
func (t dialTarget) errorText(err error) string {
	var badAddr *net.AddrError
	var lookup *net.DNSError
	switch {
	case errors.As(err, &badAddr):
		return fmt.Sprintf("%q is not a valid %s address: %s.\n\nEnter it%s as host:port, such as %s.", t.addr, t.kind, badAddr.Err, t.where, t.example)
	case errors.As(err, &lookup), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return fmt.Sprintf("Could not reach %s.\n\nCheck your internet connection, and the %s address%s.", t.name, t.kind, t.where)
	case isTimeout(err):
		return fmt.Sprintf("%s is not responding. It may be down.\n\n%s", t.name, t.retry)
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Sprintf("%s is not accepting connections. The %s may be down.\n\n%s", t.name, t.kind, t.retry)
	default:
		return fmt.Sprintf("Could not connect to %s.\n\n%s\n\nDetails: %v", t.name, t.retry, err)
	}
}

// trackerDialError describes a failure to connect to the tracker at addr.
func trackerDialError(addr string, err error) errorMsg {
	if strings.TrimSpace(addr) == "" {
		return errorMsg{text: fmt.Sprintf("No tracker is set.\n\nAdd one in Settings, such as %s.", defaultTracker), err: err}
	}
	target := dialTarget{
		kind:    "tracker",
		name:    addr,
		addr:    addr,
		where:   " in Settings",
		example: defaultTracker,
		retry:   trackerRetryAdvice,
	}
	return errorMsg{text: target.errorText(err), err: err}
}

// trackerListingError describes a failure to read the server list from the
// tracker at addr once connected to it.
func trackerListingError(addr string, err error) errorMsg {
	text := fmt.Sprintf("%s answered, but its server list could not be read. It may be having problems, or may not be a Hotline tracker.\n\n%s", addr, trackerRetryAdvice)
	if isTimeout(err) {
		text = fmt.Sprintf("%s answered, but took too long to send its server list.\n\n%s", addr, trackerRetryAdvice)
	}
	return errorMsg{text: text, err: err}
}

// errConnectCancelled reports an attempt the user cancelled.
var errConnectCancelled = errors.New("connection cancelled")

// serverConnectError is a failed attempt to connect to a server. Its text is
// for the user and names the server; err is the cause, for the log.
type serverConnectError struct {
	text string
	err  error
}

func (e *serverConnectError) Error() string { return e.text }
func (e *serverConnectError) Unwrap() error { return e.err }

// connectStep is a step of a connection attempt.
type connectStep int

const (
	stepDial connectStep = iota
	stepTLS
	stepLogin
)

// connectAttemptError describes a failed step of an attempt to connect to the
// requested server, or reports that the user cancelled it.
func connectAttemptError(ctx context.Context, request serverConnectionRequest, step connectStep, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return errConnectCancelled
	}
	name := singleLineText(request.displayName)
	var refused *hotline.ReplyError
	var text string
	switch {
	case step == stepDial:
		text = dialTarget{
			kind:    "server",
			name:    name,
			addr:    request.addr,
			example: "example.com:5500",
			retry:   "Try again later, or check the server address.",
		}.errorText(err)
	case step == stepTLS:
		// A server that does not use TLS may hang up, answer with something
		// else, or wait for more, so a timeout means no more than the rest.
		text = fmt.Sprintf("Could not make a secure connection to %s.\n\nIt may not use TLS on this port. Check the server address and the Use TLS setting.", name)
	case errors.As(err, &refused):
		text = loginRefusedText(name, refused)
	case isTimeout(err):
		text = fmt.Sprintf("%s answered, but took too long to log you in.\n\nTry again later, or check the server address and the Use TLS setting.", name)
	case isHangUp(err):
		// Servers hang up on a banned or surplus client, and on one that uses
		// TLS when they do not or the other way around.
		text = fmt.Sprintf("%s closed the connection before you were logged in.\n\nIt may be full, or may have banned you. If neither, check the server address and the Use TLS setting.", name)
	default:
		text = fmt.Sprintf("%s answered, but not as a Hotline server should.\n\nCheck the server address and the Use TLS setting.", name)
	}
	return &serverConnectError{text: text, err: err}
}

// loginRefusedText describes a login the server refused, in the server's
// words when it gives them.
func loginRefusedText(name string, refused *hotline.ReplyError) string {
	if text := hotlineText([]byte(refused.Text)); text != "" {
		return fmt.Sprintf("%s refused the login:\n\n%s", name, text)
	}
	return fmt.Sprintf("%s refused the login.\n\nCheck your login and password.", name)
}

// isTimeout reports whether err is a network timeout or an expired context.
func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// isHangUp reports whether err is the other side closing the connection.
func isHangUp(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}
