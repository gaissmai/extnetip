// Package extnetip is an extension to net/netip providing auxiliary functions
// for converting IP prefixes to IP ranges and vice versa.
//
// The calculations are done efficiently in uint128 space, avoiding conversions
// to/from byte slices. These extensions allow easy implementation of third-party
// libraries for IP range management on top of net/netip.
//
// This package supports both safe and unsafe modes of operation. When built with
// the 'unsafe' build tag, conversions use unsafe.Pointer for better performance.
// Without the tag, safe byte-slice based conversions are used.
package extnetip

import (
	"iter"
	"net/netip"
)

// empty iterator for wrong input parameter
var zeroIter iter.Seq[netip.Prefix] = func(func(netip.Prefix) bool) {}

// addrFamily represents the internal address family classification
// used to distinguish between IPv4 and IPv6 representations.
type addrFamily uint

const (
	v4 addrFamily = 4
	v6 addrFamily = 6
)

// Range returns the inclusive IP address range [first, last]
// covered by the given prefix p.
//
// Host bits of p are ignored, as by [netip.Prefix.Masked]: Range of
// 10.1.2.3/8 is [10.0.0.0, 10.255.255.255].
//
// If p is invalid, Range returns zero values.
func Range(p netip.Prefix) (first, last netip.Addr) {
	if !p.IsValid() {
		return
	}

	ip := p.Addr()
	bits := p.Bits()

	// Check address family from the value directly while it resides in CPU registers.
	// NOTE: ip.Is4() must be called BEFORE unwrap4/6(ip) because taking the address
	// of `ip` via unwrap forces the compiler to allocate a physical stack slot,
	// inhibiting register promotion and downstream compiler optimizations.
	// Extract internal representation of the prefix address as an addr struct
	// only after value-based inspection is complete.
	if ip.Is4() {
		// IPv4 addresses are embedded in IPv6 space with a 96-bit prefix
		mask := mask6[bits+96]
		first128 := unwrap4(ip).ip.and(mask)
		return wrap4(first128), wrap4(first128.or(mask.not()))
	}

	mask := mask6[bits]
	first128 := unwrap6(ip).ip.and(mask)
	// impl is a build-tag constant ("safe" or "unsafe"), the compiler
	// evaluates this condition at compile time and drops the dead branch.
	// In the safe build wrap6 pays a store-forwarding stall in
	// netip.AddrFrom16 (see wrap), Masked lets netip compute first in its
	// own uint128 space instead. In the unsafe build wrap6 is free.
	if impl == "safe" {
		first = p.Masked().Addr()
	} else {
		first = wrap6(first128)
	}
	last = wrap6(first128.or(mask.not()))

	return
}

// Prefix tries to determine if the inclusive range [first, last]
// can be exactly represented as a single netip.Prefix.
// It returns the prefix and ok=true if so.
//
// Returns ok=false for ranges that don't align exactly to a prefix,
// invalid IPs, mismatched IP versions or first > last.
func Prefix(first, last netip.Addr) (prefix netip.Prefix, ok bool) {
	// Validity checks are performed via value-receiver methods first while
	// the address values can still be optimized in CPU registers.
	if !first.IsValid() || !last.IsValid() {
		return
	}

	// Check address family consistency, 4in6 is handled as v6.
	is4 := first.Is4()
	if is4 != last.Is4() {
		return
	}

	// Extract internal representation of the prefix address as an addr struct
	// only after value-based inspection is complete.
	//
	// Family split, only in the safe build:
	//
	//   - safe: a single unwrap for both families exceeds the inlining
	//     budget, unwrap4 and unwrap6 are separate functions that are
	//     small enough to be inlined, so the address family selects one.
	//   - unsafe: unwrap4 and unwrap6 are the same memory reinterpretation,
	//     netip already stores IPv4 as ::ffff:a.b.c.d, so unwrap6 serves
	//     both families and no family check is needed at all.
	//
	// impl is a build-tag constant ("safe" or "unsafe"), the compiler
	// evaluates impl == "safe" at compile time: in the safe build the
	// condition is just is4, in the unsafe build it is constant false and
	// the if branch is removed, leaving no runtime check behind.
	var a, b addr
	if impl == "safe" && is4 {
		a, b = unwrap4(first), unwrap4(last)
	} else {
		a, b = unwrap6(first), unwrap6(last)
	}

	// Ensure ordering: first <= last
	if a.ip.compare(b.ip) == 1 {
		return
	}

	// Determine prefix length and validity for exact CIDR match
	bits, ok := a.ip.prefixOK(b.ip)
	if !ok {
		return
	}

	if is4 {
		// For IPv4 mapped in IPv6 space, adjust prefix length
		bits -= 96
	}

	// Construct prefix from first IP and prefix length bits.
	return netip.PrefixFrom(first, bits), ok
}

