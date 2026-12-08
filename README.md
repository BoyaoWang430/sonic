# Sonic

English | [中文](README_ZH_CN.md)

A high-performance JSON serializing and deserializing library for Go, combining a shared Go semantic core (`OptDec` decoder, table-driven encoder VM, and lazy/streaming `ast`) with bounded multi-architecture Plan 9 SIMD kernels and pure-Go scalar primitives—with zero runtime JIT machine-code generation and zero `//go:linkname` private runtime dependencies.

## Requirements & Backends

- **Go**: `1.20`–`1.27` (no `-ldflags="-checklinkname=0"` required; all `//go:linkname` and runtime JIT dependencies have been removed). Note: individual workspace test modules (such as `compatibility/`) may declare their own minimum Go versions in their `go.mod`.
- **OS**: Linux / macOS / Windows
- **Architectures, Build Tags, and Runtime Modes**:

| Configuration | Execution Backend | Notes |
|---|---|---|
| Default build on **AMD64** (`go1.20+`) | Native Sonic Go core + Plan 9 SIMD kernels | Dynamically dispatches AVX2 / SSSE3 / SSE2 based on CPU & OS vector-state support; does not assume AVX2 on every AMD64 host. |
| Default build on **ARM64** (`go1.20+`) | Native Sonic Go core + Plan 9 NEON kernels | Uses AArch64 NEON assembly kernels where applicable. |
| Default build on **RISC-V 64** (`go1.26+`, `GORISCV64=rva22u64` / `rva23u64`) | Native Sonic Go core + Plan 9 RISC-V kernels | `rva22u64` selects scalar + Zbb assembly; `rva23u64` enables RVV 1.0 vector kernels. Default `rva20u64` falls back to the compatibility backend. |
| Runtime `SONIC_MODE=noavx2 \| nossse3 \| scalar` | Native Sonic Go core with restricted runtime kernel dispatch | Restricts SIMD tier selection at runtime (does not remove assembly from the binary or change package selection). |
| Compile-time `-tags=sonic_scalar` (`amd64` / `arm64` / `riscv64`, `go1.20+`) | Native Sonic Go core + pure-Go scalar kernels | Compiles zero `.s` assembly files while retaining Sonic's native semantics (distinct from `-tags=sonic_compat`). |
| Compile-time `-tags=sonic_compat` or unsupported targets (32-bit, `wasm`, `rva20u64`, etc.) | Standard-library compatibility backend (`encoding/json`) | Delegates root-package encoding/decoding to the active Go toolchain's `encoding/json` (see [Compatibility & Presets](#compatibility--presets)). |

## Features

- Runtime object binding with no per-type code generation and no runtime machine-code generation
- Complete APIs for JSON marshaling, unmarshaling, validation, path lookup, AST manipulation, raw-span patching, and streaming traversal
- High single-core and multi-core throughput across AMD64, ARM64, and RISC-V 64

## APIs

