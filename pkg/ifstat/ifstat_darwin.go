//go:build darwin

package ifstat

import (
	"net"
	"unsafe"

	"github.com/pkg/errors"
	"golang.org/x/sys/unix"
)

// Read returns the byte counters of the interface name, such as "utun5".
func Read(name string) (Counters, error) {
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return Counters{}, errors.Wrapf(err, "interface %s", name)
	}

	// net.routetable.0.AF_UNSPEC.NET_RT_IFLIST2.index: the interface's
	// RTM_IFINFO2 message, with if_data64, then its addresses.
	b, err := unix.SysctlRaw("net.routetable", 0, unix.AF_UNSPEC, unix.NET_RT_IFLIST2, ifi.Index)
	if err != nil {
		return Counters{}, errors.Wrapf(err, "sysctl %s", name)
	}

	return parse(b, ifi.Index)
}

// parse finds the RTM_IFINFO2 message of index in a routing message dump.
func parse(b []byte, index int) (Counters, error) {
	for len(b) >= unix.SizeofIfMsghdr2 {
		m := (*unix.IfMsghdr2)(unsafe.Pointer(&b[0])) // the kernel's message layout, length checked above

		n := int(m.Msglen)
		if n == 0 || n > len(b) {
			break
		}

		if m.Type == unix.RTM_IFINFO2 && int(m.Index) == index {
			return Counters{In: m.Data.Ibytes, Out: m.Data.Obytes}, nil
		}

		b = b[n:]
	}

	return Counters{}, errors.Errorf("interface %d: no counters", index)
}
