// Package extnetip_test contains integration tests and examples
// for the extnetip package.
// These tests verify the correct behavior of IP range and prefix conversion functions.
package extnetip

import (
	"encoding/binary"
	"fmt"
	"iter"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
)

// batch is the size of the random test data and the number of operations
// per b.Loop iteration in the micro benchmarks, the latter amortizes the
// overhead of the benchmark loop. batch must be a power of two.
const (
	batch = 512
	mask  = batch - 1 // index mask: i&mask < batch
)

// compile-time assertion: batch is a power of two
var _ = [1]struct{}{}[batch&(batch-1)]

var (
	mpa = netip.MustParseAddr
	mpp = netip.MustParsePrefix

	ipv4 = slices.Collect(randIP(v4, batch))
	ipv6 = slices.Collect(randIP(v6, batch))

	ipv4Pfxs = slices.Collect(randPfx(v4, batch))
	ipv6Pfxs = slices.Collect(randPfx(v6, batch))
)

//
// ########### Helper ###########
//

// randIP returns an iterator (iter.Seq) yielding up to n deterministically
// pseudo-random netip.Addr instances for the specified addressFamily.
//
// If n <= 0, the iterator yields nothing. Iteration terminates early if
// the yield function returns false.
func randIP(af addrFamily, n int) iter.Seq[netip.Addr] {
	return func(yield func(netip.Addr) bool) {
		randSrc := rand.New(rand.NewPCG(42, 4242))
		if n <= 0 {
			return
		}

		switch af {
		case v4:
			for range n {
				var b [4]byte
				binary.BigEndian.PutUint32(b[:], randSrc.Uint32())

				if !yield(netip.AddrFrom4(b)) {
					return
				}
			}

		case v6:
			for range n {
				var b [16]byte
				binary.BigEndian.PutUint64(b[0:8], randSrc.Uint64())
				binary.BigEndian.PutUint64(b[8:16], randSrc.Uint64())

				if !yield(netip.AddrFrom16(b)) {
					return
				}
			}

		}
	}
}

// randPfx returns an iterator (iter.Seq) yielding up to n deterministically
// pseudo-random netip.Prefix instances for the specified addressFamily.
//
// Generated prefixes are automatically masked to canonical representation by
// netip.PrefixFrom, zeroing out host bits beyond the prefix length.
//
// If n <= 0, the iterator yields nothing. Iteration terminates early if
// the yield function returns false.
func randPfx(af addrFamily, n int) iter.Seq[netip.Prefix] {
	return func(yield func(netip.Prefix) bool) {
		randSrc := rand.New(rand.NewPCG(42, 4242))
		if n <= 0 {
			return
		}

		for ip := range randIP(af, n) {
			var bits int
			switch af {
			case v4:
				bits = randSrc.IntN(33) // 0..32
			case v6:
				bits = randSrc.IntN(129) // 0..128
			}

			if !yield(netip.PrefixFrom(ip, bits).Masked()) {
				return
			}
		}
	}
}

// assertCoversRange verifies that pfxs is a minimal, contiguous, non-overlapping
// cover of the range [first, last] with no gaps at the boundaries.
func assertCoversRange(first, last netip.Addr, pfxs []netip.Prefix, lenWanted int) error {
	if len(pfxs) != lenWanted {
		return fmt.Errorf("got %d prefix(es), expected %d", len(pfxs), lenWanted)
	}

	// early exit
	if lenWanted == 0 {
		return nil
	}

	// remove zones
	first = first.WithZone("")
	last = last.WithZone("")

	// first prefix must start at 'first'
	if f, _ := Range(pfxs[0]); f != first {
		return fmt.Errorf("first prefix starts at %v, want %v", f, first)
	}

	// last prefix must end at 'last'
	if _, l := Range(pfxs[len(pfxs)-1]); l != last {
		return fmt.Errorf("last prefix ends at %v, want %v", l, last)
	}

	// consecutive prefixes must be adjacent (no gaps, no overlaps) with no overlaps
	for i := 1; i < len(pfxs); i++ {

		if pfxs[i-1].Overlaps(pfxs[i]) {
			return fmt.Errorf("%v overlaps %v", pfxs[i-1], pfxs[i])
		}

		_, prevLast := Range(pfxs[i-1])
		curFirst, _ := Range(pfxs[i])

		if prevLast.Next() != curFirst {
			return fmt.Errorf("gap between prefix %v and %v", pfxs[i-1], pfxs[i])
		}
	}

	return nil
}