See [go.dev](https://pkg.go.dev/github.com/bytedance/sonic) (or browse the repository packages directly for unreleased branch APIs).

## Benchmarks

Across **AMD64**, **ARM64**, and **RISC-V 64 (`rva22u64` / `rva23u64`)**, Sonic's native SIMD + precompiled-plan architecture delivers strong single-core and multi-core throughput across small, medium, and large payloads without runtime JIT or `//go:linkname`.

**Snapshot provenance & methodology** (median of 5 runs, `-benchtime=300ms`, `GOMEMLIMIT=64MiB GOGC=off SONIC_NO_ASYNC_GC=1`; single-core `-cpu=1` and parallel `-cpu=8`):
- **Snapshot revisions**: This section records an archived comparison against legacy `origin/main` (`4640e45` — JIT/loader on AMD64, legacy `optdec`/C-NEON on ARM64, and `encoding/json` compatibility fallback on RISC-V). Candidate measurements across all four hosts were collected on this branch's converged Go and Plan 9 SIMD implementation. Numbers reflect those archived runs on the hosts below rather than a guarantee for arbitrary hardware, Go versions, or default GC settings.
- **Why `GOMEMLIMIT=64MiB GOGC=off SONIC_NO_ASYNC_GC=1`**: Under default `GOGC=100` in an isolated microbenchmark, Go triggers GC at `2×` live heap, favoring libraries that pre-allocate large static tables or pools (e.g., `GoJson` allocates ~17 MB in `init()`, legacy ARM64 `main` pools ~19 MB at `P=8`). Configuring the same `64 MiB` Go soft memory limit across all libraries keeps GC mark/sweep and allocation costs active under identical Go GC configuration (note: `GOMEMLIMIT` is a soft heap limit, not an identical RSS cap, and `SONIC_NO_ASYNC_GC=1` disables the benchmark helper's forced background GC loop).
- **Test hosts**:
  - **AMD64**: Intel Xeon Platinum 8336C @ 2.30 GHz (Linux, Go 1.27.3)
  - **ARM64**: ARM Neoverse-N2 @ 3.10 GHz (Linux, Go 1.27.3, NUMA node0 `numactl --membind=0 taskset -c 0-7`)
  - **RISC-V RVA22**: RV64GC + B (`GORISCV64=rva22u64`, Linux, Go 1.26.0)
  - **RISC-V RVA23**: Spacemit X100, RV64GCV + Zvbb (`GORISCV64=rva23u64`, Linux, Go 1.27.0, X100 cluster `taskset -c 0-7`)
- **Third-party baselines**: `goccy/go-json v0.9.11`, `json-iterator/go v1.1.12`, `tidwall/gjson v1.14.3`, `tidwall/sjson v1.2.5`, and Go stdlib `encoding/json`.
- **Benchmark label legend (`Sonic` vs `Sonic_Fast`)**:
  - **Encoder benchmarks** ([`encoder/encoder_test.go`](./encoder/encoder_test.go)): `Sonic` passes `SortMapKeys | EscapeHTML | CompactMarshaler`; `Sonic_Fast` passes `0` (Generic) or `NoQuoteTextMarshaler` (Binding).
  - **Decoder benchmarks** ([`decoder/decoder_test.go`](./decoder/decoder_test.go)): both call `decoder.NewDecoder(TwitterJson).Decode(&dst)` into a fresh target; `Sonic` enables `CopyString()`, whereas `Sonic_Fast` leaves `CopyString` off (borrowing unescaped strings from the immutable `string` input). These benchmark labels do not directly map to `ConfigDefault.Unmarshal([]byte)` vs `ConfigFastest.Unmarshal([]byte)`.

### Overall Geometric Mean Speedup

Each ratio is the equal-weight geometric mean of per-case throughput ratios (`candidate MB/s ÷ baseline MB/s`) on the same host and payload set. AST and Validate rows are excluded from these codec geometric means. On RISC-V, `Sonic (main)` delegates to stdlib `encoding/json`, so RISC-V ratios vs `main` reflect native Sonic versus the legacy stdlib fallback rather than two native backends.

**Single-Core (`-cpu=1`, 8 Codec Cases: Medium Generic/Binding Encode & Decode + Small/Large Binding Encode & Decode)**

| Platform | `Sonic_Fast` vs `Sonic_Fast (main)` | `Sonic` vs `Sonic (main)` | `Sonic_Fast` vs `GoJson` | `Sonic_Fast` vs `JsonIter` | `Sonic_Fast` vs `StdLib` |
|---|---:|---:|---:|---:|---:|
| **AMD64** | **1.18x** | **1.21x** | **2.11x** | **2.70x** | **3.57x** |
| **ARM64** | **1.77x** | **1.78x** | **2.38x** | **2.99x** | **3.89x** |
| **RISC-V RVA22** | **5.32x** | **4.59x** | **2.37x** | **3.35x** | **5.01x** |
| **RISC-V RVA23** | **4.46x** | **3.72x** | **2.31x** | **3.01x** | **3.74x** |

**Parallel (`-cpu=8`, 4 Medium Codec Cases: Generic/Binding Encode & Decode; aggregate throughput, not single-request latency)**

| Platform | `Sonic_Fast` vs `Sonic_Fast (main)` | `Sonic` vs `Sonic (main)` | `Sonic_Fast` vs `GoJson` | `Sonic_Fast` vs `JsonIter` | `Sonic_Fast` vs `StdLib` |
|---|---:|---:|---:|---:|---:|
| **AMD64** | **1.54x** | **1.65x** | **3.37x** | **3.54x** | **3.59x** |
| **ARM64** | **2.00x** | **1.98x** | **3.89x** | **4.00x** | **4.18x** |
| **RISC-V RVA22** | **5.60x** | **4.53x** | **2.83x** | **4.35x** | **5.82x** |
| **RISC-V RVA23** | **4.11x** | **3.50x** | **3.33x** | **3.55x** | **3.51x** |

### Four-Platform Visual Comparison (Medium `13,035 B`: Single-Core `1C` & Parallel `P=8`)

![AMD64 Benchmarks](./docs/imgs/bench-amd64.png)

<details>
<summary><strong>ARM64 (ARM Neoverse-N2) Chart</strong></summary>

![ARM64 Benchmarks](./docs/imgs/bench-arm64.png)

</details>

<details>
<summary><strong>RISC-V RVA22 (<code>rva22u64</code>) Chart</strong></summary>

![RISC-V RVA22 Benchmarks](./docs/imgs/bench-riscv-rva22.png)

</details>

<details>
<summary><strong>RISC-V RVA23 (<code>rva23u64</code>, RVV 1.0) Chart</strong></summary>

![RISC-V RVA23 Benchmarks](./docs/imgs/bench-riscv-rva23.png)

</details>

### Medium ([`TwitterJson`](./decoder/testdata_test.go#L28), `13,035 B` ≈ `13.0 kB`, 300+ keys, 6 layers) — Single-Core (`-cpu=1`, MB/s, higher is better)

> Note: All rows below set `b.SetBytes(13035)` (the full `TwitterJson` document length) as the throughput denominator; for `AST GetOne` and `AST SetOne`, MB/s measures full-document lookup/edit throughput rather than full-document materialization. Allocation counts and bytes are measured on **AMD64** and are not extrapolated to other architectures.

| Scenario | Library / Version | AMD64 | ARM64 | RVA22 | RVA23 | AMD64 Alloc (B/op) |
|---|---|---:|---:|---:|---:|---:|
| **Encoder Generic** | **Sonic_Fast** | **775.2** | **969.9** | **707.4** | **316.8** | 1 (9,472 B) |
|   | **Sonic** | 403.0 | 576.5 | 425.6 | 179.7 | 1 (9,472 B) |
|   | Sonic_Fast (`main`) | 497.8 | 357.6 | 99.9 | 81.6 | 40 (13,136 B) |
|   | Sonic (`main`) | 317.4 | 282.7 | 99.9 | 81.7 | 40 (13,136 B) |
|   | GoJson | 152.7 | 175.6 | 120.9 | 49.3 | 55 (26,829 B) |
|   | JsonIter | 242.1 | 291.7 | 184.5 | 84.0 | 153 (17,984 B) |
|   | StdLib (`encoding/json`) | 221.2 | 290.9 | 103.1 | 83.1 | 8 (9,576 B) |
| **Encoder Binding** | **Sonic_Fast** | **2,141.0** | **3,260.5** | **2,187.2** | **893.2** | 1 (9,472 B) |
|   | **Sonic** | 2,063.5 | 2,907.0 | 1,955.1 | 713.6 | 1 (9,472 B) |
|   | Sonic_Fast (`main`) | 2,102.7 | 1,001.9 | 588.7 | 201.7 | 2 (9,488 B) |
|   | Sonic (`main`) | 1,815.1 | 895.1 | 588.6 | 202.3 | 2 (9,488 B) |
|   | GoJson | 1,245.6 | 1,313.3 | 935.6 | 405.3 | 1 (9,472 B) |
|   | JsonIter | 507.1 | 598.7 | 435.0 | 189.1 | 2 (9,480 B) |
|   | StdLib (`encoding/json`) | 544.0 | 622.9 | 625.0 | 203.6 | 3 (9,504 B) |
| **Decoder Generic** | **Sonic_Fast** | **390.4** | **505.4** | **270.2** | **130.3** | 239 (28,200 B) |
|   | **Sonic** | 340.3 | 419.5 | 235.2 | 113.9 | 227 (35,672 B) |
|   | Sonic_Fast (`main`) | 224.5 | 489.7 | 61.6 | 20.1 | 337 (47,560 B) |
|   | Sonic (`main`) | 187.6 | 349.1 | 61.7 | 20.1 | 747 (55,320 B) |
|   | GoJson | 105.7 | 142.6 | 100.2 | 38.5 | 996 (64,865 B) |
|   | JsonIter | 109.1 | 138.8 | 86.5 | 36.5 | 1,085 (54,216 B) |
|   | StdLib (`encoding/json`) | 76.8 | 99.5 | 69.1 | 24.1 | 931 (49,368 B) |
| **Decoder Binding** | **Sonic_Fast** | **796.1** | **1,005.8** | **624.3** | **240.0** | 22 (4,768 B) |
|   | **Sonic** | 721.0 | 939.4 | 569.6 | 226.6 | 22 (7,712 B) |
|   | Sonic_Fast (`main`) | 672.5 | 668.4 | 64.3 | 46.2 | 24 (6,576 B) |
|   | Sonic (`main`) | 576.4 | 600.5 | 64.4 | 46.0 | 127 (9,608 B) |
|   | GoJson | 333.6 | 422.4 | 318.0 | 114.3 | 49 (21,936 B) |
|   | JsonIter | 260.2 | 330.9 | 196.3 | 85.2 | 379 (14,536 B) |
|   | StdLib (`encoding/json`) | 203.8 | 245.4 | 71.7 | 63.9 | 70 (8,912 B) |
| **Validate** | **Sonic** | **2,019.0** | **2,078.4** | **1,121.9** | **491.5** | 0 (0 B) |
|   | Sonic (`main`) | 1,338.3 | 1,188.7 | 246.3 | 293.0 | 0 (0 B) |
|   | StdLib (`encoding/json`) | 929.3 | 1,102.0 | 254.5 | 292.5 | 0 (0 B) |
| **AST GetOne** | **Sonic** | **10,979.7** | **7,130.6** | **3,213.4** | **2,248.3** | 0 (0 B) |
|   | Sonic (`main`) | 9,840.7 | 3,933.7 | 569.6 | 288.7 | 1 (32 B) |
|   | Gjson | 1,457.4 | 1,911.8 | 1,299.9 | 494.3 | 0 (0 B) |
|   | JsonIter | 183.2 | 223.7 | 138.8 | 64.0 | 635 (27,666 B) |
| **AST SetOne** | **Sonic** | **3,507.8** | **3,390.3** | **1,708.2** | **880.5** | 1 (1,024 B) |
|   | Sonic (`main`) | 2,833.3 | 1,947.5 | 460.6 | 232.7 | 2 (1,056 B) |
|   | Sjson | 266.1 | 416.6 | 362.0 | 98.9 | 10 (52,152 B) |
|   | JsonIter | 119.3 | 148.5 | 94.0 | 41.1 | 952 (45,120 B) |
| **AST LoadAll()** | **Sonic** | **3,205.5** | **3,571.4** | **2,031.9** | **874.6** | 5 (1,904 B) |
|   | Sonic (`main`) | 2,279.5 | 2,001.5 | 885.8 | 409.2 | 12 (2,944 B) |
| **AST Interface()** | **Sonic** | **894.6** | **1,108.9** | **572.6** | **255.5** | 86 (14,664 B) |
|   | Sonic (`main`) | 608.4 | 605.0 | 372.1 | 160.0 | 95 (23,392 B) |

### Medium (`13,035 B`) — Parallel (`-cpu=8`, MB/s, higher is better)

| Scenario | Library / Version | AMD64 | ARM64 | RVA22 | RVA23 |
|---|---|---:|---:|---:|---:|
| **Encoder Generic (P=8)** | **Sonic_Fast** / **Sonic** | **4,513.7** / 2,960.2 | **7,665.0** / 4,524.7 | **5,347.0** / 3,353.2 | **1,288.5** / 1,000.4 |
| | Sonic_Fast / Sonic (`main`) | 2,394.2 / 1,545.8 | 2,271.4 / 1,853.7 | 689.5 / 700.1 | 533.9 / 553.0 |
| | GoJson / JsonIter / StdLib | 877.5 / 1,623.4 / 1,555.0 | 1,107.2 / 2,059.8 / 2,207.5 | 880.0 / 640.7 / 469.9 | 246.9 / 434.0 / 528.3 |
| **Encoder Binding (P=8)** | **Sonic_Fast** / **Sonic** | **14,552.5** / 14,077.8 | **21,808.2** / 20,109.0 | **14,418.1** / 13,132.7 | **4,322.8** / 3,783.2 |
| | Sonic_Fast / Sonic (`main`) | 10,317.2 / 9,228.6 | 7,751.2 / 6,717.3 | 4,540.6 / 4,547.3 | 1,160.7 / 1,148.0 |
| | GoJson / JsonIter / StdLib | 7,384.5 / 3,182.8 / 4,237.8 | 8,345.0 / 4,309.4 / 4,930.3 | 6,930.1 / 3,242.2 / 4,673.6 | 2,006.7 / 974.8 / 1,087.0 |
| **Decoder Generic (P=8)** | **Sonic_Fast** / **Sonic** | **2,670.8** / 2,292.6 | **3,722.2** / 3,123.7 | **1,876.2** / 1,577.6 | **637.4** / 551.0 |
| | Sonic_Fast / Sonic (`main`) | 1,410.6 / 1,201.0 | 3,422.9 / 2,387.8 | 448.1 / 448.1 | 127.4 / 125.8 |
| | GoJson / JsonIter / StdLib | 621.7 / 677.6 / 584.3 | 840.4 / 898.6 / 757.5 | 698.0 / 616.3 / 498.3 | 171.6 / 179.4 / 158.9 |
| **Decoder Binding (P=8)** | **Sonic_Fast** / **Sonic** | **5,921.4** / 5,482.4 | **7,789.7** / 7,247.1 | **4,648.1** / 4,226.4 | **1,649.8** / 1,491.5 |
| | Sonic_Fast / Sonic (`main`) | 5,355.6 / 4,162.1 | 5,047.9 / 4,483.1 | 487.3 / 486.8 | 260.6 / 259.3 |
| | GoJson / JsonIter / StdLib | 1,991.8 / 1,888.0 / 1,629.4 | 2,725.6 / 2,370.0 / 1,921.2 | 2,474.8 / 1,462.5 / 535.7 | 557.4 / 484.4 / 423.5 |
| **AST GetOne (P=8)** | **Sonic** / Sonic (`main`) / Gjson / JsonIter | **87,548.6** / 78,244.8 / 11,497.6 / 1,180.5 | **56,604.6** / 31,341.5 / 15,828.5 / 1,531.6 | **25,710.3** / 4,536.8 / 10,413.7 / 1,045.8 | **15,414.4** / 2,154.8 / 3,427.0 / 337.7 |
| **AST SetOne (P=8)** | **Sonic** / Sonic (`main`) / Sjson / JsonIter | **27,738.4** / 21,789.8 / 1,377.9 / 766.8 | **26,155.3** / 15,223.5 / 2,191.3 / 991.3 | **13,039.9** / 3,636.2 / 2,301.7 / 688.7 | **6,062.2** / 1,633.7 / 450.6 / 222.1 |
| **AST LoadAll / Interface (P=8)** | **Sonic** vs Sonic (`main`) | **23,844.7** / **5,761.2** vs 16,918.7 / 3,870.6 | **27,043.0** / **7,691.8** vs 15,260.6 / 4,293.2 | **14,727.9** / **3,988.8** vs 6,614.0 / 2,450.0 | **5,635.2** / **1,367.4** vs 2,635.3 / 777.3 |

### Small (`Book`-schema payload, `365 B` UTF-8) & Large ([`twitter.json`](./testdata/twitter.json), `631,514 B` ≈ `631.5 kB` / `616.7 KiB`) — Binding (`-cpu=1`, MB/s, higher is better)

> Note: Throughput denominators match the exact measured JSON inputs (`365 B` UTF-8 for Small; `631,514 B` for [`testdata/twitter.json`](./testdata/twitter.json)).

| Payload & Op | Library / Version | AMD64 | ARM64 | RVA22 | RVA23 | AMD64 Alloc (B/op) |
|---|---|---:|---:|---:|---:|---:|
| **Small `365 B` — Encode** | **Sonic_Fast** / **Sonic** | 436.0 / **438.0** | **606.7** / 585.9 | **432.1** / 426.3 | **165.7** / 158.0 | 1 (384 B) |
| | Sonic_Fast / Sonic (`main`) | 421.5 / 398.3 | 265.4 / 240.8 | 169.2 / 169.2 | 59.4 / 59.2 | 2 (400 B) |
| | GoJson / JsonIter / StdLib | 376.0 / 260.8 / 153.0 | 378.1 / 297.1 / 185.8 | 226.8 / 170.8 / 162.9 | 118.0 / 75.9 / 58.6 | 1 / 2 / 1 |
| **Small `365 B` — Decode** | **Sonic_Fast** / **Sonic** | 192.4 / 172.6 | **256.8** / 235.8 | **181.8** / 168.8 | **71.1** / 60.8 | 7 (435 B) / 8 (531 B) |
| | Sonic_Fast / Sonic (`main`) | **198.1** / 183.1 | 205.9 / 188.8 | 26.7 / 26.9 | 14.9 / 15.0 | 9 (528 B) / 16 (584 B) |
| | GoJson / JsonIter / StdLib | 165.5 / 125.0 / 64.4 | 209.5 / 161.9 / 84.7 | 122.8 / 83.6 / 29.6 | 56.0 / 41.8 / 22.8 | 19 / 31 / 11 |
| **Large `631.5 kB` — Encode** | **Sonic_Fast** / **Sonic** | **2,404.2** / 2,115.9 | **3,232.3** / 2,840.2 | **3,142.7** / 2,586.9 | **904.1** / 812.2 | 1 (262,146 B) |
| | Sonic_Fast / Sonic (`main`) | 2,081.9 / 1,616.9 | 1,404.4 / 1,208.1 | 741.6 / 742.1 | 274.4 / 278.0 | 106 (272,148 B) |
| | GoJson / JsonIter / StdLib | 1,111.8 / 755.4 / 703.7 | 1,237.1 / 891.1 / 811.0 | 970.1 / 627.0 / 708.0 | 394.4 / 258.6 / 270.5 | 119 / 418 / 466 |
| **Large `631.5 kB` — Decode** | **Sonic_Fast** / **Sonic** | 665.4 / 624.7 | **895.6** / 844.3 | **627.2** / 592.3 | **263.2** / 233.7 | 1,021 (180,848 B) / 834 (252,337 B) |
| | Sonic_Fast / Sonic (`main`) | **678.5** / 585.3 | 847.4 / 741.7 | 80.5 / 79.7 | 42.8 / 43.4 | 1,393 (329,545 B) / 4,244 (425,114 B) |
| | GoJson / JsonIter / StdLib | 386.2 / 282.9 / 201.5 | 510.0 / 329.0 / 246.2 | 411.4 / 209.2 / 93.9 | 133.1 / 89.8 / 69.2 | 2,793 / 17,851 / 4,589 |

See [scripts/bench.sh](./scripts/bench.sh) to run the repository's general benchmark suites locally (note: `scripts/bench.sh` uses standard `go test -bench` defaults rather than the `GOMEMLIMIT=64MiB` snapshot harness above).

## How It Works

See [docs/INTRODUCTION.md](./docs/INTRODUCTION.md).

## Usage

### Marshal / Unmarshal and Basic Query

Default native encoding (`sonic.ConfigDefault`) outputs RFC 8259-compliant JSON without sorting map keys or escaping HTML characters (`<`, `>`, `&`); both behaviors are valid under RFC 8259 (see [Sort Map Keys](#sort-map-keys) and [Escape HTML](#escape-html) if you need `encoding/json`-style output). See [Compatibility & Presets](#compatibility--presets) for other differences from `encoding/json`.

```go
package main

import (
	"fmt"
	"log"

	"github.com/bytedance/sonic"
)

type Record struct {
	ID int `json:"id"`
}

func main() {
	buf, err := sonic.Marshal(Record{ID: 7})
	if err != nil {
		log.Fatal(err)
	}

	var dst Record
	if err := sonic.Unmarshal(buf, &dst); err != nil {
		log.Fatal(err)
	}

	node, err := sonic.Get(buf, "id")
	if err != nil {
		log.Fatal(err)
	}
	id, err := node.Int64()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(dst.ID, id) // 7 7
}
```

### Streaming I/O

Sonic supports encoding values to an `io.Writer` and decoding consecutive JSON values from an `io.Reader`.

- **Stream Encoder**

```go
package main

import (
	"bytes"
	"fmt"
	"log"

	"github.com/bytedance/sonic"
)

func main() {
	var w bytes.Buffer
	enc := sonic.ConfigDefault.NewEncoder(&w)
	if err := enc.Encode(map[string]any{"a": "b"}); err != nil {
		log.Fatal(err)
	}
	if err := enc.Encode(1); err != nil {
		log.Fatal(err)
	}
	fmt.Print(w.String())
	// Output:
	// {"a":"b"}
	// 1
}
```

- **Stream Decoder**

Declare a fresh target per iteration for independent records (reusing a non-empty map merges keys across values rather than clearing it). Check `errors.Is(err, io.EOF)` to detect end-of-stream. If your protocol requires exactly one root JSON value with no trailing values, verify that separately.

```go
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"strings"

	"github.com/bytedance/sonic"
)

func main() {
	dec := sonic.ConfigDefault.NewDecoder(strings.NewReader(`{"id":1}{"id":2}`))
	for {
		var item struct{ ID int }
		err := dec.Decode(&item)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(item.ID) // 1, then 2
	}
}
```

### `UseNumber` and `UseInt64`

When decoding into `any` (`interface{}`), numbers default to `float64`. Use `UseNumber()` to preserve exact lexical numbers (such as 64-bit integers beyond `float64` precision) as `json.Number`, or `UseInt64()` to decode integer tokens into `int64` (choose one rather than stacking both). On `ast.Node`, numeric accessors return `(value, error)`.

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/decoder"
)

func main() {
	// Default float64
	var f any
	if err := decoder.NewDecoder(`1`).Decode(&f); err != nil {
		log.Fatal(err)
	}

	// Preserve exact digits as json.Number (e.g. > 2^53)
	var num any
	dc := decoder.NewDecoder(`9007199254740993`)
	dc.UseNumber()
	if err := dc.Decode(&num); err != nil {
		log.Fatal(err)
	}

	// Decode integers as int64
	var i64 any
	dc = decoder.NewDecoder(`42`)
	dc.UseInt64()
	if err := dc.Decode(&i64); err != nil {
		log.Fatal(err)
	}

	// AST number accessors
	root, err := sonic.GetFromString(`9007199254740993`)
	if err != nil {
		log.Fatal(err)
	}
	jn, err := root.Number()
	if err != nil {
		log.Fatal(err)
	}
	ifaceNum, err := root.InterfaceUseNumber()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("%T %v | %T %v | %T %v | ast=%v\n",
		f, f, num.(json.Number), num, i64.(int64), i64, jn == ifaceNum.(json.Number))
}
```

### Sort Map Keys

RFC 8259 defines JSON objects as unordered name/value collections, so Sonic does not sort map keys by default. Enable `Config{SortMapKeys: true}` (or `encoder.SortMapKeys`) when deterministic key ordering is needed (for example, hashing, comparison, or cache keys); sorting cost depends on map size and key distribution. On `ast.Node`, call `SortKeys(recursive)` (pass `true` to sort nested objects recursively).

```go
package main

import (
	"fmt"
	"log"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/encoder"
)

func main() {
	m := map[string]any{"b": 2, "a": 1}
	out, err := encoder.Encode(m, encoder.SortMapKeys)
	if err != nil {
		log.Fatal(err)
	}

	root, err := sonic.Get([]byte(`{"b":2,"a":1}`))
	if err != nil {
		log.Fatal(err)
	}
	if err := root.SortKeys(false); err != nil {
		log.Fatal(err)
	}
	astOut, err := root.MarshalJSON()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(string(out), string(astOut)) // {"a":1,"b":2} {"a":1,"b":2}
}
```

### Escape HTML

RFC 8259 does not require escaping `<`, `>`, or `&`, so Sonic leaves them unescaped by default. Enable `Config{EscapeHTML: true}` or `encoder.EscapeHTML` when embedding JSON in HTML contexts (matching `encoding/json.HTMLEscape`); escaping cost depends on string content and payload shape.

```go
package main

import (
	"fmt"
	"log"

	"github.com/bytedance/sonic/encoder"
)

func main() {
	v := map[string]string{"&&": "<>"}
	ret, err := encoder.Encode(v, encoder.EscapeHTML)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(ret)) // {"\u0026\u0026":"\u003c\u003e"}
}
```

### Compact Format (`CompactMarshaler`)

Sonic encodes standard Go structs, maps, and slices as compact JSON by default. On the native backend, values implementing `json.Marshaler` (including `json.RawMessage`) or `JSONAppender` are validated for JSON syntax by default without stripping whitespace from the returned fragment; enable `Config{CompactMarshaler: true}` (or `encoder.CompactMarshaler`) to actively validate and compact their output.

### Error Handling & Mismatched Types

Syntax errors (malformed JSON) and type-mismatch errors (syntactically valid JSON that does not fit the target Go type) are distinct:
- On native Sonic, callers can inspect `decoder.SyntaxError` and `*decoder.MismatchTypeError` with `errors.As` (do not rely on the compatibility backend or arbitrary custom `UnmarshalJSON` implementations returning the same concrete error types or exact diagnostic text).
- When a type mismatch occurs, Sonic returns an error while other compatible fields may already have been written. Do not rely on which mismatch is reported when multiple fields mismatch. If you need all-or-nothing updates, decode into an isolated temporary value (without sharing mutable slices, maps, or pointers with the destination) and assign on success.

```go
package main

import (
	"errors"
	"fmt"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/decoder"
)

func main() {
	var generic any
	if err := sonic.UnmarshalString("[[[}]]", &generic); err != nil {
		var syn decoder.SyntaxError
		if errors.As(err, &syn) {
			fmt.Println("syntax error at pos:", syn.Pos)
		}
	}

	var data struct {
		A int
		B int
	}
	if err := sonic.UnmarshalString(`{"A":"1","B":2}`, &data); err != nil {
		var mis *decoder.MismatchTypeError
		if errors.As(err, &mis) {
			fmt.Println("mismatch at pos:", mis.Pos)
		}
	}
	fmt.Printf("partial result: %+v\n", data) // {A:0 B:2}
}
```

### `ast.Node` and Path APIs

`ast.Node` provides a lazy, mutable JSON AST alongside path lookup and raw-span patching APIs.

#### Single-Path Lookup and Root Access

Pass zero path arguments (`sonic.Get(buf)`) to wrap the root value; pass string keys and non-negative integer indices for nested lookup (do not pass `nil` as a root path segment).

```go
package main

import (
	"fmt"
	"log"

	"github.com/bytedance/sonic"
)

func main() {
	input := []byte(`{"key1":[{},{"key2":{"key3":[1,2,3]}}]}`)

	// No path arguments: root node
	root, err := sonic.Get(input)
	if err != nil {
		log.Fatal(err)
	}
	raw, err := root.Raw()
	if err != nil {
		log.Fatal(err)
	}

	// Single path with multiple segments: key1 -> [1] -> key2
	sub, err := sonic.Get(input, "key1", 1, "key2")
	if err != nil {
		log.Fatal(err)
	}
	val, err := sub.Get("key3").Index(2).Int64()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(len(raw), val) // 39 3
}
```

#### Multi-Path Lookup (`PathPlan`) and Raw-Span Patching (`PatchByPath`)

- **Repeated multi-path queries**: compile a reusable plan with `ast.CompilePathPlan(paths...)` and run `searcher.GetManyWithPlan(plan)` (or one-shot `searcher.GetManyByPath(paths...)`). Results align with caller path order; missing individual paths yield an empty node (`!node.Exists()`) without failing sibling paths, while malformed JSON returns a syntax error.
- **Targeted raw-span replacement**: `ast.PatchByPath` validates the full input document, locates existing target paths, and writes a new patched JSON buffer while preserving untouched bytes. Target paths must exist; invalid replacement JSON or overlapping/duplicate target spans return an error.

#### `ast.SearchOptions`

`ast.NewSearcher(str)` defaults to `ValidateJSON: true`, `CopyReturn: false`, `ConcurrentRead: false`. Note that `sonic.GetWithOptions(buf, opts, path...)` assigns `opts` **in full**, so explicitly set every boolean option you rely on:

```go
opts := ast.SearchOptions{
	CopyReturn:     true, // copy matched fragment so buf can be reused
	ValidateJSON:   true, // validate the matched target value
	ConcurrentRead: true, // prepare the returned node for concurrent reads
}
val, err := sonic.GetWithOptions(buf, opts, "key")
```

- **`ValidateJSON` scope**: on single-path lookup, `ValidateJSON` validates the located target value—it does **not** prove that unvisited sibling fields or trailing bytes after the root value are valid JSON. If you require whole-document syntax validation, call `sonic.Valid(buf)` (or `json.Valid(buf)`); if you also require valid UTF-8, validate UTF-8 separately (e.g., `utf8.Validate(buf)`).
- **`CopyReturn`**: copies the matched JSON fragment out of `buf`. If `CopyReturn` is `false` with `GetWithOptions(buf, ...)`, the returned node may borrow `buf`'s backing memory; do not mutate `buf` while holding the node.
- **`ConcurrentRead`**: makes read operations on the returned node safe for concurrent goroutines (concurrent mutation is still not supported).

#### Modification and Serialization

Use `ast.NewBool`, `ast.NewString`, etc. to construct nodes, prefer key-based `Unset(key)` over positional indices on objects, and call `MarshalJSON()` (or `json.Marshal(&root)` with a node pointer) to serialize.

```go
package main

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"
)

func main() {
	root, err := sonic.Get([]byte(`{"a":1}`))
	if err != nil {
		log.Fatal(err)
	}

	existed, err := root.Set("key4", ast.NewBool(true))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("existed before Set:", existed, "valid:", root.Get("key4").Valid())

	existed, err = root.Unset("key4")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("existed before Unset:", existed, "exists now:", root.Get("key4").Exists())

	buf, err := root.MarshalJSON()
	if err != nil {
		log.Fatal(err)
	}
	stdBuf, err := json.Marshal(&root) // pass pointer to ast.Node
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(buf), string(buf) == string(stdBuf)) // {"a":1} true
}
```

#### `ast.Node` API Quick Reference

- **State & checks**: `Exists()`, `Valid()`, `Check()`, `Error()` (note: `Valid()` / `Check()` inspect node state, not whole-document RFC compliance)
- **Lookup**: `Get()`, `Index()`, `IndexPair()`, `IndexOrGet()`, `GetByPath()`
- **Conversions**: `Int64()`, `Float64()`, `String()`, `Number()`, `Bool()`, `Map()`, `MapUseNumber()`, `MapUseNode()`, `Array()`, `ArrayUseNumber()`, `ArrayUseNode()`, `Interface()`, `InterfaceUseNumber()`, `InterfaceUseNode()`
- **Constructors**: `NewRaw()`, `NewNumber()`, `NewNull()`, `NewBool()`, `NewString()`, `NewObject()`, `NewArray()`
- **Iteration**: `Values()`, `Properties()`, `ForEach()`
- **Modification**: `Set()`, `SetByIndex()`, `Add()`, `Unset()`, `UnsetByIndex()`, `SortKeys()`
- **Loading & serialization**: `Load()`, `LoadAll()`, `Raw()`, `MarshalJSON()`

### `ast.Visitor` (`ast.Preorder`)

`ast.Preorder` performs a SAX-style preorder traversal over a JSON string, invoking caller-supplied `ast.Visitor` callbacks and returning an `error`. Capacity arguments passed to `OnObjectBegin` / `OnArrayBegin` are hints rather than guaranteed final element counts. Whether a result tree is allocated (and its memory footprint) depends on your visitor implementation.

```go
func Preorder(str string, visitor Visitor, opts *VisitorOptions) error

