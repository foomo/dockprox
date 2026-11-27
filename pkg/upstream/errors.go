package upstream

import (
	"errors"
	"fmt"
)

// ErrSocks5AuthRejected is returned when a SOCKS5 upstream refuses the
// username and password.
var ErrSocks5AuthRejected = errors.New("socks5 auth rejected")

// Socks5ReplyError is a SOCKS5 upstream's refusal of a CONNECT, with the
// reply code from RFC 1928 (5 is connection refused).
type Socks5ReplyError struct {
	Code byte
}

func (e *Socks5ReplyError) Error() string {
	return fmt.Sprintf("socks5 connect failed: code %d", e.Code)
}

// ConnectStatusError is an HTTP upstream's non-2xx answer to CONNECT, such
// as 403 or 407.
type ConnectStatusError struct {
	Status string
}

func (e *ConnectStatusError) Error() string { return "upstream CONNECT failed: " + e.Status }