//
// ########### Tests ###########
//

func TestRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pfx   netip.Prefix
		first netip.Addr
		last  netip.Addr
	}{
		{
			netip.Prefix{},
			netip.Addr{},
			netip.Addr{},
		},
		{
			mpp("0.0.0.0/0"),
			mpa("0.0.0.0"),
			mpa("255.255.255.255"),
		},
		{
			mpp("10.0.0.0/8"),
			mpa("10.0.0.0"),
			mpa("10.255.255.255"),
		},
		{
			mpp("172.16.0.0/12"),
			mpa("172.16.0.0"),
			mpa("172.31.255.255"),
		},
		{
			mpp("::ffff:0.0.0.0/96"),
			mpa("::ffff:0.0.0.0"),
			mpa("::ffff:255.255.255.255"),
		},
		{
			mpp("::/0"),
			mpa("::"),
			mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
		},
		{
			mpp("fe80::/10"),
			mpa("fe80::"),
			mpa("febf:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
		},
		// host bits are ignored
		{
			mpp("10.1.2.3/8"),
			mpa("10.0.0.0"),
			mpa("10.255.255.255"),
		},
		{
			mpp("2001:db8::7/32"),
			mpa("2001:db8::"),
			mpa("2001:db8:ffff:ffff:ffff:ffff:ffff:ffff"),
		},
		{
			mpp("::ffff:1.2.3.4/112"),
			mpa("::ffff:1.2.0.0"),
			mpa("::ffff:1.2.255.255"),
		},
	}

	for n, tt := range tests {
		t.Run(fmt.Sprintf("%d", n), func(t *testing.T) {
			t.Parallel()
			first, last := Range(tt.pfx)
			if first != tt.first {
				t.Errorf("Range(%s), got first: %s, expected: %s", tt.pfx, first, tt.first)
			}
			if last != tt.last {
				t.Errorf("Range(%s), got last: %s, expected: %s", tt.pfx, last, tt.last)
			}
		})
	}
}