type Visitor interface {
	OnNull() error
	OnBool(v bool) error
	OnString(v string) error
	OnInt64(v int64, n json.Number) error
	OnFloat64(v float64, n json.Number) error
	OnObjectBegin(capacity int) error
	OnObjectKey(key string) error
	OnObjectEnd() error
	OnArrayBegin(capacity int) error
	OnArrayEnd() error
}
```

See [ast/visitor.go](./ast/visitor.go) and the demo visitor in [ast/visitor_test.go](./ast/visitor_test.go).

## Compatibility & Presets

Sonic provides three frozen presets (`sonic.API`) alongside custom `sonic.Config{...}.Froze()` configurations:

| Preset / Backend | Configured Settings | Scope & Guarantees |
|---|---|---|
| `ConfigDefault` | Zero-value `Config{}` | Native encoder does not sort map keys or escape HTML by default. Differences from `encoding/json` are not limited to those two flags (see [`compatibility/`](./compatibility/README.md)). |
| `ConfigStd` | `EscapeHTML`, `SortMapKeys`, `CompactMarshaler`, `CopyString`, `ValidateString` | Aims for closer compatibility with `encoding/json`, not byte-for-byte parity across every edge input, error string, or custom callback. |
| `ConfigFastest` | `NoValidateJSONMarshaler`, `NoValidateJSONSkip` | Skips JSON syntax validation on `json.Marshaler` outputs and eligible skipped decoder subtrees. Does **not** enable `NoQuoteTextMarshaler` or disable all JSON validation. |
| Compatibility backend (`-tags=sonic_compat` or unsupported targets) | Delegates to active Go `encoding/json` | Forwards supported settings such as `EscapeHTML`, `UseNumber`, and `DisallowUnknownFields`; native-only options (e.g. `CaseSensitive`) need not take effect. Use `sonic.APIKind` (`UseSonicJSON` vs `UseStdJSON`) to inspect the active backend; presets do **not** all become `ConfigStd`. |

> Note: Decoding a JSON object into an existing `map[K]Struct` entry replaces the map entry with a newly decoded value (matching `encoding/json`) rather than merging fields into the previous struct value.

## Tips

### Pretouch

Sonic compiles and caches immutable encoder VM programs and decoder plans on first encounter of each Go type (runtime `golang-asm` JIT compilation has been removed). For large nested schemas or strict cold-start tail-latency budgets, call `sonic.Pretouch()` or `sonic.PretouchMany()` at startup:

```go
package main

