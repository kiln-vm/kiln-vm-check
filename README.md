# kiln-vm-check

English | [简体中文](README.zh-CN.md)

**`vm-check`** is a zero-dependency, single-file Windows x64 hardware identity, cross-source consistency, and virtualization diagnostic inspector built for verifying [Kiln](https://github.com/kiln-vm/kiln) guest configurations. Cross-compiled from pure Go and x86-64 assembly (`cpuid_amd64.s`) with automatic Windows UTF-8 console setup and dual report logging.

> **Latest Release:** `v1.2.0` · **Target:** Windows x64 (`.exe`) · **Runtime Dependencies:** None (single static PE binary)

---

## Architecture

![kiln-vm-check Architecture](assets/architecture.svg)

---

## Execution Pipeline

```mermaid
flowchart LR
    A["Launch vm-check.exe"] --> B["Init UTF-8 ANSI Console<br/>&amp; Privilege Detection"]
    B --> C["Execute 12 Low-Level<br/>Hardware &amp; OS Probes"]
    C --> D["Build CoherenceSnapshot"]
    D --> E["Evaluate 9 Cross-Source<br/>Consistency Rules"]
    E --> F["Render Terminal Summary<br/>PASS / WARN / FAIL / INFO"]
    F --> G["Auto-Save Timestamped<br/>vm-check-*.txt (BOM) &amp; .json"]
```

---

## 13 Inspection Dimensions

| # | Module | What It Inspects |
| :--- | :--- | :--- |
| 1 | **System Overview** | Physical RAM, display resolution, hostname, uptime, audio/multimedia endpoints |
| 2 | **CPU & CPUID** | Vendor, brand string, thread count, Hypervisor bit (Leaf 1 `ECX[31]`), hypervisor leaf (`0x40000000`), `invtsc`, RDTSC/CPUID cycle sampling |
| 3 | **SMBIOS (`RSMB`)** | Raw firmware table Type 0 (including VM bit), 1, 2, 3 (`chassis-type`), 4, 11, and 17 (capacity, DDR gen, `SODIMM`/`DIMM`, speed, vendor, part#, serial) |
| 4 | **ACPI & AML** | Enumerates all ACPI tables (including multi-instance `SSDT` in Registry), validates `OEM ID` / `Table ID` / `Creator ID`, checks `WAET`, scans `DSDT`/`SSDT` markers & `PNP0C0A` / `ACPI0003` battery/AC definitions |
| 5 | **GPU** | Display adapter name, PCI `VID:DID`, `SubVendor:SubDevice`, vendor, and driver |
| 6 | **PCI / PCIe Bus** | Full bus scan flagging virtual Vendor / SubVendor IDs (`1AF4`, `1B36`, `1234`, `15AD`, `80EE`, etc.) and names |
| 7 | **Storage & Disks** | `IOCTL_STORAGE_QUERY_PROPERTY` across `PhysicalDrive0..15` (bus type, model, firmware, serial) plus `HARDWARE\DEVICEMAP\Scsi` |
| 8 | **Network & MAC** | Non-loopback NIC MACs, locally-administered bit (`0x02`), and known virtualized OUI prefixes |
| 9 | **USB Devices** | Attached USB enumeration and virtual USB VID checks (e.g. `VID_0627`) |
| 10 | **Firmware Security & Power** | UEFI boot mode, UEFI Secure Boot, TPM 2.0 (TBS), VBS/HVCI, battery/AC status, ACPI PnP device scan |
| 11 | **Windows Registry Hardware Tree** | `System\BIOS`, `SystemBiosVersion`, `CentralProcessor\0`, `Control\SystemInformation`, `HARDWARE\ACPI` subkeys |
| 12 | **Virtualization Artifacts** | VirtIO / QEMU-GA / SPICE / VirtualBox / VMware services, `System32\drivers`, device handles (`\\.\*`), directories, and running processes |
| 13 | **Cross-Source Coherence (9 Checks)** | System/Board/Chassis brand match, Brand↔ACPI OEM match, Brand↔PCI SubVendor match, Chassis↔Battery/`SODIMM` match, CPUID↔SMBIOS match, Physical RAM↔SMBIOS capacity, BIOS version cross-sync, GPU purity, Win11 security completeness |

---

## Usage

Download `vm-check.exe` from [Releases](https://github.com/kiln-vm/kiln-vm-check/releases) and run it inside Windows (running from `cmd.exe` or PowerShell is recommended):

```cmd
vm-check.exe
vm-check.exe --out report.txt --no-pause
vm-check.exe --json --out report.json --no-pause
```

### CLI Flags

| Flag | Description |
| :--- | :--- |
| `--json` | Print JSON directly to stdout instead of formatted Chinese text |
| `--out <PATH>` | Write an extra copy of the report to the specified path (`.json` writes JSON) |
| `--no-save` | Disable automatic saving of timestamped `.txt` / `.json` files alongside the executable |
| `--no-pause` | Exit immediately without waiting for Enter |

By default, every run automatically writes two timestamped logs in the same directory as `vm-check.exe`:
- `vm-check-YYYYMMDD-HHMMSS.txt` (UTF-8 with BOM for Windows Notepad)
- `vm-check-YYYYMMDD-HHMMSS.json` (structured JSON for automated diffing)

---

## Build & Test

Requires **Go 1.24+** on Linux (or Windows):

```bash
# Run unit tests (optionally pass VM_CHECK_BATTERY_AML=/path/to/battery.aml)
go test -v ./...

# Cross-compile standalone Windows x64 executable
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o vm-check.exe .
```

---

## Repository Structure

```text
kiln-vm-check/
├── assets/
│   └── architecture.svg   # Architecture diagram
├── main.go                # Entry point, CLI flags, console & dual-log writer
├── cpuid_amd64.s          # Native x86-64 CPUID / RDTSC assembly routines
├── cpuid.go               # CPU feature & timing probes
├── smbios.go              # Raw SMBIOS (RSMB) binary parser & validator
├── acpi.go                # ACPI header & AML bytecode marker inspector
├── coherence.go           # 9-rule cross-source hardware coherence engine
├── probes_windows.go      # Windows API / SetupAPI / Registry / IOCTL / TBS probes
├── probes_stub.go         # Non-Windows build stub for Linux unit testing
├── markers.go             # Virtualization signature & OUI tables
├── report.go              # Terminal ANSI & plain-text report renderer
├── parsers_test.go        # Unit tests for parsers, AML, and coherence rules
├── README.md              # English documentation (default)
└── README.zh-CN.md        # Simplified Chinese documentation
```

---

## License

Licensed under the [Apache License, Version 2.0](LICENSE).