func TestPrefix(t *testing.T) {
	t.Parallel()
	tests := []struct {
		ip1 netip.Addr
		ip2 netip.Addr
		p   netip.Prefix
		ok  bool
	}{
		{
			netip.Addr{},
			netip.Addr{},
			netip.Prefix{},
			false,
		},
		{
			mpa("0.0.0.0"), // wrong versions
			mpa("::"),
			netip.Prefix{},
			false,
		},
		{
			mpa("0.0.0.0"), // wrong versions
			mpa("::ffff:10.0.0.0"),
			netip.Prefix{},
			false,
		},
		{
			mpa("::"), // wrong versions
			mpa("::ffff:10.0.0.0"),
			netip.Prefix{},
			false,
		},
		{
			mpa("0.0.0.1"), // wrong order
			mpa("0.0.0.0"),
			netip.Prefix{},
			false,
		},
		{
			mpa("0.0.0.0"),
			mpa("0.0.0.0"),
			mpp("0.0.0.0/32"),
			true,
		},
		{
			mpa("::"),
			mpa("::"),
			mpp("::/128"),
			true,
		},
		{
			mpa("0.0.0.0"),
			mpa("0.0.0.5"),
			netip.Prefix{},
			false,
		},
		{
			mpa("::"),
			mpa("::5"),
			netip.Prefix{},
			false,
		},
		{
			mpa("0.0.0.0"),
			mpa("0.0.0.3"),
			mpp("0.0.0.0/30"),
			true,
		},
		{
			mpa("0.0.0.0"),
			mpa("255.255.255.255"),
			mpp("0.0.0.0/0"),
			true,
		},
		{
			mpa("10.0.0.0"),
			mpa("10.255.255.255"),
			mpp("10.0.0.0/8"),
			true,
		},
		{
			mpa("172.16.0.0"),
			mpa("172.31.255.255"),
			mpp("172.16.0.0/12"),
			true,
		},
		{
			mpa("::ffff:0.0.0.0"),
			mpa("::ffff:255.255.255.255"),
			mpp("::ffff:0.0.0.0/96"),
			true,
		},
		{
			mpa("::"),
			mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
			mpp("::/0"),
			true,
		},
		{
			mpa("fe80::"),
			mpa("febf:ffff:ffff:ffff:ffff:ffff:ffff:ffff"),
			mpp("fe80::/10"),
			true,
		},
		{
			mpa("fe80::1"),
			mpa("fe80::1%eth1"),
			mpp("fe80::1/128"),
			true,
		},
	}

	for n, tt := range tests {
		t.Run(fmt.Sprintf("%d", n), func(t *testing.T) {
			t.Parallel()
			p, ok := Prefix(tt.ip1, tt.ip2)
			if ok != tt.ok {
				t.Errorf("Prefix(%s, %s), got ok: %v, expected: %v", tt.ip1, tt.ip2, ok, tt.ok)
			}
			if p != tt.p {
				t.Errorf("Prefix(%s, %s), got prefix: %s, expected: %s", tt.ip1, tt.ip2, p, tt.p)
			}
		})
	}
}

func TestAll(t *testing.T) {
	t.Parallel()
	tests := []struct {
		first   netip.Addr
		last    netip.Addr
		wantLen int // wanted len of prefixes for given range
	}{
		{mpa("0.0.0.0"), mpa("255.255.255.255"), 1},
		{mpa("::"), mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"), 1},
		{mpa("::ffff:0.0.0.0"), mpa("::ffff:255.255.255.255"), 1},
		{mpa("10.0.0.0"), mpa("10.255.255.255"), 1},
		{mpa("10.0.0.0"), mpa("10.127.255.255"), 1},
		{mpa("0.0.0.4"), mpa("0.0.0.11"), 2},
		{mpa("10.0.0.0"), mpa("11.10.255.255"), 4},
		{mpa("fe80::"), mpa("fe80::8"), 2},
		{mpa("0.0.0.1"), mpa("255.255.255.254"), 62},
		{mpa("::1"), mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe"), 254},
		{mpa("fe80::1"), mpa("fe80::1%eth1"), 1},
	}

	for n, tt := range tests {
		t.Run(fmt.Sprintf("%d", n), func(t *testing.T) {
			t.Parallel()
			var got []netip.Prefix

			// test All()
			for pfx := range All(tt.first, tt.last) {
				got = append(got, pfx)
			}

			if err := assertCoversRange(tt.first, tt.last, got, tt.wantLen); err != nil {
				t.Errorf("All(%s,%s): %v, got %v", tt.first, tt.last, err, got)
			}
		})
	}
}

func TestCommonPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		pfx1   netip.Prefix
		pfx2   netip.Prefix
		expect netip.Prefix // zero value means expect invalid
	}{
		{
			name:   "invalid prefix",
			pfx1:   mpp("192.168.1.0/24"),
			pfx2:   netip.Prefix{},
			expect: netip.Prefix{}, // expect zero
		},
		{
			name:   "different IP versions",
			pfx1:   mpp("192.168.1.0/24"),
			pfx2:   mpp("2001:db8::/32"),
			expect: netip.Prefix{}, // expect zero
		},
		{
			name:   "identical IPv4 prefixes",
			pfx1:   mpp("192.168.1.0/24"),
			pfx2:   mpp("192.168.1.0/24"),
			expect: mpp("192.168.1.0/24"),
		},
		{
			name:   "IPv4 with shorter overlap",
			pfx1:   mpp("192.168.1.0/24"),
			pfx2:   mpp("192.168.2.0/24"),
			expect: mpp("192.168.0.0/22"),
		},
		{
			name:   "IPv4 no overlap",
			pfx1:   mpp("10.0.0.0/8"),
			pfx2:   mpp("192.168.0.0/16"),
			expect: mpp("0.0.0.0/0"),
		},
		{
			name:   "identical IPv6 prefixes",
			pfx1:   mpp("2001:db8::/32"),
			pfx2:   mpp("2001:db8::/32"),
			expect: mpp("2001:db8::/32"),
		},
		{
			name:   "IPv6 with shorter overlap",
			pfx1:   mpp("2001:db8:1::/48"),
			pfx2:   mpp("2001:db8:2::/48"),
			expect: mpp("2001:db8::/46"),
		},
		{
			name:   "IPv4 non-canonical prefix",
			pfx1:   mpp("192.168.1.123/24"), // not masked
			pfx2:   mpp("192.168.1.55/24"),
			expect: mpp("192.168.1.0/24"),
		},
		{
			name:   "IPv6 non-canonical prefix",
			pfx1:   mpp("2001:db8::1/128"),
			pfx2:   mpp("2001:db8:abcd::/32"), // not masked
			expect: mpp("2001:db8::/32"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := CommonPrefix(tt.pfx1, tt.pfx2)

			if !tt.expect.IsValid() {
				if got.IsValid() {
					t.Errorf("%s: expected zero prefix, got %v", tt.name, got)
				}
				return
			}

			if got != tt.expect {
				t.Errorf("%s: expected %v, got %v", tt.name, tt.expect, got)
			}
		})
	}
}

