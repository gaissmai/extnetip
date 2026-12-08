[![Go Reference](https://pkg.go.dev/badge/github.com/gaissmai/extnetip.svg)](https://pkg.go.dev/github.com/gaissmai/extnetip#section-documentation)
![GitHub release (latest SemVer)](https://img.shields.io/github/v/release/gaissmai/extnetip)
[![CI](https://github.com/gaissmai/extnetip/actions/workflows/go.yml/badge.svg)](https://github.com/gaissmai/extnetip/actions/workflows/go.yml)
[![Coverage Status](https://coveralls.io/repos/github/gaissmai/extnetip/badge.svg?branch=master)](https://coveralls.io/github/gaissmai/extnetip?branch=master)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Stand With Ukraine](https://raw.githubusercontent.com/vshymanskyy/StandWithUkraine/main/badges/StandWithUkraine.svg)](https://stand-with-ukraine.pp.ua)

# package extnetip

Package `extnetip` is an extension to the Go standard library package `net/netip`, providing
a set of important auxiliary functions **currently missing** from `netip` for
converting IP prefixes to IP ranges and vice versa.

With these extensions, it becomes straightforward to build third-party IP-range
libraries based on `net/netip`.

## API

```go
import "github.com/gaissmai/extnetip"

func Range(p netip.Prefix) (first, last netip.Addr)
func Prefix(first, last netip.Addr) (prefix netip.Prefix, ok bool)
func CommonPrefix(pfx1, pfx2 netip.Prefix) (pfx netip.Prefix)
func All(first, last netip.Addr) iter.Seq[netip.Prefix]
```

## Unsafe Mode

This package supports two modes of operation for converting between `netip.Addr` and
a custom internal `uint128` representation:

- When built with the `unsafe` build tag (e.g., `go build -tags=unsafe`), conversions use
  `unsafe.Pointer` to perform zero-copy, direct memory reinterpretation. This method
  is **significantly faster**.

- Without the `unsafe` build tag, conversions are performed safely by using
  `binary.ByteOrder`-based byte slice manipulations, avoiding use of the `unsafe` package.
  This is the default mode and is suitable when importing unsafe modules is prohibited.

### Performance Benchmark

Below is a benchmark comparing the safe (default) and unsafe conversion methods.
All benchmark names carry the IP version and the implementation as
configuration keys, e.g. `BenchmarkRange/ip=v4/impl=safe`, so both runs
can be collected in one file and compared column by column:

```sh
go test -run=^$ -bench=. -count=6               >  bench.txt
go test -run=^$ -bench=. -count=6 -tags=unsafe  >> bench.txt
benchstat -col /impl bench.txt
```

```
goos: linux
goarch: amd64
pkg: github.com/gaissmai/extnetip
cpu: AMD EPYC 9275F 24-Core Processor
                       │     safe     │               unsafe                │
                       │    sec/op    │    sec/op     vs base               │
Range/ip=v4               2.374n ± 4%    1.389n ± 2%  -41.47% (p=0.002 n=6)
Range/ip=v6               8.632n ± 1%    1.491n ± 1%  -82.73% (p=0.002 n=6)
Prefix/ip=v4              5.042n ± 4%    4.386n ± 3%  -12.99% (p=0.002 n=6)
Prefix/ip=v6              6.261n ± 2%    4.657n ± 1%  -25.61% (p=0.002 n=6)
CommonPrefix/ip=v4        6.127n ± 1%    5.463n ± 1%  -10.83% (p=0.002 n=6)
CommonPrefix/ip=v6        6.637n ± 2%    5.407n ± 0%  -18.52% (p=0.002 n=6)
Unwrap/ip=v4             0.6431n ± 1%   0.2262n ± 2%  -64.83% (p=0.002 n=6)
Unwrap/ip=v6             1.0365n ± 1%   0.2266n ± 1%  -78.14% (p=0.002 n=6)
Wrap/ip=v4               0.4372n ± 1%   0.2609n ± 1%  -40.32% (p=0.002 n=6)
Wrap/ip=v6               5.0595n ± 2%   0.2628n ± 3%  -94.81% (p=0.002 n=6)
All/ip=v4/case=typical    73.19n ± 1%    75.19n ± 1%   +2.73% (p=0.002 n=6)
All/ip=v4/case=worst      306.9n ± 2%    292.1n ± 1%   -4.81% (p=0.002 n=6)
All/ip=v6/case=typical    512.6n ± 2%    279.6n ± 1%  -45.46% (p=0.002 n=6)
All/ip=v6/case=worst      2.063µ ± 1%    1.045µ ± 1%  -49.35% (p=0.002 n=6)
geomean                   11.72n         5.577n       -52.41%
```

## Future Work

It is hoped that these frequently needed helper functions will be added to the Go standard
library's `netip` package at some point in the future by the maintainers.

Until then, `extnetip` provides a robust and efficient alternative.
