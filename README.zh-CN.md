<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/banner-zh-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/banner-zh-light.svg">
  <img alt="kiln-vm-check — Windows 硬件身份与跨源一致性检查工具" src="docs/images/banner-zh-light.svg" width="100%">
</picture>

<p>
  <a href="https://github.com/kiln-vm/kiln-vm-check/releases"><img alt="Release" src="https://img.shields.io/github/v/release/kiln-vm/kiln-vm-check?style=flat-square&color=15803d"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/kiln-vm/kiln-vm-check?style=flat-square"></a>
  <img alt="Go 1.24+" src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat-square">
  <img alt="Platform: Windows x64" src="https://img.shields.io/badge/platform-Windows%20x64-0078D4?style=flat-square">
  <img alt="Dependencies: none" src="https://img.shields.io/badge/dependencies-none-15803d?style=flat-square">
</p>

<p><a href="README.md">English</a> · <b>简体中文</b></p>

<p>
  <a href="#概览">概览</a> ·
  <a href="#功能特性">功能特性</a> ·
  <a href="#架构">架构</a> ·
  <a href="#工作原理">工作原理</a> ·
  <a href="#安装">安装</a> ·
  <a href="#使用">使用</a> ·
  <a href="#命令参考">命令参考</a>
</p>

</div>