func TestAll_InvalidInput(t *testing.T) {
	t.Parallel()

	// All of these must return a non-nil, safe-to-call iterator
	// that yields zero elements, without panicking.
	tests := []struct {
		name  string
		first netip.Addr
		last  netip.Addr
	}{
		{"zero addrs", netip.Addr{}, netip.Addr{}},
		{"wrong order", mpa("0.0.0.1"), mpa("0.0.0.0")},
		{"mixed v4/v6", mpa("0.0.0.1"), mpa("::1")},
		{"mixed v4/v4-in-v6", mpa("0.0.0.1"), mpa("::ffff:1.2.3.4")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			it := All(tt.first, tt.last)
			if it == nil {
				t.Fatal("All returned nil iterator, want non-nil zeroIter")
			}
			count := 0
			for range it {
				count++
			}
			if count != 0 {
				t.Errorf("expected 0 elements, got %d", count)
			}
		})
	}
}

func TestRoundTrip(t *testing.T) {
	// IPv6 zone identifieres are always stripped!
	t.Parallel()

	v4 := mpa("0.0.0.0")
	if wrap(unwrap(v4), &[16]byte{}) != v4 {
		t.Fatalf("RoundTrip wrap(unwrap(%s)), expect: %v, got: %v", v4, v4, wrap(unwrap(v4), &[16]byte{}))
	}

	v4 = mpa("255.255.255.255")
	if wrap(unwrap(v4), &[16]byte{}) != v4 {
		t.Fatalf("RoundTrip wrap(unwrap(%s)), expect: %v, got: %v", v4, v4, wrap(unwrap(v4), &[16]byte{}))
	}

	v4in6 := mpa("::ffff:127.0.0.1")
	if wrap(unwrap(v4in6), &[16]byte{}) != v4in6 {
		t.Fatalf("RoundTrip wrap(unwrap(%s)), expect: %v, got: %v", v4in6, v4in6, wrap(unwrap(v4in6), &[16]byte{}))
	}

	v6 := mpa("::")
	if wrap(unwrap(v6), &[16]byte{}) != v6 {
		t.Fatalf("RoundTrip wrap(unwrap(%s)), expect: %v, got: %v", v6, v6, wrap(unwrap(v6), &[16]byte{}))
	}

	v6 = mpa("2001:db8::1")
	if wrap(unwrap(v6), &[16]byte{}) != v6 {
		t.Fatalf("RoundTrip wrap(unwrap(%s)), expect: %v, got: %v", v6, v6, wrap(unwrap(v6), &[16]byte{}))
	}
}

