// Package serve holds the accept loop and connection splice shared by the
// proxy, SOCKS5 and port-forward servers.
package serve

import (
	"context"
	"io"
	"net"

	"github.com/pkg/errors"
)

// Accept accepts connections on ln and runs handle for each in its own
// goroutine, until ctx is cancelled (it returns nil) or Accept fails. The
// listener is closed, and the close has finished, before Serve returns, so
// the address can be bound again right away.
func Accept(ctx context.Context, ln net.Listener, handle func(context.Context, net.Conn)) error {
	stop, closed := make(chan struct{}), make(chan struct{})

	go func() {
		defer close(closed)

		select {
		case <-ctx.Done():
		case <-stop:
		}

		_ = ln.Close()
	}()

	defer func() {
		close(stop)
		<-closed
	}()

	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}

			return errors.Wrap(err, "accept")
		}

		go handle(ctx, c)
	}
}

// Splice pumps both directions between a client and up until both are
// done. It reads the client through from, which may wrap the client to
// replay buffered bytes, and writes to it through to. It returns the bytes
// sent upstream and received from it.
func Splice(from io.Reader, to io.Writer, up io.ReadWriter) (int64, int64) {
	sent, recv := make(chan int64, 1), make(chan int64, 1)

	go func() {
		n, _ := io.Copy(up, from)
		sent <- n
	}()
	go func() {
		n, _ := io.Copy(to, up)
		recv <- n
	}()

	return <-sent, <-recv
}
