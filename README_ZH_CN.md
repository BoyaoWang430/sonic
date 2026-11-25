# Sonic

[English](README.md) | 中文

高性能 Go JSON 序列化与反序列化库，基于共享 Go 语义核心（`OptDec` 解码器、表驱动编码 VM 与惰性/流式 `ast`）以及多架构有界 Plan 9 SIMD 内核与纯 Go 标量原语构建，无运行期 JIT 机器码生成，无 `//go:linkname` 私有运行时依赖。

## 依赖与后端

- **Go**：`1.20`–`1.27`（已移除全部 `//go:linkname` 与运行期 JIT 依赖，不再需要 `-ldflags="-checklinkname=0"`）。注：工作区中的独立测试模块（如 `compatibility/`）在其各自的 `go.mod` 中有独立版本要求。
- **操作系统**：Linux / macOS / Windows
- **架构、编译标签与运行时模式**：

| 配置 | 执行后端 | 说明 |
|---|---|---|
| **AMD64** 默认构建（`go1.20+`） | 原生 Sonic Go 核心 + Plan 9 SIMD 内核 | 根据实际 CPU 与 OS 向量状态支持情况动态分派 AVX2 / SSSE3 / SSE2，不假定所有 AMD64 机器均支持 AVX2。 |
| **ARM64** 默认构建（`go1.20+`） | 原生 Sonic Go 核心 + Plan 9 NEON 内核 | 在适用热点路径调用 AArch64 NEON 汇编内核。 |
| **RISC-V 64** 默认构建（`go1.26+`，`GORISCV64=rva22u64` / `rva23u64`） | 原生 Sonic Go 核心 + Plan 9 RISC-V 内核 | `rva22u64` 选用标量 + Zbb 汇编；`rva23u64` 启用 RVV 1.0 向量内核。默认 `rva20u64` 回退至兼容后端。 |
| 运行时 `SONIC_MODE=noavx2 \| nossse3 \| scalar` | 原生 Sonic Go 核心（限制运行时内核分派档位） | 仅在运行期限制 SIMD 分派档位，不会从二进制中移除汇编，也不是切换包实现的编译标签。 |
| 编译期 `-tags=sonic_scalar`（`amd64` / `arm64` / `riscv64`，`go1.20+`） | 原生 Sonic Go 核心 + 纯 Go 标量内核 | 编译零个 `.s` 汇编文件，同时保留 Sonic 原生语义（不等价于 `-tags=sonic_compat`）。 |
| 编译期 `-tags=sonic_compat` 或未支持目标（32 位、`wasm`、`rva20u64` 等） | 标准库兼容后端（`encoding/json`） | 根包编解码委托当前 Go 工具链的 `encoding/json`（详见[兼容性与预设](#兼容性与预设)）。 |

## 特色

- 运行时对象绑定：业务类型无需预生成编解码器，运行期亦不生成机器码
- 完备的 JSON 编解码、语法校验、路径检索、AST 操作、原文片段替换与流式遍历 API
- 在 AMD64、ARM64 与 RISC-V 64 上均具备高单核与多核吞吐

## 接口

详见 [go.dev](https://pkg.go.dev/github.com/bytedance/sonic)（未发布分支的新增接口请直接参阅仓库源码）。

## 基准测试

在 **AMD64**、**ARM64** 与 **RISC-V 64（`rva22u64` / `rva23u64`）** 四大平台上，移除运行期 JIT 与 `//go:linkname` 后的多架构原生 SIMD + 预编译执行计划架构在小、中、大报文的**单核与多核并发**主力场景中均保持显著领先。

**快照出处与测试口径**（每项 5 轮中位数，`-benchtime=300ms`，`GOMEMLIMIT=64MiB GOGC=off SONIC_NO_ASYNC_GC=1`；单核 `-cpu=1` 与并发 `-cpu=8`）：
- **快照版本**：本节为留存对比快照，对比基线为上游旧版 `origin/main`（`4640e45`——AMD64 为旧版 JIT/loader，ARM64 为旧版 `optdec`/C-NEON，RISC-V 回退至标准库 `encoding/json` 兼容后端）。四平台候选数据均在本分支统一的 Go 与 Plan 9 SIMD 实现上实测采集。此处展示的是上述版本在对应实机与口径下的结果，不构成对任意硬件、Go 版本或默认 GC 配置的绝对承诺。
- **为何采用 `GOMEMLIMIT=64MiB GOGC=off SONIC_NO_ASYNC_GC=1`**：在独立微基准下，默认 `GOGC=100` 按 `2×` 常驻活堆触发 GC，会反向奖励启动阶段静态预分配大量内存或大对象池的库（例如 `GoJson` 在 `init()` 预分配约 17 MB，旧版 `main` ARM64 在 `P=8` 常驻约 19 MB）。为所有库配置相同的 `64 MiB` Go 软内存上限，使单核与并发场景在统一 Go GC 配置下真实计入标记/清扫与分配成本（注：`GOMEMLIMIT` 为软堆上限而非相同 RSS 上限，`SONIC_NO_ASYNC_GC=1` 用于关闭测试辅助代码中的强制后台 GC 循环）。
- **实测环境**：
  - **AMD64**：Intel Xeon Platinum 8336C @ 2.30 GHz（Linux，Go 1.27.3）
  - **ARM64**：ARM Neoverse-N2 @ 3.10 GHz（Linux，Go 1.27.3，单 NUMA 节点 `numactl --membind=0 taskset -c 0-7`）
  - **RISC-V RVA22**：RV64GC + B（`GORISCV64=rva22u64`，Linux，Go 1.26.0）
  - **RISC-V RVA23**：RV64GCV + Zvbb（`GORISCV64=rva23u64`，Linux，Go 1.27.3，单 NUMA 节点 `numactl --membind=1 taskset -c 40-47`）
- **第三方基线**：`goccy/go-json v0.9.11`、`json-iterator/go v1.1.12`、`tidwall/gjson v1.14.3`、`tidwall/sjson v1.2.5` 与 Go 标准库 `encoding/json`。
- **基准标签说明（`Sonic` 与 `Sonic_Fast`）**：
  - **编码基准**（[`encoder/encoder_test.go`](./encoder/encoder_test.go)）：`Sonic` 开启 `SortMapKeys | EscapeHTML | CompactMarshaler`；`Sonic_Fast` 传入 `0`（Generic）或 `NoQuoteTextMarshaler`（Binding）。
  - **解码基准**（[`decoder/decoder_test.go`](./decoder/decoder_test.go)）：两者均调用 `decoder.NewDecoder(TwitterJson).Decode(&dst)` 解到全新目标；`Sonic` 开启 `CopyString()`，`Sonic_Fast` 关闭 `CopyString`（从不可变 `string` 借用无转义字符串）。二者是具体基准用例的选项对照，不能直接等同于 `ConfigDefault.Unmarshal([]byte)` 与 `ConfigFastest.Unmarshal([]byte)`。

### 综合几何平均加速比

下表每项倍数为同平台、同场景下逐项吞吐比（`候选 MB/s ÷ 基线 MB/s`）的等权几何平均，不包含 AST 与 Validate 用例。在 RISC-V 平台上，旧版 `Sonic (main)` 回退至标准库 `encoding/json`，因此 RISC-V 相对 `main` 的倍数反映原生 Sonic 相对旧兼容层的收益，而非两个原生后端的差异。

**单核（`-cpu=1`，8 项编解码用例：Medium Generic/Binding 编解码 + Small/Large Binding 编解码）**

| 平台 | `Sonic_Fast` vs `Sonic_Fast (main)` | `Sonic` vs `Sonic (main)` | `Sonic_Fast` vs `GoJson` | `Sonic_Fast` vs `JsonIter` | `Sonic_Fast` vs `StdLib` |
|---|---:|---:|---:|---:|---:|
| **AMD64** | **1.19x** | **1.23x** | **2.15x** | **2.77x** | **3.60x** |
| **ARM64** | **1.79x** | **1.78x** | **2.41x** | **3.01x** | **3.94x** |
| **RISC-V RVA22** | **5.31x** | **4.55x** | **2.41x** | **3.33x** | **5.01x** |
| **RISC-V RVA23** | **4.62x** | **3.96x** | **2.53x** | **2.86x** | **3.99x** |

**并发（`-cpu=8`，4 项中型报文编解码用例；体现总吞吐而非单请求延迟）**

| 平台 | `Sonic_Fast` vs `Sonic_Fast (main)` | `Sonic` vs `Sonic (main)` | `Sonic_Fast` vs `GoJson` | `Sonic_Fast` vs `JsonIter` | `Sonic_Fast` vs `StdLib` |
|---|---:|---:|---:|---:|---:|
| **AMD64** | **1.50x** | **1.65x** | **3.48x** | **3.68x** | **3.59x** |
| **ARM64** | **1.93x** | **1.94x** | **3.79x** | **3.94x** | **4.12x** |
| **RISC-V RVA22** | **6.16x** | **5.16x** | **2.81x** | **4.66x** | **5.77x** |
| **RISC-V RVA23** | **4.42x** | **3.94x** | **3.78x** | **3.35x** | **3.88x** |

### 四平台核心性能对比图（中型报文 `13,035 B`：单核 `1C` 与并发 `P=8`）

![AMD64 基准测试](./docs/imgs/bench-amd64.png)

<details>
<summary><strong>ARM64（ARM Neoverse-N2）对比图</strong></summary>

![ARM64 基准测试](./docs/imgs/bench-arm64.png)

</details>

<details>
<summary><strong>RISC-V RVA22（<code>rva22u64</code>）对比图</strong></summary>

![RISC-V RVA22 基准测试](./docs/imgs/bench-riscv-rva22.png)

</details>

<details>
<summary><strong>RISC-V RVA23（<code>rva23u64</code>，RVV 1.0）对比图</strong></summary>

![RISC-V RVA23 基准测试](./docs/imgs/bench-riscv-rva23.png)

</details>

### 中型报文（[`TwitterJson`](./decoder/testdata_test.go#L28)，`13,035 B` ≈ `13.0 kB`，300+ 键，6 层）— 单核（`-cpu=1`，单位 MB/s，越高越好）

> 说明：下表各行均以完整 `TwitterJson` 长度（`13,035 B`）作为 `b.SetBytes` 吞吐分母；对于 `AST GetOne` 与 `AST SetOne`，MB/s 反映定位/修改整篇报文中的单条路径的等效吞吐，并非逐字节物化全文。分配列仅在 **AMD64** 上测得，不外推至其他架构。

| 场景 | 库 / 版本 | AMD64 | ARM64 | RVA22 | RVA23 | AMD64 分配 (B/op) |
|---|---|---:|---:|---:|---:|---:|
| **Encoder Generic** | **Sonic_Fast** | **782.5** | **964.0** | **722.8** | **297.2** | 1 (9,472 B) |
|   | **Sonic** | 401.0 | 576.9 | 433.0 | 174.4 | 1 (9,472 B) |
|   | Sonic_Fast (`main`) | 515.2 | 357.6 | 104.0 | 80.3 | 40 (13,136 B) |
|   | Sonic (`main`) | 314.1 | 281.9 | 103.9 | 80.2 | 40 (13,136 B) |
|   | GoJson | 152.2 | 174.4 | 122.6 | 46.7 | 55 (26,877 B) |
|   | JsonIter | 244.2 | 291.1 | 189.9 | 83.6 | 153 (17,984 B) |
|   | StdLib (`encoding/json`) | 218.2 | 292.0 | 104.0 | 79.7 | 8 (9,576 B) |
| **Encoder Binding** | **Sonic_Fast** | **2,259.3** | **3,223.9** | **2,141.7** | 848.9 | 1 (9,472 B) |
|   | **Sonic** | 2,059.7 | 2,895.7 | 1,941.8 | **863.9** | 1 (9,472 B) |
|   | Sonic_Fast (`main`) | 2,061.9 | 1,013.3 | 610.3 | 182.6 | 2 (9,488 B) |
|   | Sonic (`main`) | 1,797.5 | 900.6 | 608.8 | 181.3 | 2 (9,488 B) |
|   | GoJson | 1,193.2 | 1,325.4 | 937.6 | 297.0 | 1 (9,472 B) |
|   | JsonIter | 491.2 | 598.1 | 435.3 | 201.7 | 2 (9,480 B) |
|   | StdLib (`encoding/json`) | 555.0 | 612.6 | 625.7 | 156.7 | 3 (9,504 B) |
| **Decoder Generic** | **Sonic_Fast** | **393.8** | **526.9** | **276.2** | **113.5** | 239 (28,200 B) |
|   | **Sonic** | 341.3 | 416.6 | 231.3 | 93.2 | 227 (35,672 B) |
|   | Sonic_Fast (`main`) | 223.4 | 495.8 | 60.9 | 17.8 | 337 (47,560 B) |
|   | Sonic (`main`) | 186.3 | 346.1 | 61.5 | 17.8 | 747 (55,320 B) |
|   | GoJson | 113.5 | 141.1 | 99.0 | 36.3 | 996 (64,864 B) |
|   | JsonIter | 109.1 | 139.5 | 88.4 | 36.6 | 1,085 (54,216 B) |
|   | StdLib (`encoding/json`) | 77.3 | 97.6 | 68.7 | 22.1 | 931 (49,368 B) |
| **Decoder Binding** | **Sonic_Fast** | **800.0** | **1,004.9** | **630.4** | **230.7** | 22 (4,768 B) |
|   | **Sonic** | 730.3 | 935.8 | 575.6 | 199.1 | 22 (7,712 B) |
|   | Sonic_Fast (`main`) | 712.6 | 669.1 | 64.8 | 36.7 | 24 (6,576 B) |
|   | Sonic (`main`) | 575.2 | 602.5 | 64.8 | 36.8 | 127 (9,608 B) |
|   | GoJson | 327.6 | 425.1 | 296.0 | 103.2 | 49 (21,936 B) |
|   | JsonIter | 259.1 | 330.8 | 199.7 | 79.3 | 379 (14,536 B) |
|   | StdLib (`encoding/json`) | 202.1 | 243.1 | 71.8 | 56.8 | 70 (8,912 B) |
| **Validate** | **Sonic** | **2,041.0** | **2,140.3** | **1,110.3** | **518.5** | 0 (0 B) |
|   | Sonic (`main`) | 1,367.5 | 1,191.2 | 245.9 | 286.1 | 0 (0 B) |
|   | StdLib (`encoding/json`) | 936.5 | 1,101.8 | 254.5 | 288.1 | 0 (0 B) |
| **AST GetOne** | **Sonic** | **10,847.7** | **7,067.4** | **3,249.2** | **2,377.7** | 0 (0 B) |
|   | Sonic (`main`) | 9,599.7 | 3,939.7 | 569.6 | 382.4 | 1 (32 B) |
|   | Gjson | 1,458.4 | 2,049.9 | 1,148.4 | 536.4 | 0 (0 B) |
|   | JsonIter | 177.0 | 225.4 | 139.5 | 58.4 | 635 (27,666 B) |
| **AST SetOne** | **Sonic** | **3,517.0** | **3,431.9** | **1,706.7** | **853.5** | 1 (1,024 B) |
|   | Sonic (`main`) | 2,744.3 | 1,943.1 | 461.4 | 255.7 | 2 (1,056 B) |
|   | Sjson | 265.9 | 422.0 | 326.2 | 99.7 | 10 (52,152 B) |
|   | JsonIter | 116.6 | 148.9 | 93.5 | 39.6 | 952 (45,120 B) |
| **AST LoadAll()** | **Sonic** | **3,129.3** | **3,642.2** | **2,002.9** | **903.8** | 4 (2,072 B) |
|   | Sonic (`main`) | 2,275.2 | 2,013.2 | 885.3 | 444.6 | 12 (2,944 B) |
| **AST Interface()** | **Sonic** | **707.6** | **843.6** | **497.3** | **184.0** | 87 (22,920 B) |
|   | Sonic (`main`) | 605.9 | 605.8 | 375.0 | 148.1 | 95 (23,392 B) |

### 中型报文（`13,035 B`）— 并发（`-cpu=8`，单位 MB/s，越高越好）

| 场景 | 库 / 版本 | AMD64 | ARM64 | RVA22 | RVA23 |
|---|---|---:|---:|---:|---:|
| **Encoder Generic (P=8)** | **Sonic_Fast** / **Sonic** | **4,284.9** / 2,789.0 | **7,413.6** / 4,451.5 | **4,814.9** / 3,296.9 | **1,504.9** / 1,287.6 |
| | Sonic_Fast / Sonic (`main`) | 2,574.5 / 1,523.4 | 2,349.1 / 1,853.6 | 434.4 / 436.7 | 641.0 / 639.8 |
| | GoJson / JsonIter / StdLib | 845.6 / 1,608.1 / 1,566.4 | 1,111.2 / 2,044.5 / 2,187.7 | 882.1 / 587.3 / 436.6 | 284.7 / 564.7 / 633.6 |
| **Encoder Binding (P=8)** | **Sonic_Fast** / **Sonic** | **15,447.5** / 14,409.8 | **21,020.4** / 19,517.2 | **14,217.9** / 13,306.3 | 5,929.6 / **6,232.3** |
| | Sonic_Fast / Sonic (`main`) | 10,982.1 / 9,132.9 | 7,792.6 / 6,783.1 | 4,434.0 / 4,441.0 | 1,390.0 / 1,396.4 |
| | GoJson / JsonIter / StdLib | 7,229.7 / 3,024.6 / 4,302.5 | 8,518.4 / 4,305.6 / 4,933.0 | 6,952.2 / 3,253.6 / 4,690.7 | 1,715.4 / 1,341.5 / 1,147.7 |
| **Decoder Generic (P=8)** | **Sonic_Fast** / **Sonic** | **2,710.8** / 2,317.6 | **3,731.0** / 3,134.5 | **1,882.8** / 1,593.2 | **782.1** / 655.9 |
| | Sonic_Fast / Sonic (`main`) | 1,449.2 / 1,199.8 | 3,480.9 / 2,423.3 | 447.1 / 445.5 | 135.8 / 139.8 |
| | GoJson / JsonIter / StdLib | 613.0 / 673.7 / 588.2 | 841.0 / 896.2 / 757.5 | 685.0 / 452.0 / 499.7 | 201.0 / 227.9 / 170.5 |
| **Decoder Binding (P=8)** | **Sonic_Fast** / **Sonic** | **6,050.2** / 5,442.1 | **7,814.7** / 7,220.9 | **4,674.7** / 4,279.3 | **1,902.0** / 1,629.8 |
| | Sonic_Fast / Sonic (`main`) | 5,260.9 / 4,113.2 | 5,101.4 / 4,516.6 | 487.2 / 488.4 | 288.3 / 285.4 |
| | GoJson / JsonIter / StdLib | 1,983.2 / 1,808.3 / 1,641.9 | 2,753.2 / 2,398.5 / 1,923.4 | 2,303.3 / 1,473.9 / 531.4 | 662.0 / 609.5 / 474.7 |
| **AST GetOne (P=8)** | **Sonic** / Sonic (`main`) / Gjson / JsonIter | **85,972.3** / 78,449.2 / 11,428.3 / 1,168.1 | **56,514.0** / 31,355.9 / 16,024.9 / 1,570.9 | **26,089.4** / 4,542.1 / 9,186.2 / 1,051.5 | **18,802.9** / 3,046.7 / 4,268.9 / 417.8 |
| **AST SetOne (P=8)** | **Sonic** / Sonic (`main`) / Sjson / JsonIter | **27,243.1** / 21,928.1 / 1,378.3 / 750.8 | **26,541.8** / 15,217.2 / 2,210.4 / 1,013.1 | **13,060.0** / 3,637.3 / 2,118.0 / 641.2 | **6,726.1** / 2,102.3 / 539.3 / 228.9 |
| **AST LoadAll / Interface (P=8)** | **Sonic** vs Sonic (`main`) | **23,334.7** / **4,018.2** vs 16,578.1 / 3,892.2 | **27,042.4** / **5,819.3** vs 15,151.0 / 4,277.1 | **14,740.6** / **3,252.8** vs 6,655.8 / 2,547.2 | **7,107.2** / **1,279.4** vs 3,313.7 / 1,027.8 |

### 小型（`Book` 结构报文，`365 B` UTF-8）与大型（[`twitter.json`](./testdata/twitter.json)，`631,514 B` ≈ `631.5 kB` / `616.7 KiB`）— 结构体绑定（`-cpu=1`，单位 MB/s，越高越好）

> 说明：吞吐分母与实际测量的 JSON 字节数一致（小型 `365 B` UTF-8；大型 [`testdata/twitter.json`](./testdata/twitter.json) 为 `631,514 B`）。

| 报文与操作 | 库 / 版本 | AMD64 | ARM64 | RVA22 | RVA23 | AMD64 分配 (B/op) |
|---|---|---:|---:|---:|---:|---:|
| **小型 `365 B` — Encode** | **Sonic_Fast** / **Sonic** | **452.8** / 431.8 | **607.8** / 584.7 | **426.4** / 413.9 | **167.1** / 162.7 | 1 (384 B) |
| | Sonic_Fast / Sonic (`main`) | 427.1 / 395.2 | 262.9 / 239.4 | 168.9 / 168.8 | 58.9 / 58.9 | 2 (400 B) |
| | GoJson / JsonIter / StdLib | 381.5 / 267.1 / 158.8 | 379.9 / 302.5 / 187.0 | 232.2 / 166.6 / 163.8 | 91.4 / 85.6 / 58.7 | 1 / 2 / 1 |
| **小型 `365 B` — Decode** | **Sonic_Fast** / **Sonic** | 191.7 / 174.6 | **263.3** / 237.5 | **185.8** / 171.6 | **72.8** / 61.2 | 7 (435 B) / 8 (531 B) |
| | Sonic_Fast / Sonic (`main`) | **202.8** / 182.6 | 206.1 / 190.3 | 26.7 / 26.6 | 14.9 / 14.8 | 9 (528 B) / 16 (584 B) |
| | GoJson / JsonIter / StdLib | 161.8 / 127.0 / 63.7 | 210.2 / 163.1 / 85.7 | 119.6 / 84.3 / 29.7 | 50.0 / 41.3 / 23.3 | 19 / 31 / 11 |
| **大型 `631.5 kB` — Encode** | **Sonic_Fast** / **Sonic** | **2,398.0** / 2,115.0 | **3,320.5** / 2,847.0 | **3,129.9** / 2,636.7 | **896.6** / 829.3 | 1 (262,146 B) |
| | Sonic_Fast / Sonic (`main`) | 1,967.9 / 1,684.0 | 1,395.3 / 1,202.3 | 734.7 / 738.8 | 246.3 / 246.4 | 106 (272,148 B) |
| | GoJson / JsonIter / StdLib | 1,083.1 / 756.0 / 723.4 | 1,251.2 / 901.4 / 824.3 | 976.7 / 635.0 / 712.6 | 336.6 / 275.5 / 213.0 | 119 / 418 / 466 |
| **大型 `631.5 kB` — Decode** | **Sonic_Fast** / **Sonic** | **683.4** / 652.5 | **913.9** / 857.6 | **619.9** / 586.7 | **247.8** / 226.7 | 1,021 (180,848 B) / 834 (252,337 B) |
| | Sonic_Fast / Sonic (`main`) | 676.4 / 565.1 | 842.7 / 742.5 | 79.2 / 79.9 | 42.1 / 41.9 | 1,393 (329,545 B) / 4,244 (425,114 B) |
| | GoJson / JsonIter / StdLib | 387.7 / 265.8 / 201.7 | 512.1 / 331.7 / 247.1 | 394.8 / 211.2 / 93.6 | 134.3 / 82.9 / 60.8 | 2,793 / 17,851 / 4,589 |

运行通用基准测试套件请参阅 [scripts/bench.sh](./scripts/bench.sh)（该脚本采用常规 `go test -bench` 默认口径，不同于上述 `GOMEMLIMIT=64MiB` 留存快照）。

## 工作原理

请参阅 [docs/INTRODUCTION_ZH_CN.md](./docs/INTRODUCTION_ZH_CN.md)。

## 使用方式

### 基础编解码与查询

原生默认配置（`sonic.ConfigDefault`）输出符合 RFC 8259 的 JSON，默认不对 map 键排序，也不对 `<`、`>`、`&` 做 HTML 专用转义（二者均符合 RFC 8259；如需接近 `encoding/json` 的输出格式，请参阅[对 map 键排序](#对-map-键排序)与[HTML 转义](#html-转义)）。与 `encoding/json` 的其他差异详见[兼容性与预设](#兼容性与预设)。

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

### 流式输入输出

Sonic 支持向 `io.Writer` 编码输出，以及从 `io.Reader` 逐条解码多个连续 JSON 值。

- **流式编码器**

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

- **流式解码器**

逐条解码独立记录时请在每次循环中声明新目标（复用非空 map 会合并多条记录的键，而不会自动清空）。使用 `errors.Is(err, io.EOF)` 判定流结束；若业务协议要求输入中仅允许出现一个根 JSON 值且不能有尾随值，请另行检查。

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
		fmt.Println(item.ID) // 先输出 1，再输出 2
	}
}
```

### `UseNumber` 与 `UseInt64`

解码到 `any`（`interface{}`）时，JSON 数字默认解码为 `float64`。需要保留精确数字文本（例如超出 `float64` 精度的 64 位整数）时使用 `UseNumber()` 解为 `json.Number`；需要将整型 token 解为 `int64` 时使用 `UseInt64()`（请按需二选一，不要同时叠加）。在 `ast.Node` 上，数字访问方法均返回 `(value, error)`。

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
	// 默认解码为 float64
	var f any
	if err := decoder.NewDecoder(`1`).Decode(&f); err != nil {
		log.Fatal(err)
	}

	// 使用 json.Number 保留精确数字文本（如 > 2^53）
	var num any
	dc := decoder.NewDecoder(`9007199254740993`)
	dc.UseNumber()
	if err := dc.Decode(&num); err != nil {
		log.Fatal(err)
	}

	// 将整数解码为 int64
	var i64 any
	dc = decoder.NewDecoder(`42`)
	dc.UseInt64()
	if err := dc.Decode(&i64); err != nil {
		log.Fatal(err)
	}

	// AST 数字访问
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

### 对 map 键排序

RFC 8259 将 JSON 对象定义为无序键值对集合，因此 Sonic 默认不对 map 键排序。在需要确定性输出顺序的场景（如摘要计算、字节比对、缓存键等），可启用 `Config{SortMapKeys: true}` 或 `encoder.SortMapKeys`（额外开销取决于键数量与分布）。在 `ast.Node` 上调用 `SortKeys(recursive)`（传入 `true` 表示递归排序子对象）。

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

### HTML 转义

RFC 8259 不要求转义 `<`、`>`、`&`，因此 Sonic 默认不启用 HTML 转义。若需将 JSON 嵌入 HTML 场景并对齐 `encoding/json.HTMLEscape`，可开启 `Config{EscapeHTML: true}` 或 `encoder.EscapeHTML`（转义开销取决于字符串内容与报文结构）。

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

### 紧凑格式（`CompactMarshaler`）

Sonic 默认将普通 Go 结构体、map、切片编码为紧凑 JSON。在原生后端下，对于实现了 `json.Marshaler`（含 `json.RawMessage`）或 `JSONAppender` 的值，Sonic 默认仅校验其返回片段的 JSON 语法而不主动剥离空白；开启 `Config{CompactMarshaler: true}` 或 `encoder.CompactMarshaler` 后会主动校验并压缩空白。

### 错误处理与类型不匹配

语法错误（输入不是合法 JSON）与类型不匹配错误（JSON 语法合法但无法绑定到目标 Go 类型）属于两类不同错误：
- 在原生 Sonic 路径下，可通过 `errors.As` 识别 `decoder.SyntaxError` 与 `*decoder.MismatchTypeError`（不要假设兼容后端或自定义 `UnmarshalJSON` 返回相同的具体错误类型与诊断文本）。
- 发生类型不匹配时会返回错误，同时其他可绑定的字段可能已被写入。不要依赖多处不匹配时具体报告哪一个；若需要“全成功或全不变”的语义，请先解码到独立的临时目标（不与原目标共享可变切片、map 或指针），成功后再替换。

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

### `ast.Node` 与路径 API

`ast.Node` 提供按需惰性解析的可变 JSON AST，并配套路径查找与原文片段替换 API。

#### 单路径查找与根节点

不传路径参数（`sonic.Get(buf)`）即获取根节点；嵌套查找传入字符串键与非负整数下标（不要传入 `nil` 分量表示根）。

```go
package main

import (
	"fmt"
	"log"

	"github.com/bytedance/sonic"
)

func main() {
	input := []byte(`{"key1":[{},{"key2":{"key3":[1,2,3]}}]}`)

	// 无路径参数：获取根节点
	root, err := sonic.Get(input)
	if err != nil {
		log.Fatal(err)
	}
	raw, err := root.Raw()
	if err != nil {
		log.Fatal(err)
	}

	// 单条路径的多个分量：key1 -> [1] -> key2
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

#### 多路径查询（`PathPlan`）与原文片段替换（`PatchByPath`）

- **同一批路径反复查询多份报文**：先用 `ast.CompilePathPlan(paths...)` 预编译路径计划，再对每份输入调用 `searcher.GetManyWithPlan(plan)`（一次性查询可用 `searcher.GetManyByPath(paths...)`）。返回切片与请求路径一一对应；单条路径未命中返回空节点（可用 `node.Exists()` 区分）而不影响其他命中路径，遇到非法 JSON 则返回语法错误。
- **按路径替换现存字段并保留未改动字节**：`ast.PatchByPath` 会先校验整篇文档、定位现存路径并输出新 JSON 缓冲。目标路径必须存在；替换片段非法、路径重叠或重复均会返回错误。

#### 查找选项（`ast.SearchOptions`）

`ast.NewSearcher(str)` 默认启用 `ValidateJSON: true`、`CopyReturn: false`、`ConcurrentRead: false`。注意 `sonic.GetWithOptions(buf, opts, path...)` 会将 `opts` **整体赋值**给搜索器，因此请显式写全所需的布尔选项：

```go
opts := ast.SearchOptions{
	CopyReturn:     true, // 复制命中的 JSON 片段，返回后可安全复用 buf
	ValidateJSON:   true, // 校验命中的目标值语法
	ConcurrentRead: true, // 使返回节点支持并发只读
}
val, err := sonic.GetWithOptions(buf, opts, "key")
```

- **`ValidateJSON` 的作用范围**：单路径查找开启 `ValidateJSON` 时，校验的是**命中的目标值**，并不代表未访问的兄弟字段或文末无多余根值都合法。如需证明整篇输入恰好是一个合法 JSON 值，请独立调用 `sonic.Valid(buf)`（或 `json.Valid(buf)`）；如还要求字节序列为合法 UTF-8，请额外调用 `utf8.Validate(buf)`。
- **`CopyReturn`**：复制命中片段使其脱离 `buf`。若通过 `GetWithOptions(buf, ...)` 将 `CopyReturn` 设为 `false`，返回节点可能借用 `buf` 底层内存，持有期间不得改写 `buf`。
- **`ConcurrentRead`**：使返回节点支持多 goroutine 并发只读（不支持并发写）。

#### 修改与序列化

使用 `ast.NewBool`、`ast.NewString` 等构造节点；对对象删除字段优先按键调用 `Unset(key)` 而非依赖偶然下标；序列化请调用 `MarshalJSON()`（或传指针调用 `json.Marshal(&root)`）。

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
	stdBuf, err := json.Marshal(&root) // 必须传递 *ast.Node 指针
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(buf), string(buf) == string(stdBuf)) // {"a":1} true
}
```

#### `ast.Node` API 速查

- **状态检查**：`Exists()`, `Valid()`, `Check()`, `Error()`（注：`Valid()` / `Check()` 仅检查节点状态，不代表原始文档全文合规）
- **查找**：`Get()`, `Index()`, `IndexPair()`, `IndexOrGet()`, `GetByPath()`
- **类型转换**：`Int64()`, `Float64()`, `String()`, `Number()`, `Bool()`, `Map()`, `MapUseNumber()`, `MapUseNode()`, `Array()`, `ArrayUseNumber()`, `ArrayUseNode()`, `Interface()`, `InterfaceUseNumber()`, `InterfaceUseNode()`
- **节点构造**：`NewRaw()`, `NewNumber()`, `NewNull()`, `NewBool()`, `NewString()`, `NewObject()`, `NewArray()`
- **遍历**：`Values()`, `Properties()`, `ForEach()`
- **修改**：`Set()`, `SetByIndex()`, `Add()`, `Unset()`, `UnsetByIndex()`, `SortKeys()`
- **加载与编码**：`Load()`, `LoadAll()`, `Raw()`, `MarshalJSON()`

### `ast.Visitor`（`ast.Preorder`）

`ast.Preorder` 对 JSON 字符串执行 SAX 风格前序遍历，顺序触发调用方实现的 `ast.Visitor` 回调并返回 `error`。`OnObjectBegin` / `OnArrayBegin` 的 `capacity` 参数仅为提示值，不保证等于最终元素数；是否构造结果树及其空间开销由调用方回调决定。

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

详细用法见 [ast/visitor.go](./ast/visitor.go)，示例实现见 [ast/visitor_test.go](./ast/visitor_test.go)。

## 兼容性与预设

Sonic 提供三组内置冻结配置（`sonic.API`），也可通过 `sonic.Config{...}.Froze()` 自定义：

| 预设 / 后端 | 启用项 | 适用范围与边界 |
|---|---|---|
| `ConfigDefault` | 零值 `Config{}` | 原生编码默认不对 map 键排序、不做 HTML 专用转义；与标准库的差异不限于这两项（详见 [`compatibility/`](./compatibility/README.md)）。 |
| `ConfigStd` | `EscapeHTML`、`SortMapKeys`、`CompactMarshaler`、`CopyString`、`ValidateString` | 目标是更贴近 `encoding/json`，但并非对所有边界输入、错误文案或自定义回调都逐字节一致。 |
| `ConfigFastest` | `NoValidateJSONMarshaler`、`NoValidateJSONSkip` | 跳过 `json.Marshaler` 输出校验及解码时适用的子树跳过校验；**不**开启 `NoQuoteTextMarshaler`，也并非统一关闭所有 JSON 校验。 |
| 兼容后端（`-tags=sonic_compat` 或未支持目标） | 委托当前 Go 工具链的 `encoding/json` | 会透传 `EscapeHTML`、`UseNumber`、`DisallowUnknownFields` 等标准库可表达的选项；原生专有选项（如 `CaseSensitive`）不保证生效。可通过 `sonic.APIKind`（`UseSonicJSON` / `UseStdJSON`）区分后端；切换后预设**不会**全部变成 `ConfigStd`。 |

> 说明：将 JSON 对象解码到已有键的 `map[K]Struct` 时，会按 `encoding/json` 语义替换该键对应的结构体值，而非保留旧字段做增量合并。

## 注意事项

### 预热（`Pretouch`）

Sonic 会在首次遇到某个 Go 类型时编译并缓存不可变的编码 VM 程序与解码计划（已移除 `golang-asm` 运行期 JIT 机器码生成）。对于大型嵌套结构体或对冷启动尾延迟敏感的服务，可在启动阶段调用 `sonic.Pretouch()` 或 `sonic.PretouchMany()`：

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

### 字符串所有权、`CopyString` 与 `[]byte` / `string` 选择

返回结果是否借用输入取决于具体入口与选项，不同入口的契约如下：

| 入口 / 类型 | 所有权契约 | 使用建议 |
|---|---|---|
| `sonic.Unmarshal(buf []byte, &v)` | 原生解码器会将产出的内置 `string` 值及库生成的错误源与 `buf` 脱钩，返回后可安全改写或复用 `buf`（执行期间勿并发改写 `buf`；自定义 `UnmarshalJSON` 如保留传入的 `[]byte` 仍需自行复制）。 | 复用 I/O 缓冲的默认安全选择。注：开启 `ValidateString` 且输入含非法 UTF-8 时，修复输入也会引入额外拷贝。 |
| `sonic.UnmarshalString(s string, &v)` | 在 `CopyString: false`（`ConfigDefault`）下，无转义解码字符串可借用 `s` 子串；转义字符串会解码到新内存。开启 `CopyString: true` 则全部与 `s` 脱钩。 | 从大报文提取少量字段并长期缓存时，请开启 `Config{CopyString: true}.Froze()`（或 `decoder.CopyString()`）。 |
| `sonic.Get(buf, path...)` | 复制**命中的 JSON 片段**使其脱离 `buf`（无需预先复制整篇报文）。 | 适合随后需复用 `buf` 的场景。 |
| `sonic.GetFromString(s, path...)` | **默认借用输入字符串 `s`**；长期保留一个小节点可能延长整篇大字符串的生命周期。 | 适合短时查询；若需让返回的小子树脱离原文，请使用 **`sonic.GetCopyFromString(s, path...)`**。 |
| `sonic.GetWithOptions(buf, opts, ...)` | 整体应用 `opts`；`CopyReturn: false` 时返回节点可能借用 `buf`。 | 若需复用 `buf`，请显式设置 `CopyReturn: true`。 |
| `json.RawMessage` 与 `sonic.NoCopyRawMessage` | `json.RawMessage` 在可变输入路径下会脱钩；`sonic.NoCopyRawMessage` 仅在不可变 `string` 入口且 `CopyString: false` 时支持原生零拷贝借用。 | 不要假定 `NoCopyRawMessage` 在 `[]byte` 或 `io.Reader` 路径下必然零拷贝别名。 |
| `StreamDecoder` | 解码结果与库产生的诊断错误源均与内部复用的读取缓冲脱钩。 | 连续调用 `Decode` 安全。 |
| `sonic.MarshalString` / `cfg.MarshalToString` | 在原生后端下可避免编码结束后最后一次 `[]byte` 到 `string` 的拷贝（序列化过程本身仍需分配输出缓冲）。 | 下游直接需要 `string` 时推荐使用。 |

### `encoding.TextMarshaler`（`NoQuoteTextMarshaler`）

默认情况下，Sonic 会将 `encoding.TextMarshaler` 返回的文本按 JSON 字符串规则加引号并转义。仅当你确信 `MarshalText()` 已经返回符合 RFC 8259 的完整合法表示（包含必要的内部字符转义，而不只是首尾带引号）时，才可开启 `Config{NoQuoteTextMarshaler: true}` 或 `encoder.NoQuoteTextMarshaler`。

### 在 `Unmarshal`、`ast.Node`/路径 API 与 `ast.Visitor` 之间选择

- **已知目标类型且需要全部字段**：直接调用 `Unmarshal` / `UnmarshalString`。
- **只需从大报文中提取少量字段**：使用 `sonic.Get` / `GetFromString` / `GetCopyFromString`，或先查子树再解码：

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

- **固定多路径查询多份文档**：预先 `ast.CompilePathPlan`，每份输入调用 `GetManyWithPlan`。
- **多 goroutine 共享只读 `ast.Node`**：`ast.Node` 默认惰性加载，**不可**未经加载直接并发读取。在发布给其他 goroutine 之前，请先完成加载并检查错误（或在查找时开启 `ast.SearchOptions{ConcurrentRead: true}`），且禁止并发写：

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

- **希望在单次事件遍历中直接构造自定义容器**：使用 `ast.Preorder` 配合 `ast.Visitor`。不同 API 的收益取决于真实数据结构、命中位置与对象生命周期，请以实际业务压测为准。

### 内存池缓冲上限

Sonic 在 `encoder.Encode`、`ast.Node.MarshalJSON` 等路径使用缓冲池复用内存。高并发下如需限制池化内存占用（参见 [issue 614](https://github.com/bytedance/sonic/issues/614)），可调整 [`option/option.go`](./option/option.go) 中的缓冲大小变量（亦见 [pkg.go.dev](https://pkg.go.dev/github.com/bytedance/sonic/option#pkg-variables)）。

### 更快的 JSON 跳过（仅限可信输入）

出于安全考虑，解码跳过未知/不匹配字段或编码 `json.Marshaler` 时，Sonic 默认使用完整结构状态机（`internal/native/skip_go.go`）校验被跳过的 JSON 值。仅当输入来源**可信**且无需对跳过部分做严格语法校验时，可按需启用：

- `Config.NoValidateJSONSkip`：解码时对适用的跳过路径（如未知字段、类型不匹配值、数组多余元素等）跳过语法校验
- `Config.NoValidateJSONMarshaler`：编码 `json.Marshaler` 时跳过输出 JSON 语法校验
- `ast.SearchOptions.ValidateJSON: false`：单路径 AST 查找时跳过对命中目标值的语法校验

## 外部 JSON-Path 生态

Sonic 内置路径 API 使用明确的字符串键与非负整数下标，不支持完整的 GJSON 表达式语法。如需基于 Sonic 原语加速的 GJSON 风格查询接口，可参阅外部封装项目 [cloudwego/gjson](https://github.com/cloudwego/gjson)。

## 社区

Sonic 是 [CloudWeGo](https://www.cloudwego.io/) 下的一个子项目。我们致力于构建云原生生态系统。