func TestModify(t *testing.T) {
	// IPv6 zone identifieres are always stripped!
	t.Parallel()
	p4 := unwrap(mpa("0.0.0.0"))
	p4.ip.lo++ // add one

	if wrap(p4, &[16]byte{}) != mpa("0.0.0.1") {
		t.Fatalf("unwrap -> add one -> wrap not as expected")
	}

	p4.ip.lo-- // sub one
	if wrap(p4, &[16]byte{}) != mpa("0.0.0.0") {
		t.Fatalf("unwrap -> sub one -> wrap not as expected")
	}

	// --

	p6 := unwrap(mpa("::"))
	p6.ip.lo++ // add one

	if wrap(p6, &[16]byte{}) != mpa("::1") {
		t.Fatalf("unwrap -> add one -> wrap not as expected")
	}

	p6.ip.lo-- // sub one
	if wrap(p6, &[16]byte{}) != mpa("::") {
		t.Fatalf("unwrap -> sub one -> wrap not as expected")
	}

	// --

	v4mappedv6 := unwrap(mpa("::ffff:0.0.0.0"))
	v4mappedv6.ip.lo-- // sub one, cross v4in6 to v6 boreder

	if wrap(v4mappedv6, &[16]byte{}) != mpa("::fffe:255.255.255.255") {
		t.Fatalf("unwrap -> sub one -> wrap not as expected")
	}

	v4mappedv6.ip.lo++ // add one, cross v6 to v4in6 boreder
	if wrap(v4mappedv6, &[16]byte{}) != mpa("::ffff:0.0.0.0") {
		t.Fatalf("unwrap -> add one -> wrap not as expected")
	}
}

// allRecRef is the former recursive implementation of All, kept as
// independent reference for the iterative algorithm.
func allRecRef(af addrFamily, a, b addr, yield func(netip.Prefix) bool) bool {
	lcp, ok := a.ip.prefixOK(b.ip)
	if ok {
		if af == v4 {
			lcp -= 96
		}
		return yield(netip.PrefixFrom(wrap(a, &[16]byte{}), lcp))
	}
	mask := mask6[lcp+1]
	leftUpper := fromUint128(a.ip.or(mask.not()), af)
	rightLower := fromUint128(b.ip.and(mask), af)
	return allRecRef(af, a, leftUpper, yield) && allRecRef(af, rightLower, b, yield)
}

func allRef(first, last netip.Addr) []netip.Prefix {
	af := v4
	if !first.Is4() {
		af = v6
	}
	var got []netip.Prefix
	allRecRef(af, unwrap(first), unwrap(last), func(p netip.Prefix) bool {
		got = append(got, p)
		return true
	})
	return got
}