**kiln-vm-check**（`vm-check.exe`）是一个单文件的 Windows x64 诊断检查工具。
它从多个相互独立的来源（CPUID、SMBIOS、ACPI、PnP 设备树、存储、网络、TPM 与注册表）
读取本机的硬件身份，用九条规则检查这些来源之间是否一致，并列出发现的虚拟化相关痕迹。
它面向组装或验收 [Kiln](https://github.com/kiln-vm/kiln) Windows 虚拟机的用户：一份报告
就能看出所配置的硬件身份在哪些地方一致、哪些地方不一致，不必再用十几个工具逐项手工核对。

> [!TIP]
> **推荐搭配：完整的 kiln-vm 组件。** 用 [Kiln](https://github.com/kiln-vm/kiln) 管理虚拟机，用 [kiln-qemu](https://github.com/kiln-vm/kiln-qemu) 作为 QEMU、[kiln-ovmf](https://github.com/kiln-vm/kiln-ovmf) 作为 UEFI 固件，加上 [kiln-hardware-profile](https://github.com/kiln-vm/kiln-hardware-profile) 生成一致的 OEM 硬件身份，最后在 Windows 里用 [kiln-vm-check](https://github.com/kiln-vm/kiln-vm-check) 核对。各组件也能单独搭配原版 QEMU 和 OVMF 使用，但只有整套配合，同一份身份才能贯穿 SMBIOS、ACPI、PCI 和固件：kiln-qemu 的 0002–0004 补丁提供 kiln-hardware-profile 写入的 QEMU 参数，kiln-ovmf 把身份写进固件自己生成的表。

## 概览

`vm-check.exe` 是一个控制台程序，无需安装，也没有配置文件。运行后阅读彩色报告，
同一份报告的纯文本副本和 JSON 副本会保存在程序旁边。所有探测都只读，程序唯一写入的文件就是报告。

| | |
| :--- | :--- |
| 版本 | `v1.2.0`（`main.go` 中的 `toolVersion`，即最新发布版） |
| 平台 | Windows x64（`GOOS=windows GOARCH=amd64`），PE 头声明 Windows 10.0 |
| 语言 | 仅使用 Go 标准库，另有 x86-64 Go 汇编实现 `CPUID` / `RDTSC` |
| 工具链 | Go 1.24 及以上（`go.mod`），`CGO_ENABLED=0` |
| 程序文件 | 单个 PE 文件，v1.2.0 为 3,442,688 字节，只调用 Windows 自带的 DLL |
| 报告语言 | 简体中文（控制台、`.txt` 以及 JSON 中的取值） |
| 报告内容 | 13 个章节，第 13 章为 9 条跨源一致性规则 |
| 许可证 | [Apache-2.0](LICENSE) |
| 相关仓库 | [kiln](https://github.com/kiln-vm/kiln) · [kiln-hardware-profile](https://github.com/kiln-vm/kiln-hardware-profile) |

## 功能特性

### 十三个检查区域

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/inspection-areas-zh-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/inspection-areas-zh-light.svg">
  <img alt="十三个检查区域及各自读取的 Windows 数据源" src="docs/images/inspection-areas-zh-light.svg" width="100%">
</picture>

每个区域对应报告中的一个编号章节，顺序如下。

| # | 区域 | 读取来源 | 报告内容 |
| :-: | :--- | :--- | :--- |
| 1 | **系统概览** | `GlobalMemoryStatusEx`、`GetSystemMetrics`、计算机名、`GetTickCount64`、SetupAPI `SWD` 枚举器 | 物理内存（低于 3.5 GiB 为 WARN）、分辨率与显示器数量、计算机名、开机时长、音频端点（一个都没有为 WARN） |
| 2 | **CPU / CPUID** | `cpuid_amd64.s` 中的 `CPUID` 与 `RDTSC` | 厂商、型号字符串、逻辑线程数；Hypervisor 标志位 `CPUID.1:ECX[31]`；`0x40000000` 签名叶与 `0x40000001`；不变 TSC `0x80000007:EDX[8]`；64 次 `CPUID` 计时的最小值 / 中位数 / P90 周期 |
| 3 | **SMBIOS** | `GetSystemFirmwareTable('RSMB')`，由 `smbios.go` 解析 | 版本；Type 0 BIOS 及其 VM 位（扩展字节 2 第 4 位）；Type 1、2、3（含机箱类型）、4、11；每条 Type 17 内存（容量、DDR 类型、`DIMM`/`SODIMM`、速率、厂商、料号、序列号）；全部 SMBIOS 字符串扫描 |
| 4 | **ACPI 与 AML** | `EnumSystemFirmwareTables('ACPI')`，加上注册表 `HKLM\HARDWARE\ACPI\DSDT`、`\SSDT` 中的副本（去重） | 表清单（OEM ID、表 ID、创建者 ID、大小）；OEM ID 分布；表头特征扫描；`WAET` 是否存在（WARN）；DSDT/SSDT 字节码扫描；电池 `PNP0C0A`、交流电源 `ACPI0003`、`TPM2` 表 |
| 5 | **显卡** | SetupAPI `PCI` 中类别为 `Display` 的设备 | 名称、`VID:DID`、`SubVendor:SubDevice`、厂商、驱动服务；虚拟厂商 ID 或名称特征为 FAIL |
| 6 | **PCI / PCIe** | SetupAPI `PCI` 硬件 ID（`VEN_…&DEV_…&SUBSYS_…`） | 设备数量与关键控制器；虚拟 Vendor / SubVendor ID；名称特征；完整设备清单 |
| 7 | **存储** | 对 `\\.\PhysicalDrive0` … `15` 调用 `IOCTL_STORAGE_QUERY_PROPERTY`，`HKLM\HARDWARE\DEVICEMAP\Scsi` | 总线类型、厂商、型号、固件版本、序列号（为空时 WARN）；SCSI 映射中的标识 |
| 8 | **网卡与 MAC** | Go `net.Interfaces` | 每块带 MAC 的非回环网卡：已知虚拟 OUI（FAIL）、本地管理位 `0x02`（WARN）、名称特征 |
| 9 | **USB** | SetupAPI `USB` 枚举器 | 已接入设备及其第一个硬件 ID；`VID_0627` 与 `VID_0409&PID_55AA`、名称特征 |
| 10 | **固件安全与电源** | `GetFirmwareType`、`SecureBoot\State`、`GetFirmwareEnvironmentVariableW`、`Tbsi_GetDeviceInfo`、`Services\TPM\WMI`、`DeviceGuard`、`GetSystemPowerStatus`、SetupAPI `ACPI` | UEFI 或 Legacy、安全启动与 Setup Mode、原始 UEFI 变量（可读时）、TPM 版本与厂商 ID、VBS 与 HVCI、交流电源与电池、ACPI PnP ID |
| 11 | **注册表硬件树** | `HARDWARE\DESCRIPTION\System`、`…\System\BIOS`、`…\CentralProcessor\0`、`Control\SystemInformation`、`HARDWARE\ACPI\{DSDT,FADT,RSDT,SSDT}` | 每组取值按特征列表检查；ACPI OEM 与表子键名 |
| 12 | **虚拟化痕迹** | 服务键、`%SystemRoot%\System32\drivers`、设备路径、`C:\Program Files`、Toolhelp32 进程列表 | 23 个客户机服务名、17 个驱动文件、6 个设备节点、5 个工具目录、10 个进程名 |
| 13 | **跨源一致性** | 由第 1–12 区填充的 `CoherenceSnapshot` | 下面的九条规则 |

### 九条一致性规则

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/coherence-rules-zh-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/coherence-rules-zh-light.svg">
  <img alt="九条一致性规则及每条规则比较的数据源矩阵" src="docs/images/coherence-rules-zh-light.svg" width="100%">
</picture>

第 13 章（`coherence.go` 中的 `EvaluateCoherence`）比较探测阶段从不同来源收集到的事实。
品牌识别依据内置的七个 OEM 表（联想、华硕、微星、技嘉、戴尔、惠普、宏碁），每个品牌带有
PCI SubVendor ID 和可接受的 ACPI OEM ID。*主品牌* 取 SMBIOS Type 1 制造商，
Type 1 无法识别时取 Type 2 制造商。输入数据未能读取的规则不产生任何结果。

| # | 规则 | 比较内容 | PASS | WARN | FAIL / INFO |
| :-: | :--- | :--- | :--- | :--- | :--- |
| 1 | 整机 / 主板 / 机箱品牌 | SMBIOS Type 1、2、3 制造商 | 可识别的制造商同属一个品牌 | — | FAIL：出现多个品牌；INFO：制造商不在表内 |
| 2 | 品牌 ↔ ACPI OEM ID | 主品牌与每张 ACPI 表头的 OEM ID | 所有非空 OEM ID 都匹配 | 部分匹配 | FAIL：全部不匹配 |
| 3 | 品牌 ↔ PCI SubVendor | 主品牌的 SubVendor 与各 PCI SubVendor ID | 存在本品牌 ID，且无表内其他品牌 | 存在本品牌 ID，同时有表内其他品牌（直通的独立板卡属正常） | FAIL：没有设备使用本品牌 ID |
| 4 | 机箱类型 ↔ 部件 | Type 3 机箱类型与 Windows 电池、AML `PNP0C0A`、Type 17 形态、显卡名称 | 无不一致 | 笔记本机箱（`0x08 0x09 0x0A 0x0E 0x1F`）没有 Windows 电池、没有 `PNP0C0A`（已读到 ACPI 表时）或使用 `DIMM`；台式机机箱（`0x03 0x04 0x06 0x07`）使用 `SODIMM` 或名称含 "Laptop" 的显卡 | — |
| 5 | CPUID ↔ SMBIOS Type 4 | CPUID 厂商与逻辑线程数 vs 第一条 Type 4 | 厂商系列与线程数一致 | AMD 与 Intel 不一致，或线程数不同 | — |
| 6 | 内存 ↔ Type 17 总量 | `GlobalMemoryStatusEx` 总量与 Type 17 容量之和 | 偏差不超过 Type 17 总和的 12 % | 偏差超过 12 % | — |
| 7 | BIOS 版本同步 | Type 0 BIOS 版本 vs 注册表 `System\BIOS\BIOSVersion`；SSDT OEM 表 ID | 注册表一致（不区分大小写）或不存在；若有 SSDT 表 ID 等于该版本会附注说明 | 注册表取值不同 | — |
| 8 | 显示适配器 | Display 类设备的物理 / 虚拟属性（虚拟厂商 ID、名称特征或 "Basic Display"） | 只有物理显卡 | 只有虚拟显卡 | FAIL：物理与虚拟显卡并存 |
| 9 | 安全启动 + TPM 2.0 | 注册表安全启动状态与 TBS 返回的 TPM 版本 | 安全启动开启且为 TPM 2.0 | 其他情况（仅在能读取安全启动状态时） | — |

### 虚拟化相关痕迹清单

除一致性规则外，多个章节还会报告常见的虚拟化相关标识是否存在，让报告准确反映本机暴露了哪些标识。
清单位于 [`markers.go`](markers.go) 与 [`probes_windows.go`](probes_windows.go)：

- **字符串特征：** 31 个不区分大小写的关键字（例如 `qemu`、`bochs`、`ovmf`、`virtio`、
  `vmware`、`vbox`、`hyper-v`、`swtpm`），用于检查 SMBIOS 字符串、ACPI 表头、设备名、
  磁盘标识、注册表取值和网卡名。三个字母以内的关键字（`kvm`、`xen`、`q35`）只按完整单词匹配。
- **CPU：** Hypervisor 标志位，以及 12 条 `0x40000000` 签名（KVM、Hyper-V、VMware、
  VirtualBox、Xen、Parallels、QEMU TCG、bhyve、QNX、ACRN）。
- **固件：** SMBIOS Type 0 VM 位、机箱类型 `0x01`/`0x02`（WARN）、`WAET` 表，以及
  `QEMU0002`、`VMBATT` 等 9 个 AML 关键字。
- **设备：** 9 个 PCI 厂商 ID（`1AF4`、`1B36`、`1234`、`15AD`、`80EE`、`5853`、`1414`、
  `1AB8`、`1D0F`）、11 个 MAC OUI 前缀、两个 USB ID，以及 ACPI PnP ID `QEMU0002`、`VMBUS`、`VMBATT`。
- **客户机软件：** VirtIO、QEMU Guest Agent、SPICE、VirtualBox、VMware、Parallels 与 Xen
  工具的 23 个服务键、17 个驱动文件、6 个设备节点、5 个安装目录和 10 个进程名。

### 报告与输出文件

- **彩色控制台报告。** 控制台切换到代码页 65001（UTF-8）并开启虚拟终端处理，状态标签带颜色；
  开启失败时输出同样内容的无色报告。
- **自动副本。** 未指定 `--no-save` 时，每次运行都会在程序所在目录写入
  `vm-check-YYYYMMDD-HHMMSS.txt`（UTF-8 带 BOM，记事本可正常显示中文）和
  `vm-check-YYYYMMDD-HHMMSS.json`，并打印两者路径。
- **机器可读 JSON。** `--json` 把 JSON 输出到标准输出，替代文本报告；章节、检查项和汇总与文本一致。
- **额外副本。** `--out PATH` 额外写一份文件：指定了 `--json` 或 `PATH` 以 `.json` 结尾时写 JSON，
  否则写带 BOM 的文本报告。
- **待关注项汇总。** 报告末尾给出各状态计数，并列出所有 WARN 与 FAIL，附带分类和第一行详情。

### 单文件只读运行

- **零依赖。** 纯 Go、`CGO_ENABLED=0`；Windows API 从 `kernel32`、`advapi32`、`setupapi`、
  `user32` 与 `tbs` 延迟加载。没有 `Tbsi_GetDeviceInfo` 时跳过 TPM 查询。
- **探测只读。** 注册表以 `KEY_READ` 打开，磁盘和设备节点以零访问权限打开、仅用于查询，
  进程列表来自 Toolhelp32 快照。除控制台模式外，程序不改动本机任何内容，只写报告文件。
- **记录提权状态。** 报告头注明进程是否以管理员身份运行（`TokenElevation`）。
  API 调用失败的探测会被省略或报告为 WARN，不会中断运行。

## 架构

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/architecture-zh-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/architecture-zh-light.svg">
  <img alt="架构：Windows 数据源进入 12 个探测章节，结果写入报告和由 9 条规则评估的 CoherenceSnapshot" src="docs/images/architecture-zh-light.svg" width="100%">
</picture>

- **数据源。** CPU 指令来自两个小型汇编函数（`cpuidRaw`、`rdtscRaw`）。其余均为通过
  `syscall.NewLazyDLL` 调用的 Windows API：固件表、SetupAPI、注册表、存储 IOCTL、
  kernel32/user32 系统调用、TPM Base Services，以及 Go 的 `os` 与 `net` 包。
- **探测章节 1–12。** `probes_windows.go` 中的 `RunPlatformProbes` 依次调用各探测。
  每个探测返回一组 `Finding`（`category`、`check`、`status`、`value`、`detail`），构成一个报告章节，
  同时把读到的事实写入共享的 `CoherenceSnapshot`。
- **评估。** 最后一个探测结束后，`EvaluateCoherence` 对快照运行九条规则，其结果作为第 13 章追加到报告。
- **报告与输出。** `Report.Finalize` 统计 PASS、WARN、FAIL、INFO 并收集所有 WARN 与 FAIL。
  `Render` 生成文本（带或不带 ANSI 颜色），`main.go` 序列化 JSON，然后写出控制台输出、
  两份自动副本以及可选的 `--out` 文件。

在其他操作系统上，`probes_stub.go` 用仅含 CPU 章节的实现替代 Windows 探测，
目的是让解析器和规则可以在 Linux 上做单元测试。

## 工作原理

### 运行流程

```mermaid
flowchart TD
    A["启动 vm-check.exe"] --> B["解析参数<br/>--json --out --no-save --no-pause"]
    B --> C["控制台初始化<br/>代码页 65001，VT 颜色"]
    C --> D["报告头信息<br/>Windows 版本、架构、提权状态"]
    D --> E["第 1-12 章<br/>只读探测"]
    E -- "检查结果" --> R["Report.Sections"]
    E -- "事实" --> S["CoherenceSnapshot"]
    S --> F["第 13 章<br/>9 条一致性规则"]
    F --> R
    R --> G["Finalize<br/>统计 PASS / WARN / FAIL / INFO"]
    G --> H["渲染文本并序列化 JSON"]
```

### 输出去向

```mermaid
flowchart LR
    R["渲染后的报告"] --> J{"--json?"}
    J -- "是" --> JO["标准输出：JSON"]
    J -- "否" --> V{"VT 颜色已开启?"}
    V -- "是" --> CO["标准输出：ANSI 文本"]
    V -- "否" --> PL["标准输出：纯文本"]
    R --> NS{"--no-save?"}
    NS -- "否" --> SV["程序旁边：<br/>vm-check-YYYYMMDD-HHMMSS.txt（BOM）<br/>vm-check-YYYYMMDD-HHMMSS.json"]
    R --> O{"--out PATH?"}
    O -- "--json 或 .json" --> OJ["PATH：JSON"]
    O -- "其他" --> OT["PATH：带 BOM 的文本"]
    R --> P{"从资源管理器启动<br/>且无 --no-pause?"}
    P -- "是" --> W["等待按回车"]
```

“从资源管理器启动”指本进程是其控制台上唯一的进程（`GetConsoleProcessList` 返回 1），
双击运行时即是如此。从 `cmd.exe` 或 PowerShell 运行时，程序不会等待。

### 报告布局

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/report-layout-zh-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/report-layout-zh-light.svg">
  <img alt="文本报告布局示意图（报告头、编号章节、检查项、汇总、待关注项）及 JSON 结构" src="docs/images/report-layout-zh-light.svg" width="100%">
</picture>

上图是 `report.go` 模板与 `report.go`/`main.go` 中 JSON 字段的示意图，并非实际采集的报告。
每条检查项的格式为 `[状态] 检查项: 取值`，其下可跟缩进的详情行。四种状态标签：

| 标签 | 含义 | 颜色 |
| :--- | :--- | :--- |
| `通过` PASS | 一致，且未发现虚拟化相关标识 | 绿色 |
| `警告` WARN | 值得复核的差异，或某项数据无法读取 | 黄色 |
| `异常` FAIL | 发现虚拟化相关标识，或不同来源相互矛盾 | 红色 |
| `信息` INFO | 仅供参考的取值，不做判断 | 灰色 |

## 运行效果

编写本文档时没有可用的 Windows 机器，因此这里不展示检查报告。下面的图片均为在 Linux 上
运行本仓库自身工具链得到的真实输出。

单元测试与 `go vet`（分别针对 Linux 与 Windows 构建）：

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/term-go-test-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/term-go-test-light.svg">
  <img alt="终端：go test -v 六个测试全部通过；Linux 与 Windows 的 go vet 均无问题" src="docs/images/term-go-test-light.svg">
</picture>

交叉编译 v1.2.0 源码：得到的文件与 v1.2.0 发布版附带的 `vm-check.exe` 逐字节相同
（SHA-256 与发布附件一致）。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/term-build-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/term-build-light.svg">
  <img alt="终端：在 Linux 上交叉编译 vm-check.exe，SHA-256 与 v1.2.0 发布附件一致" src="docs/images/term-build-light.svg">
</picture>

## 环境要求

| 用途 | 需要 |
| :--- | :--- |
| 运行 | x64 Windows（PE 头声明子系统版本 10.0） |
| 彩色输出 | 支持虚拟终端序列的控制台；否则输出纯文本 |
| 完整结果 | 无额外要求；报告头记录是否以管理员运行，Windows 拒绝的读取会显示为缺失或 WARN |
| 构建 | 任意系统上的 Go 1.24 及以上，无需 C 编译器（`CGO_ENABLED=0`） |
| 测试 | x86-64 主机上的 Go 1.24+（CPU 探测会执行真实的 `CPUID`） |

## 安装

### 预编译程序

从[最新发布版](https://github.com/kiln-vm/kiln-vm-check/releases/latest)下载 `vm-check.exe`
与 `SHA256SUMS.txt`，或使用 GitHub CLI：

```bash
gh release download v1.2.0 -R kiln-vm/kiln-vm-check
```

在 Windows 上计算哈希并与 `SHA256SUMS.txt` 对比：

```powershell
Get-FileHash .\vm-check.exe -Algorithm SHA256
```

把文件复制到 Windows 机器的任意位置即可，无需安装。

### 从源码构建

```bash
git clone https://github.com/kiln-vm/kiln-vm-check.git
cd kiln-vm-check
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o vm-check.exe .
```

该命令在 Linux、macOS 和 Windows 上都能执行。`vm-check.exe` 以及 `vm-check-*.txt` /
`vm-check-*.json` 报告均已写入 `.gitignore`。

## 快速开始

1. 把 `vm-check.exe` 复制到要检查的 Windows 机器中。
2. 双击运行，或在 `cmd.exe`、PowerShell 中运行 `vm-check.exe`。
3. 阅读末尾的汇总：各状态计数和待关注项列表。
4. 打开程序旁边的 `vm-check-YYYYMMDD-HHMMSS.txt` 或 `.json`，保存或对比结果。

## 使用

```bat
:: 控制台完整报告，并写出两份自动副本
vm-check.exe

:: 只在控制台显示，不写任何文件
vm-check.exe --no-save

:: 另把文本报告写到指定路径
vm-check.exe --out C:\reports\before.txt

:: 标准输出 JSON，在指定路径写一份 JSON，不写自动副本
vm-check.exe --json --no-save --out C:\reports\before.json
```

和所有使用 Go `flag` 包的程序一样，参数可以写一个或两个短横线（`-json` 或 `--json`）。

**阅读报告。** 先看底部汇总。每个列出的条目都标明了分类（例如一致性规则的分类是 `整机自洽校验`）
和检查项名称，可以据此向上找到完整的检查项及其详情行。例如规则 3 的详情会说明：
直通的其他品牌板卡带来别的 SubVendor 属于正常情况。

**使用 JSON。** 退出码与检查结果无关（见[退出码](#退出码)），脚本应读取 `summary`：

```powershell
.\vm-check.exe --no-save --out report.json
$r = Get-Content .\report.json -Raw -Encoding UTF8 | ConvertFrom-Json
$r.summary | Select-Object pass, warn, fail, info
$r.summary.flags | Format-Table category, check, status, value
```

保留两次运行的 JSON（例如修改硬件配置文件前后各一次），即可逐字段对比变化。

## 命令参考

### 命令行参数

| 参数 | 默认值 | 作用 |
| :--- | :--- | :--- |
| `--json` | 关 | 以 JSON 输出到标准输出，替代文本报告；同时关闭颜色和“已保存”提示 |
| `--out PATH` | 空 | 另写一份报告到 `PATH`：指定了 `--json` 或扩展名为小写 `.json` 时写 JSON，否则写带 UTF-8 BOM 的文本 |
| `--no-save` | 关 | 不写自动副本 `vm-check-<时间戳>.txt` / `.json` |
| `--no-pause` | 关 | 从资源管理器启动时也不等待按回车 |
| `--help` | | 打印参数列表并以状态 0 退出 |

用法说明由 Go 标准 `flag` 包生成，在各平台上相同；下面这份取自同一 `main.go` 的 Linux 测试构建：

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/term-help-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/term-help-light.svg">
  <img alt="终端：vm-check --help 列出 -json、-no-pause、-no-save 与 -out 参数" src="docs/images/term-help-light.svg">
</picture>

### 退出码

| 状态 | 场景 |
| :-: | :--- |
| `0` | 运行完成（与检查结果无关），或指定了 `--help` |
| `1` | 报告无法序列化为 JSON |
| `2` | 未知参数或参数值错误（Go `flag` 包的行为） |

写报告文件失败时会在标准错误输出 `[警告]`，不影响退出码。

### 输出文件

| 文件 | 何时写入 | 内容 |
| :--- | :--- | :--- |
| `vm-check-YYYYMMDD-HHMMSS.txt` | 默认（未指定 `--no-save`） | 纯文本报告，UTF-8 带 BOM，本地时间戳 |
| `vm-check-YYYYMMDD-HHMMSS.json` | 默认（未指定 `--no-save`） | JSON，两空格缩进，末尾换行 |
| `--out` 指定的 `PATH` | 指定 `--out` 时 | JSON 或带 BOM 的文本，见参数表 |

自动副本写入可执行文件所在目录（取自 `os.Executable`），获取失败时写入当前目录。

### JSON 字段

| 字段 | 类型 | 内容 |
| :--- | :--- | :--- |
| `tool`、`version` | string | `vm-check`、`1.2.0` |
| `timestamp` | string | 本地时间，`YYYY-MM-DD hh:mm:ss 时区` |
| `host_os` | string | 来自注册表的 `ProductName DisplayVersion (Build N.UBR)` |
| `arch` | string | `amd64` |
| `elevated` | bool | 进程令牌是否已提权 |
| `sections[].title` | string | 章节标题 |
| `sections[].findings[]` | object | `category`、`check`、`status`、`value`，可选 `detail` |
| `summary.pass` / `warn` / `fail` / `info` | number | 全部章节的计数 |
| `summary.flags[]` | array | 所有 WARN 与 FAIL 检查项；没有时省略 |

`status` 取中文标签：`通过`、`警告`、`异常` 或 `信息`。

### 内置列表

| 列表 | 条目数 | 定义位置 |
| :--- | :-: | :--- |
| 虚拟化字符串特征 | 31 | `markers.go` 中的 `virtualStringMarkers` |
| Hypervisor CPUID 签名 | 12 | `markers.go` 中的 `knownHypervisorVendors` |
| 虚拟 PCI 厂商 ID | 9 | `markers.go` 中的 `virtualPCIVendors` |
| 虚拟 MAC OUI 前缀 | 11 | `markers.go` 中的 `virtualMACOUIs` |
| AML 关键字 | 9 | `acpi.go` 中的 `EvaluateACPIData` |
| OEM 品牌（关键字、SubVendor、ACPI OEM ID） | 7 | `coherence.go` 中的 `knownBrands` |
| 客户机服务 / 驱动文件 / 设备节点 / 目录 / 进程 | 23 / 17 / 6 / 5 / 10 | `probes_windows.go` 中的 `probeVMArtifacts` |

## 生态

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/ecosystem-zh-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/ecosystem-zh-light.svg">
  <img alt="Kiln 生态：从虚拟机定义到验收客户机的五个仓库" src="docs/images/ecosystem-zh-light.svg" width="100%">
</picture>

kiln-vm-check 位于流程的最后一环：它在 Windows 客户机内部运行，报告由 kiln-hardware-profile、
kiln-ovmf 和 kiln-qemu 共同生成的硬件身份从内部看是否一致。它同样适用于任何其他 Windows x64
机器，无论物理机还是虚拟机。

| 仓库 | 角色 | 最新版本 | 语言 |
| :--- | :--- | :--- | :--- |
| [kiln](https://github.com/kiln-vm/kiln) | 编排器：`kilnd` 守护进程 + `kiln` CLI | v0.9.3 | Rust |
| [kiln-qemu](https://github.com/kiln-vm/kiln-qemu) | QEMU 11.1.4 + 5 个子系统补丁 | v1.1.1 | C |
| [kiln-ovmf](https://github.com/kiln-vm/kiln-ovmf) | 动态 OEM UEFI 固件（edk2-stable202611） | v1.1.1 | EDK II / Python |
| [kiln-hardware-profile](https://github.com/kiln-vm/kiln-hardware-profile) | Plan v2 插件：一致的 OEM 硬件身份 | v1.2.2 | Python |
| [kiln-vm-check](https://github.com/kiln-vm/kiln-vm-check) | Windows 客户机身份与一致性检查工具 | v1.2.0 | Go |

## 开发

```bash
go test -v ./...                         # 单元测试（任意系统，x86-64 主机）
go vet ./...                             # Linux 构建
GOOS=windows GOARCH=amd64 go vet ./...   # Windows 构建
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o vm-check.exe .
```

| 测试 | 覆盖内容 |
| :--- | :--- |
| `TestFindVirtualMarkers` | 真实 OEM 字符串不命中；八个虚拟化字符串命中预期关键字 |
| `TestParsePCIHardwareIDs` | `SUBSYS_380117AA` 拆分为 SubDevice `3801` 与 SubVendor `17AA` |
| `TestSMBIOSCleanAndDirty` | 合成的 RSMB 缓冲区（Type 0、3、17、127）解析后无 WARN/FAIL；置位 Type 0 VM 位后能被检出 |
| `TestACPILenovoBatteryAMLIsClean` | 电池 SSDT（`LENOVO` / `LPCN61WW`）表头干净、无标记且检出 `PNP0C0A` |
| `TestCoherenceCleanAndMismatch` | 一致的笔记本快照九条规则全部通过；矛盾的快照至少产生两个 FAIL 和两个 WARN |
| `TestProbeCPUOnCurrentHost` | CPU 探测执行真实 `CPUID`/`RDTSC` 并返回结果 |

`TestACPILenovoBatteryAMLIsClean` 读取环境变量 `VM_CHECK_BATTERY_AML` 指定的 AML 文件，
未设置时读取相对包目录的
`../../kiln-hardware-profile/hardware-profile/assets/battery-lenovo-LPCN61WW.aml`；文件不存在时跳过。

```bash
VM_CHECK_BATTERY_AML=/path/to/battery-lenovo-LPCN61WW.aml go test -v -run ACPI ./...
```

## 目录结构

```text
kiln-vm-check/
├── docs/images/        # README 图片（SVG，浅色与深色）
├── main.go             # 参数、控制台初始化、报告输出、自动副本
├── cpuid_amd64.s       # Go 汇编实现的 CPUID 与 RDTSC
├── cpuid.go            # CPU 章节：厂商、Hypervisor 叶、TSC、计时
├── smbios.go           # RSMB 解析与 SMBIOS 检查项
├── acpi.go             # ACPI 表头解析、AML 扫描
├── coherence.go        # CoherenceSnapshot、品牌表、九条规则
├── probes_windows.go   # Windows 探测（第 1、3-12 章）与注册表辅助函数
├── probes_stub.go      # 非 Windows 占位实现：仅 CPU 章节，用于测试
├── markers.go          # 特征、签名、PCI 厂商与 OUI 列表
├── report.go           # Finding / Section / Report 类型与文本渲染
├── parsers_test.go     # 单元测试
├── go.mod              # module vm-check，go 1.24
├── LICENSE
├── README.md
└── README.zh-CN.md
```

## 许可证

kiln-vm-check 采用 [Apache License 2.0](LICENSE) 许可证。