import (
	"log"
	"reflect"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/option"
)

type ServicePayload struct {
	ID   int64
	Name string
}

func init() {
	if err := sonic.PretouchMany(
		[]reflect.Type{reflect.TypeOf(ServicePayload{})},
		option.WithCompileRecursiveDepth(1),
		option.WithCompileMaxInlineDepth(16),
	); err != nil {
		log.Fatal(err)
	}
}
```

### String Ownership, `CopyString`, and `[]byte` vs `string`

Ownership depends on the entry point and options—avoid assuming uniform zero-copy or uniform full-copy across all APIs:

| Entry Point / Type | Ownership Contract | Guidance |
|---|---|---|
| `sonic.Unmarshal(buf []byte, &v)` | Native decoder copies decoded built-in `string` values and diagnostic error sources out of `buf`, so `buf` may be mutated or reused after `Unmarshal` returns (do not mutate `buf` concurrently during the call; custom `UnmarshalJSON` implementations remain responsible for copying their `[]byte` argument if retained). | Safe default for reusable I/O buffers. Note that enabling `ValidateString` on invalid UTF-8 may also allocate a repaired input copy. |
| `sonic.UnmarshalString(s string, &v)` | With `CopyString: false` (`ConfigDefault`), unescaped decoded strings may borrow substrings of `s`; escaped strings are decoded into fresh storage. With `CopyString: true`, decoded strings are detached from `s`. | Enable `Config{CopyString: true}.Froze()` (or `decoder.CopyString()`) when caching small strings extracted from large source documents. |
| `sonic.Get(buf, path...)` | Copies the **matched JSON fragment** out of `buf` (does not require copying the entire document upfront). | Safe when `buf` will be reused. |
| `sonic.GetFromString(s, path...)` | **Borrows from `s` by default**; retaining a small returned node can keep the entire source string alive. | Use for short-lived queries; use **`sonic.GetCopyFromString(s, path...)`** when caching small subtrees long-term. |
| `sonic.GetWithOptions(buf, opts, ...)` | Applies `opts` as a whole; `CopyReturn: false` allows the returned node to borrow `buf`. | Set `CopyReturn: true` if `buf` will be mutated/reused. |
| `json.RawMessage` vs `sonic.NoCopyRawMessage` | `json.RawMessage` is detached on mutable inputs; `sonic.NoCopyRawMessage` allows native zero-copy borrowing only on immutable `string` inputs with `CopyString: false`. | Do not treat `NoCopyRawMessage` as guaranteed aliasing on `[]byte` or streaming `io.Reader` paths. |
| `StreamDecoder` | Decoded values and library-generated error sources are detached from reused internal reader buffers. | Safe across consecutive `Decode` calls. |
| `sonic.MarshalString` / `cfg.MarshalToString` | On native backends, avoids a final `[]byte`-to-`string` copy after encoding (serialization itself still allocates the output buffer). | Prefer when the caller needs a `string` directly. |

### `encoding.TextMarshaler` (`NoQuoteTextMarshaler`)

By default, Sonic quotes and escapes strings returned by `encoding.TextMarshaler`. If your `MarshalText()` implementation already produces a valid JSON representation (properly quoted and internally escaped per RFC 8259), you may opt into `Config{NoQuoteTextMarshaler: true}` or `encoder.NoQuoteTextMarshaler`. Merely having surrounding quotes does **not** substitute for escaping internal special characters.

### Choosing Between `Unmarshal`, `ast.Node` / Path APIs, and `ast.Visitor`

- **Known target schema & all fields needed**: call `Unmarshal` / `UnmarshalString` directly.
- **Single or few fields from a large payload**: use `sonic.Get` / `GetFromString` / `GetCopyFromString`, or combine path lookup with struct decoding:

```go
// import "github.com/bytedance/sonic"