func TestAll_Reference(t *testing.T) {
	t.Parallel()
	check := func(first, last netip.Addr) {
		t.Helper()
		if last.Less(first) {
			first, last = last, first
		}
		want := allRef(first, last)
		got := slices.Collect(All(first, last))
		if !slices.Equal(got, want) {
			t.Fatalf("All(%s, %s):\ngot  %v\nwant %v", first, last, got, want)
		}
	}

	// boundaries of the address spaces
	check(mpa("0.0.0.0"), mpa("0.0.0.0"))
	check(mpa("255.255.255.255"), mpa("255.255.255.255"))
	check(mpa("0.0.0.0"), mpa("255.255.255.254"))
	check(mpa("0.0.0.1"), mpa("255.255.255.255"))
	check(mpa("::"), mpa("::"))
	check(mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"), mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"))
	check(mpa("::"), mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe"))
	check(mpa("::1"), mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"))
	check(mpa("::ffff:ffff:ffff:ffff"), mpa("0:0:0:1::")) // carry across the 64-bit border
	check(mpa("::ffff:0.0.0.1"), mpa("::ffff:255.255.255.254"))

	// random ranges, close and far apart
	for i := range batch {
		check(ipv4[i], ipv4[(i+1)&mask])
		check(ipv6[i], ipv6[(i+1)&mask])
		check(ipv4[i], ipv4[i].Next().Next().Next())
		check(ipv6[i], ipv6[i].Next().Next().Next())
	}
}

func TestAll_EarlyBreak(t *testing.T) {
	t.Parallel()
	first, last := mpa("::1"), mpa("ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe")
	want := allRef(first, last)

	for stop := range want {
		var got []netip.Prefix
		for pfx := range All(first, last) {
			if len(got) == stop {
				break
			}
			got = append(got, pfx)
		}
		if !slices.Equal(got, want[:stop]) {
			t.Fatalf("break after %d: got %v, want %v", stop, got, want[:stop])
		}
	}
}

func TestUint128Arith(t *testing.T) {
	t.Parallel()
	max128 := uint128{^uint64(0), ^uint64(0)}

	if got := (uint128{0, ^uint64(0)}).addOne(); got != (uint128{1, 0}) {
		t.Errorf("addOne carry: got %v", got)
	}
	if got := max128.addOne(); got != (uint128{}) {
		t.Errorf("addOne overflow: got %v", got)
	}
	if got := (uint128{1, 0}).sub(uint128{0, 1}); got != (uint128{0, ^uint64(0)}) {
		t.Errorf("sub borrow: got %v", got)
	}
	if got := (uint128{}).sub(uint128{0, 1}); got != max128 {
		t.Errorf("sub underflow: got %v", got)
	}

	for i := range 128 {
		one := mask6[128-i].not().addOne() // 1<<i
		if got := one.trailingZeros(); got != i {
			t.Errorf("trailingZeros(1<<%d): got %d", i, got)
		}
		if got := one.bitLen(); got != i+1 {
			t.Errorf("bitLen(1<<%d): got %d", i, got)
		}
	}
	if got := (uint128{}).trailingZeros(); got != 128 {
		t.Errorf("trailingZeros(0): got %d", got)
	}
	if got := (uint128{}).bitLen(); got != 0 {
		t.Errorf("bitLen(0): got %d", got)
	}
}

//
// ########### BenchMarks ###########
//

// reportPerOp reports ns/op per single operation instead of per batch.
func reportPerOp(b *testing.B) {
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*batch), "ns/op")
}

// benchRun runs f as sub-benchmark name with the implementation as
// the last level, e.g.
//
//	BenchmarkRange/ip=v4/impl=safe
//
// The key=value parts are configuration keys for benchstat, e.g.
//
//	benchstat -col /impl bench.txt
func benchRun(b *testing.B, name string, f func(b *testing.B)) {
	b.Run(name, func(b *testing.B) {
		b.Run("impl="+impl, f)
	})
}

func BenchmarkRange(b *testing.B) {
	benchRun(b, "ip=v4", func(b *testing.B) {
		for b.Loop() {
			for i := range batch {
				Range(ipv4Pfxs[i])
			}
		}
		reportPerOp(b)
	})

	benchRun(b, "ip=v6", func(b *testing.B) {
		for b.Loop() {
			for i := range batch {
				Range(ipv6Pfxs[i])
			}
		}
		reportPerOp(b)
	})
}

func BenchmarkPrefix(b *testing.B) {
	for _, tt := range []struct {
		name string
		pfxs []netip.Prefix
	}{
		{"ip=v4", ipv4Pfxs},
		{"ip=v6", ipv6Pfxs},
	} {
		firsts := make([]netip.Addr, 0, batch)
		lasts := make([]netip.Addr, 0, batch)
		for _, pfx := range tt.pfxs[:batch] {
			first, last := Range(pfx)
			firsts = append(firsts, first)
			lasts = append(lasts, last)
		}

		benchRun(b, tt.name, func(b *testing.B) {
			for b.Loop() {
				for i := range batch {
					Prefix(firsts[i], lasts[i])
				}
			}
			reportPerOp(b)
		})
	}
}