// All returns an iterator over all netip.Prefix values that
// cover the entire inclusive IP range [first, last].
//
// If either IP is invalid, the order is wrong, or IP versions differ,
// the iterator yields no results.
//
// The range is partitioned into the minimal set of CIDRs, yielded in
// ascending order.
func All(first, last netip.Addr) iter.Seq[netip.Prefix] {
	// invalid IP
	if !first.IsValid() || !last.IsValid() {
		return zeroIter
	}

	// Check address family consistency, 4in6 is handled as v6.
	is4 := first.Is4()
	if is4 != last.Is4() {
		return zeroIter
	}

	// Family split only in the safe build, resolved at compile time,
	// see the comment in Prefix.
	var a, b addr
	if impl == "safe" && is4 {
		a, b = unwrap4(first), unwrap4(last)
	} else {
		a, b = unwrap6(first), unwrap6(last)
	}

	// Ensure ordering: first <= last
	if a.ip.compare(b.ip) == 1 {
		return zeroIter
	}

	af, hostBits := v4, 32
	if !is4 {
		af, hostBits = v6, 128
	}

	// happy path
	return func(yield func(netip.Prefix) bool) {
		allIter(af, hostBits, a.ip, b.ip, yield)
	}
}

// allIter yields the minimal set of prefixes covering [first, last] in ascending order.
//
// Greedy algorithm: at each step take the largest block that is aligned at first
// and does not extend beyond last. Its number of host bits k is limited by
//
//   - the alignment of first: trailingZeros(first)
//   - the remaining range size n = last-first+1: bitLen(n)-1, i.e. 2^k <= n
//   - the address family: at most 32 host bits for IPv4
//
// A block of 2^k addresses must start at an address divisible by 2^k
// (alignment) and must fit into the remaining range (size). The yielded
// prefix has k host bits, then first advances to the address after the block.
//
// Example: [10.0.0.6, 10.0.0.17], only the last octet is shown:
//
//	step  first (binary)  align  n   size  k  prefix        block
//	1      6 = 0000 0110  1      12  3     1  10.0.0.6/31   .6  - .7
//	2      8 = 0000 1000  3      10  3     3  10.0.0.8/29   .8  - .15
//	3     16 = 0001 0000  4       2  1     1  10.0.0.16/31  .16 - .17 == last, done
//
// In step 1 the alignment limits the block (12 addresses left, but .6 is only
// divisible by 2), in step 3 the remaining size limits it (.16 is divisible by
// 16, but only 2 addresses are left). Typically the blocks grow at the start
// of a range, as the alignment improves, and shrink towards its end.
//
// Special cases:
//   - IPv4 in the safe build is stored without the ::ffff: bits, so
//     trailingZeros(0.0.0.0) is 128; the hostBits cap keeps k at 32.
//   - n == 0 only for [::, ffff:...:ffff], last-first+1 overflows 128 bits;
//     then first == 0, the alignment alone yields k == 128, result ::/0.
//
// All bit arithmetic is done in uint128 space.
func allIter(af addrFamily, hostBits int, first, last uint128, yield func(netip.Prefix) bool) {
	for {
		k := min(first.trailingZeros(), hostBits)

		// n == 0 only if the range wraps the full 128-bit space (::/0),
		// then k is already limited by the alignment of first == 0.
		if n := last.sub(first).addOne(); n != (uint128{}) {
			k = min(k, n.bitLen()-1)
		}

		var ip netip.Addr
		if af == v4 {
			ip = wrap4(first)
		} else {
			ip = wrap6(first)
		}
		if !yield(netip.PrefixFrom(ip, hostBits-k)) {
			return
		}

		// end of the yielded block: first with all k host bits set
		end := first.or(mask6[128-k].not())
		if end == last {
			return
		}
		first = end.addOne()
	}
}

// CommonPrefix returns the smallest common supernet (longest common prefix)
// that covers both pfx1 and pfx2 entirely.
//
// It returns the zero value if either prefix is invalid or if the IP
// versions do not match.
func CommonPrefix(pfx1, pfx2 netip.Prefix) (pfx netip.Prefix) {
	if !pfx1.IsValid() || !pfx2.IsValid() {
		return
	}

	ip1 := pfx1.Addr()
	ip2 := pfx2.Addr()

	bits1 := pfx1.Bits()
	bits2 := pfx2.Bits()

	ip1Is4 := ip1.Is4()
	ip2Is4 := ip2.Is4()

	// Check address family consistency, 4in6 is handled as v6.
	if ip1Is4 != ip2Is4 {
		return
	}

	// Family split only in the safe build, resolved at compile time,
	// see the comment in Prefix.
	var addr1, addr2 addr
	if impl == "safe" && ip1Is4 {
		addr1, addr2 = unwrap4(ip1), unwrap4(ip2)
	} else {
		addr1, addr2 = unwrap6(ip1), unwrap6(ip2)
	}

	// count matching bits in the full 128-bit space
	lcp := addr1.ip.commonPrefixLen(addr2.ip)
	if ip1Is4 {
		lcp -= 96 // adjust offset for IPv4
	}

	// final length must not exceed shortest input prefix
	minBits := min(lcp, bits1, bits2)

	// return normalized prefix; addr1 or addr2 works equally
	return netip.PrefixFrom(ip1, minBits).Masked()
}