type User struct {
	ID int64 `json:"id"`
}

func readUser(src string, index int) (User, error) {
	node, err := sonic.GetFromString(src, "statuses", index, "user")
	if err != nil {
		return User{}, err
	}
	raw, err := node.Raw()
	if err != nil {
		return User{}, err
	}
	var u User
	if err := sonic.UnmarshalString(raw, &u); err != nil {
		return User{}, err
	}
	return u, nil
}
```

- **Fixed set of paths across many documents**: precompile with `ast.CompilePathPlan` and call `GetManyWithPlan`.
- **Sharing a read-only `ast.Node` across goroutines**: `ast.Node` is lazy by default and **not** safe for concurrent reads until loaded (or fetched with `ast.SearchOptions{ConcurrentRead: true}`). Load and check errors **before** publishing to other goroutines, and never mutate concurrently:

```go
root, err := sonic.GetFromString(src)
if err != nil {
	return err
}
user := root.GetByPath("statuses", 3, "user")
if err := user.LoadAll(); err != nil {
	return err
}
go readOnlyConsumer(user)
```

- **Custom non-standard target tree in one event pass**: use `ast.Preorder` with `ast.Visitor`. Measure against direct decoding on your actual data rather than assuming one API is universally faster.

### Pool Buffer Limits

Sonic pools scratch buffers in paths such as `encoder.Encode` and `ast.Node.MarshalJSON`. To bound peak pooled memory under high load (see [issue 614](https://github.com/bytedance/sonic/issues/614)), adjust the buffer-size variables in [`option/option.go`](./option/option.go) (also documented on [pkg.go.dev](https://pkg.go.dev/github.com/bytedance/sonic/option#pkg-variables)).

### Faster JSON Skip (Trusted Inputs Only)

By default, Sonic validates skipped JSON values using a full structural state machine (`internal/native/skip_go.go`) when skipping unknown/mismatched fields or encoding `json.Marshaler` values. For **trusted** inputs where strict syntax validation of skipped values is unnecessary, you can opt into:

- `Config.NoValidateJSONSkip`: skips syntax validation on eligible skipped values during decoding (such as unknown fields, mismatched values, and extra array elements)
- `Config.NoValidateJSONMarshaler`: skips syntax validation of JSON returned by `json.Marshaler`
- `ast.SearchOptions.ValidateJSON: false`: skips syntax validation of the matched value during single-path AST lookup

## External JSON-Path Ecosystem

Sonic's native path APIs accept explicit string keys and non-negative integer indices rather than full GJSON expression syntax. For GJSON-style query expressions accelerated with Sonic primitives, see the external wrapper project [cloudwego/gjson](https://github.com/cloudwego/gjson).

## Community

Sonic is a subproject of [CloudWeGo](https://www.cloudwego.io/). We are committed to building a cloud native ecosystem.