func BenchmarkCommonPrefix(b *testing.B) {
	for _, tt := range []struct {
		name string
		pfxs []netip.Prefix
	}{
		{"ip=v4", ipv4Pfxs},
		{"ip=v6", ipv6Pfxs},
	} {
		benchRun(b, tt.name, func(b *testing.B) {
			for b.Loop() {
				for i := range batch {
					CommonPrefix(tt.pfxs[i], tt.pfxs[(i+1)&mask])
				}
			}
			reportPerOp(b)
		})
	}
}

// The batch helpers below are not inlined themselves, but unwrap4/6 and
// wrap4/6 are inlined into them, as in the library code. Calls inside a
// b.Loop body are never inlined. The result of the last call is returned
// to keep all calls alive.

//go:noinline
func unwrap4Batch(ips []netip.Addr) (a addr) {
	for _, ip := range ips[:batch] {
		a = unwrap4(ip)
	}
	return a
}

//go:noinline
func unwrap6Batch(ips []netip.Addr) (a addr) {
	for _, ip := range ips[:batch] {
		a = unwrap6(ip)
	}
	return a
}

//go:noinline
func wrap4Batch(us []uint128) (ip netip.Addr) {
	for _, u := range us[:batch] {
		ip = wrap4(u)
	}
	return ip
}

//go:noinline
func wrap6Batch(us []uint128) (ip netip.Addr) {
	for _, u := range us[:batch] {
		ip = wrap6(u)
	}
	return ip
}

var (
	sinkAddr  addr
	sinkNetip netip.Addr
)

func BenchmarkUnwrap(b *testing.B) {
	benchRun(b, "ip=v4", func(b *testing.B) {
		for b.Loop() {
			sinkAddr = unwrap4Batch(ipv4)
		}
		reportPerOp(b)
	})

	benchRun(b, "ip=v6", func(b *testing.B) {
		for b.Loop() {
			sinkAddr = unwrap6Batch(ipv6)
		}
		reportPerOp(b)
	})
}

func BenchmarkWrap(b *testing.B) {
	us4 := make([]uint128, 0, batch)
	for _, ip := range ipv4 {
		us4 = append(us4, unwrap4(ip).ip)
	}
	us6 := make([]uint128, 0, batch)
	for _, ip := range ipv6 {
		us6 = append(us6, unwrap6(ip).ip)
	}

	benchRun(b, "ip=v4", func(b *testing.B) {
		for b.Loop() {
			sinkNetip = wrap4Batch(us4)
		}
		reportPerOp(b)
	})

	benchRun(b, "ip=v6", func(b *testing.B) {
		for b.Loop() {
			sinkNetip = wrap6Batch(us6)
		}
		reportPerOp(b)
	})
}

func BenchmarkAll(b *testing.B) {
	type testCase struct{ name, first, last string }
	for _, ip := range []struct {
		name  string
		cases []testCase
	}{
		{"ip=v4", []testCase{
			{"case=typical", "10.1.0.0", "10.1.13.233"},
			{"case=worst", "0.0.0.1", "255.255.255.254"},
		}},
		{"ip=v6", []testCase{
			{"case=typical", "2001:db8::1", "2001:db8::ffff:fff0"},
			{"case=worst", "::1", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe"},
		}},
	} {
		b.Run(ip.name, func(b *testing.B) {
			for _, tc := range ip.cases {
				first, last := mpa(tc.first), mpa(tc.last)
				benchRun(b, tc.name, func(b *testing.B) {
					for b.Loop() {
						for range All(first, last) {
						}
					}
				})
			}
		})
	}
}
