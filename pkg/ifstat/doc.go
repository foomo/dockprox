// Package ifstat reads the byte counters of a network interface, such as
// the tun of a VPN: every byte any app sends through it. On macOS it reads
// the kernel's 64-bit counters through sysctl, which needs no privileges;
// elsewhere Read returns ErrUnsupported.
package ifstat
