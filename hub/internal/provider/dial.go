package provider

import (
	"net"
	"syscall"
	"time"
)

// DialControl, when set, checks every connection an adapter opens to a mail
// server before it is made. A hosted Hub (Postern+) sets it to refuse
// loopback, private and link-local addresses, so a mailbox setting can't
// reach the machine's own services.
var DialControl func(network, address string, c syscall.RawConn) error

// Dialer returns a net.Dialer with DialControl applied.
func Dialer(timeout, keepAlive time.Duration) *net.Dialer {
	return &net.Dialer{Timeout: timeout, KeepAlive: keepAlive, Control: DialControl}
}
