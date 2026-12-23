# kiln-vm-check

[English](README.md) | 简体中文

**`vm-check`** 是一款零依赖、单文件的 Windows x64 硬件信息、整机跨源一致性与虚拟化特征体检工具，用于验收 [Kiln](https://github.com/kiln-vm/kiln) 虚拟机配置。基于纯 Go 与原生 x86-64 汇编（`cpuid_amd64.s`）交叉编译，自动切换 Windows 控制台 UTF-8 编码并输出双格式日志。

> **最新版本：** `v1.2.0` · **目标平台：** Windows x64（`.exe`）· **运行依赖：** 无（单文件静态可执行程序）

---

## 架构总览

![kiln-vm-check 架构图](assets/architecture.svg)

---

## 执行与体检流程

```mermaid
flowchart LR
    A["运行 vm-check.exe"] --> B["自动启用 UTF-8 ANSI 控制台<br/>并检测管理员权限"]
    B --> C["执行 12 项底层<br/>硬件与系统探测"]
    C --> D["汇总 CoherenceSnapshot"]
    D --> E["执行 9 项整机跨源<br/>硬件一致性体检"]
    E --> F["终端输出中文汇总<br/>[通过] / [警告] / [异常] / [信息]"]
    F --> G["同目录自动保存带时间戳<br/>vm-check-*.txt (BOM) 与 .json"]
```

---

## 13 项检查维度

| 序号 | 检查模块 | 检查内容 |
| :--- | :--- | :--- |
| 1 | **系统概览** | 物理内存、显示器分辨率、主机名、开机时长、音频/多媒体端点 |
| 2 | **CPU 与 CPUID** | 处理器厂商/型号/线程数、Hypervisor 标志位（Leaf 1 `ECX[31]`）、虚拟化签名叶（`0x40000000`）、`invtsc`、RDTSC/CPUID 指令周期采样 |
| 3 | **SMBIOS 固件表（`RSMB`）** | Type 0（含 VM 位）/1/2/3（含 `chassis-type`）/4/11/17（容量、DDR 代际与 `SODIMM`/`DIMM` 形态、速率、厂商、料号、序列号）全字符串扫描 |
| 4 | **ACPI 固件表与 AML 字节码** | 枚举全部 ACPI 表（含注册表多份 `SSDT`）的 `OEM ID` / `Table ID` / `Creator ID`，检查 `WAET`、扫描 `DSDT`/`SSDT` 残留字样及 `PNP0C0A` / `ACPI0003` 电池电源定义 |
| 5 | **显卡 GPU** | 显示适配器名称、PCI `VID:DID`、`SubVendor:SubDevice`、厂商与驱动 |
| 6 | **PCI / PCIe 总线** | 全量枚举 PCI 设备并检查虚拟 Vendor / SubVendor（`1AF4` / `1B36` / `1234` / `15AD` / `80EE` 等）及名称字段 |
| 7 | **存储与硬盘** | 通过 `IOCTL_STORAGE_QUERY_PROPERTY` 读取 `PhysicalDrive0..15` 的总线、型号、固件与序列号，并扫描 `HARDWARE\DEVICEMAP\Scsi` |
| 8 | **网卡与 MAC** | 列出所有非回环网卡 MAC，检查本地管理位（`0x02`）与常见虚拟化 OUI |
| 9 | **已接入 USB 设备** | 枚举 USB 设备并检查 `VID_0627` 等虚拟 USB 标识 |
| 10 | **固件安全与电源** | UEFI 模式、UEFI Secure Boot 状态、TPM 2.0（TBS）、VBS/HVCI、电池/外接电源状态、ACPI PnP 设备扫描 |
| 11 | **Windows 注册表硬件树** | `System\BIOS`、`SystemBiosVersion`、`CentralProcessor\0`、`Control\SystemInformation`、`HARDWARE\ACPI` 子键 |
| 12 | **虚拟化驱动、服务与文件残留** | 检查 VirtIO / QEMU-GA / SPICE / VirtualBox / VMware 服务、`System32\drivers` 驱动文件、设备句柄（`\\.\*`）、安装目录与运行中进程 |
| 13 | **整机硬件交叉自洽性体检（9 项）** | 整机/主板/机箱品牌统一、品牌↔ACPI 表头对齐、品牌↔PCI SubVendor 对齐、机箱形态↔电池/SODIMM 搭配、CPUID↔SMBIOS 对齐、物理内存↔SMBIOS 容量、BIOS 版本跨源同步、显卡纯粹性、Win11 安全完整度 |

---

## 使用方式

从 [Releases](https://github.com/kiln-vm/kiln-vm-check/releases) 下载 `vm-check.exe`，推荐在 `cmd.exe` 或 PowerShell 中直接运行：

```cmd
vm-check.exe
vm-check.exe --out report.txt --no-pause
vm-check.exe --json --out report.json --no-pause
```

### 命令行参数

| 参数 | 说明 |
| :--- | :--- |
| `--json` | 在终端直接输出 JSON 格式 |
| `--out <路径>` | 额外将报告写入指定路径（`.json` 后缀输出 JSON） |
| `--no-save` | 不在程序同目录自动生成 `.txt` / `.json` 日志 |
| `--no-pause` | 执行结束后直接退出，不等待按回车 |

默认每次运行都会在 `vm-check.exe` 同目录自动保存两份带时间戳的完整报告：
- `vm-check-YYYYMMDD-HHMMSS.txt`（带 UTF-8 BOM，Windows 记事本直接打开不乱码）
- `vm-check-YYYYMMDD-HHMMSS.json`（结构化 JSON，便于前后对比与自动化检查）

---

## 编译与测试

需要 **Go 1.24+**（支持在 Linux 上直接交叉编译）：

```bash
# 运行单元测试（可选传 VM_CHECK_BATTERY_AML=/path/to/battery.aml 校验电池表）
go test -v ./...

# 交叉编译 Windows x64 单文件程序
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o vm-check.exe .
```

---

## 仓库目录结构

```text
kiln-vm-check/
├── assets/
│   └── architecture.svg   # 架构总览图
├── main.go                # 入口、命令行参数、控制台初始化与双日志保存
├── cpuid_amd64.s          # 原生 x86-64 CPUID / RDTSC 汇编实现
├── cpuid.go               # CPU 特性与指令周期采样
├── smbios.go              # 原始 SMBIOS (RSMB) 二进制解析与校验
├── acpi.go                # ACPI 表头解析与 AML 字节码扫描
├── coherence.go           # 9 项整机跨源一致性检查引擎
├── probes_windows.go      # Windows API / SetupAPI / 注册表 / IOCTL / TBS 探测实现
├── probes_stub.go         # 非 Windows 平台占位文件（便于 Linux 侧跑单测）
├── markers.go             # 虚拟化特征串与 OUI 规则表
├── report.go              # 终端 ANSI 彩色与纯文本报告渲染器
├── parsers_test.go        # 解析器、AML 与一致性规则单元测试
├── README.md              # 英文主文档（默认）
└── README.zh-CN.md        # 简体中文文档
```

---

## 许可证

本项目采用 [Apache License 2.0](LICENSE) 许可证。
