# vm-check

零依赖、单文件 Windows x64 硬件信息与虚拟化特征体检工具（`v1.2.0`，纯 Go + x86-64 汇编交叉编译，全中文输出并自动切换 Windows 控制台 UTF-8 编码）。

## 13 项检查维度

1. **系统概览**：物理内存、显示器分辨率、主机名、开机时长、音频/多媒体端点
2. **CPU 与 CPUID**：处理器厂商/型号/线程数、Hypervisor 标志位（Leaf 1 `ECX[31]`）、虚拟化签名叶（`0x40000000`）、`invtsc`、RDTSC/CPUID 指令周期采样
3. **SMBIOS 固件表（`RSMB`）**：Type 0（含 VM 位）/1/2/3（含 `chassis-type`）/4/11/17（容量、DDR 代际与 SODIMM/DIMM 形态、速率、厂商、料号、序列号）全字符串扫描
4. **ACPI 固件表与 AML 字节码**：枚举全部 ACPI 表（含注册表内多份 `SSDT`）的 `OEM ID` / `Table ID` / `Creator ID`，检查 `WAET`、扫描 `DSDT`/`SSDT` 残留字样及 `PNP0C0A` / `ACPI0003` 电池电源定义
5. **显卡 GPU**：显示适配器名称、PCI `VID:DID`、`SubVendor:SubDevice`、厂商与驱动
6. **PCI / PCIe 总线**：全量枚举所有 PCI 设备并检查虚拟 Vendor / SubVendor（`1AF4` / `1B36` / `1234` / `15AD` / `80EE` 等）及名称字段
7. **存储与硬盘**：通过 `IOCTL_STORAGE_QUERY_PROPERTY` 读取 `PhysicalDrive0..15` 的总线、型号、固件与序列号，并扫描 `HARDWARE\DEVICEMAP\Scsi`
8. **网卡与 MAC**：列出所有非回环网卡 MAC、检查本地管理位（`0x02`）与常见虚拟化 OUI
9. **已接入 USB 设备**：枚举 USB 设备并检查 `VID_0627` 等虚拟 USB 标识
10. **固件安全与电源**：UEFI 模式、UEFI Secure Boot 状态、TPM 2.0（TBS）、VBS/HVCI、电池/外接电源状态、ACPI PnP 设备扫描
11. **Windows 注册表硬件树**：`System\BIOS`、`SystemBiosVersion`、`CentralProcessor\0`、`Control\SystemInformation`、`HARDWARE\ACPI` 子键
12. **虚拟化驱动、服务与文件残留**：检查 VirtIO / QEMU-GA / SPICE / VirtualBox / VMware 服务、`System32\drivers` 驱动文件、设备句柄（`\\.\*`）、安装目录与运行中进程
13. **整机硬件交叉自洽性体检（9 项）**：整机/主板/机箱品牌统一、品牌↔ACPI 表头对齐、品牌↔PCI SubVendor 对齐、机箱形态↔电池/SODIMM 搭配、CPUID↔SMBIOS 对齐、物理内存↔SMBIOS 容量、BIOS 版本跨源同步、显卡纯粹性、Win11 安全完整度

## 使用方式

- **推荐在 `cmd.exe` 中直接拖入或运行 `vm-check.exe`**（若双击被系统附件管理器拦截，用 CMD 运行即可）。
- 每次运行结束后，终端输出中文 `[通过]/[警告]/[异常]/[信息]` 汇总，并在程序同目录自动保存两份带时间戳的完整报告：
  - `vm-check-YYYYMMDD-HHMMSS.txt`（带 UTF-8 BOM，记事本直接打开不乱码）
  - `vm-check-YYYYMMDD-HHMMSS.json`（结构化 JSON）
- **命令行参数**：
  ```cmd
  vm-check.exe
  vm-check.exe --out report.txt --no-pause
  vm-check.exe --json --out report.json --no-pause
  ```

## 编译与测试

```bash
go test -v ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o vm-check.exe .
```
