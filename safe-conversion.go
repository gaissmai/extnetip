//go:build !unsafe

// Package extnetip safe conversion implementation.
//
// This file is used when the 'unsafe' build tag is NOT specified.
// It provides safe conversions between netip.Addr and internal uint128
// representation using standard library byte manipulation functions.
//
// While slower than the unsafe version, this approach is suitable for
// environments where unsafe operations are prohibited.

package extnetip

import (
	"encoding/binary"
	"net/netip"
)

// impl names the conversion implementation, e.g. for benchmark names.
const impl = "safe"

// addr holds the IP address as uint128 data and an address family flag.
//
// This struct is used for arithmetic or comparison operations
// on netip.Addr data in a safe manner.
type addr struct {
	ip uint128

	// CRITICAL PERFORMANCE NOTE: Do NOT refactor this to a 'bool'.
	// Using an integer-based address family (addrFamily) allows
	// the Go compiler to keep family flags and conversion states
	// entirely within CPU registers via direct arithmetic and CMOV,
	// preventing forced stack spills and register pressure that
	// would otherwise double the latency of Range() calculations.
	af addrFamily
}

// fromUint128 constructs an addr struct from a uint128 IP representation and af.
func fromUint128(ip uint128, af addrFamily) addr {
	return addr{ip: ip, af: af}
}

// unwrap extracts the internal uint128 bit representation from ip.
//
// Precondition: ip must be a valid address (ip.IsValid() must be true).
// Passing an invalid netip.Addr will trigger a panic.
func unwrap(ip netip.Addr) addr {
	if ip.Is4() {
		return unwrap4(ip)
	}
	return unwrap6(ip)
}

// unwrap4 returns the internal representation of the IPv4 address ip.
//
// unwrap4 and unwrap6 are split by address family to stay below
// the inlining budget, the callers know the address family anyway.
func unwrap4(ip netip.Addr) addr {
	o := ip.AsSlice()
	return addr{uint128{0, uint64(binary.BigEndian.Uint32(o))}, v4}
}

// unwrap6 returns the internal representation of the IPv6 address ip.
func unwrap6(ip netip.Addr) addr {
	o := ip.AsSlice()
	return addr{uint128{binary.BigEndian.Uint64(o[:8]), binary.BigEndian.Uint64(o[8:])}, v6}
}

// wrap constructs a valid netip.Addr from an internal addr representation
// using the provided scratch buffer to avoid heap allocations.
//
// Precondition: addr must represent a valid IP address. If addr is zero-valued,
// wrap returns netip.IPv6Unspecified() ("::").
//
// NOTE: for IPv6 the compiler stores the two halves with two 8-byte writes and
// netip.AddrFrom16 immediately reloads the array with one 16-byte read. This
// defeats store-to-load forwarding and stalls the CPU for some cycles; on
// recent CPUs this dominates the cost of wrap for IPv6. Avoid wrap in hot
// paths if netip can compute the value itself, see Range.
func wrap(a addr, _ *[16]byte) netip.Addr {
	if a.af == v4 {
		return wrap4(a.ip)
	}
	return wrap6(a.ip)
}

// wrap4 returns the IPv4 address for u, see unwrap4.
func wrap4(u uint128) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(u.lo))
	return netip.AddrFrom4(b)
}

// wrap6 returns the IPv6 address for u, see unwrap4 and the NOTE at wrap.
func wrap6(u uint128) netip.Addr {
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], u.hi)
	binary.BigEndian.PutUint64(b[8:], u.lo)
	return netip.AddrFrom16(b)
}
