<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/banner-light.svg">
  <img alt="kiln-vm-check — Windows hardware identity and cross-source consistency inspector" src="docs/images/banner-light.svg" width="100%">
</picture>

<p>
  <a href="https://github.com/kiln-vm/kiln-vm-check/releases"><img alt="Release" src="https://img.shields.io/github/v/release/kiln-vm/kiln-vm-check?style=flat-square&color=15803d"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/kiln-vm/kiln-vm-check?style=flat-square"></a>
  <img alt="Go 1.24+" src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat-square">
  <img alt="Platform: Windows x64" src="https://img.shields.io/badge/platform-Windows%20x64-0078D4?style=flat-square">
  <img alt="Dependencies: none" src="https://img.shields.io/badge/dependencies-none-15803d?style=flat-square">
</p>

<p><b>English</b> · <a href="README.zh-CN.md">简体中文</a></p>

<p>
  <a href="#overview">Overview</a> ·
  <a href="#features">Features</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#installation">Installation</a> ·
  <a href="#usage">Usage</a> ·
  <a href="#reference">Reference</a>
</p>

</div>

**kiln-vm-check** (`vm-check.exe`) is a single-file Windows x64 diagnostic
inspector. It reads the machine's hardware identity from many independent
sources (CPUID, SMBIOS, ACPI, the PnP device tree, storage, network, TPM and the
registry), checks with nine rules whether those sources agree with each other,
and lists the virtualization-related artefacts it finds. It is written for people
who assemble or verify [Kiln](https://github.com/kiln-vm/kiln) Windows guests and
want one report that shows where a configured identity is consistent and where it
is not, instead of collecting the same facts by hand from a dozen tools.

> [!TIP]
> **Recommended setup: the full kiln-vm stack.** Run VMs with [Kiln](https://github.com/kiln-vm/kiln), use
> [kiln-qemu](https://github.com/kiln-vm/kiln-qemu) as the QEMU binary and [kiln-ovmf](https://github.com/kiln-vm/kiln-ovmf) as the UEFI
> firmware, add [kiln-hardware-profile](https://github.com/kiln-vm/kiln-hardware-profile) for a coherent OEM hardware
> identity, and check the result inside Windows with [kiln-vm-check](https://github.com/kiln-vm/kiln-vm-check). Each
> part also works on its own with stock QEMU and OVMF, but only together does one identity reach
> SMBIOS, ACPI, PCI and the firmware: kiln-qemu patches 0002–0004 add the QEMU options
> kiln-hardware-profile writes, and kiln-ovmf applies the identity to the tables the firmware
> builds itself.

## Overview

`vm-check.exe` is a console program with no installer and no configuration file.
Run it, read the colour-coded report, and find a plain-text and a JSON copy of the
same report next to the executable. Every probe only reads; the only files it
writes are the reports.

| | |
| :--- | :--- |
| Version | `v1.2.0` (`toolVersion` in `main.go`, latest release) |
| Platform | Windows x64 (`GOOS=windows GOARCH=amd64`); the PE header declares Windows 10.0 |
| Language | Go standard library only, plus x86-64 Go assembly for `CPUID` / `RDTSC` |
| Toolchain | Go 1.24 or newer (`go.mod`); `CGO_ENABLED=0` |
| Binary | one PE file, 3,442,688 bytes for v1.2.0; calls only DLLs that ship with Windows |
| Report language | Simplified Chinese (console text, `.txt` and the JSON values) |
| Report contents | 13 sections; section 13 holds the 9 cross-source rules |
| Licence | [Apache-2.0](LICENSE) |
| Related | [kiln](https://github.com/kiln-vm/kiln) · [kiln-hardware-profile](https://github.com/kiln-vm/kiln-hardware-profile) |

## Features

### Thirteen inspection areas

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/inspection-areas-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/inspection-areas-light.svg">
  <img alt="The thirteen inspection areas and the Windows data source each one reads" src="docs/images/inspection-areas-light.svg" width="100%">
</picture>

Each area becomes one numbered section of the report, in this order.

| # | Area | Reads | Reports |
| :-: | :--- | :--- | :--- |
| 1 | **System overview** | `GlobalMemoryStatusEx`, `GetSystemMetrics`, host name, `GetTickCount64`, SetupAPI `SWD` enumerator | Physical RAM (WARN below 3.5 GiB), resolution and monitor count, computer name, uptime, audio endpoints (WARN if none) |
| 2 | **CPU / CPUID** | `CPUID` and `RDTSC` from `cpuid_amd64.s` | Vendor, brand string, logical threads; hypervisor-present bit `CPUID.1:ECX[31]`; leaf `0x40000000` signature and `0x40000001`; invariant TSC `0x80000007:EDX[8]`; min / median / P90 cycles of 64 timed `CPUID` calls |
| 3 | **SMBIOS** | `GetSystemFirmwareTable('RSMB')`, parsed in `smbios.go` | Version; Type 0 BIOS and its VM bit (extension byte 2, bit 4); Types 1, 2, 3 (incl. chassis type), 4, 11; every Type 17 module (size, DDR type, `DIMM`/`SODIMM`, speed, vendor, part number, serial); a sweep of every SMBIOS string |
| 4 | **ACPI and AML** | `EnumSystemFirmwareTables('ACPI')` plus `HKLM\HARDWARE\ACPI\DSDT` and `\SSDT` copies, de-duplicated | Table list with OEM ID, table ID, creator ID and size; OEM ID distribution; header marker scan; `WAET` presence (WARN); DSDT/SSDT AML token scan; battery `PNP0C0A`, AC adapter `ACPI0003`, `TPM2` table |
| 5 | **GPU** | SetupAPI `PCI` devices of class `Display` | Adapter name, `VID:DID`, `SubVendor:SubDevice`, manufacturer, driver service; FAIL on a virtual vendor ID or name marker |
| 6 | **PCI / PCIe** | SetupAPI `PCI` hardware IDs (`VEN_…&DEV_…&SUBSYS_…`) | Device count and key controllers; virtual Vendor and SubVendor IDs; name markers; full device list |
| 7 | **Storage** | `IOCTL_STORAGE_QUERY_PROPERTY` on `\\.\PhysicalDrive0` … `15`, `HKLM\HARDWARE\DEVICEMAP\Scsi` | Bus type, vendor, model, firmware revision, serial (WARN if empty); SCSI map identifiers |
| 8 | **Network and MAC** | Go `net.Interfaces` | Every non-loopback adapter with a MAC: known virtual OUI (FAIL), locally administered bit `0x02` (WARN), name markers |
| 9 | **USB** | SetupAPI `USB` enumerator | Attached devices with first hardware ID; `VID_0627` and `VID_0409&PID_55AA`, name markers |
| 10 | **Firmware security and power** | `GetFirmwareType`, `SecureBoot\State`, `GetFirmwareEnvironmentVariableW`, `Tbsi_GetDeviceInfo`, `Services\TPM\WMI`, `DeviceGuard`, `GetSystemPowerStatus`, SetupAPI `ACPI` | UEFI or Legacy, Secure Boot and Setup Mode, raw UEFI variables (when readable), TPM version and manufacturer ID, VBS and HVCI, AC and battery, ACPI PnP IDs |
| 11 | **Registry hardware tree** | `HARDWARE\DESCRIPTION\System`, `…\System\BIOS`, `…\CentralProcessor\0`, `Control\SystemInformation`, `HARDWARE\ACPI\{DSDT,FADT,RSDT,SSDT}` | Each group of values checked against the marker list; ACPI OEM and table subkey names |
| 12 | **Virtualization artefacts** | Service keys, `%SystemRoot%\System32\drivers`, device paths, `C:\Program Files`, Toolhelp32 process list | 23 guest service names, 17 driver files, 6 device nodes, 5 tool folders, 10 process names |
| 13 | **Cross-source coherence** | The `CoherenceSnapshot` filled by areas 1–12 | The nine rules below |

### Nine coherence rules

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/coherence-rules-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/coherence-rules-light.svg">
  <img alt="Matrix of the nine coherence rules and the sources each rule compares" src="docs/images/coherence-rules-light.svg" width="100%">
</picture>

Section 13 (`EvaluateCoherence` in `coherence.go`) compares facts that the
probes collected from different sources. Brands are recognised through a built-in
table of seven OEMs (Lenovo, ASUS, MSI, GIGABYTE, Dell, HP, Acer), each with its
PCI SubVendor ID and accepted ACPI OEM IDs. The *primary brand* is the SMBIOS
Type 1 manufacturer, or the Type 2 manufacturer when Type 1 is not recognised. A
rule whose inputs could not be read produces no finding.

| # | Rule | Compares | PASS | WARN | FAIL / INFO |
| :-: | :--- | :--- | :--- | :--- | :--- |
| 1 | System / board / chassis brand | SMBIOS Type 1, 2 and 3 manufacturers | all recognised makers are one brand | — | FAIL: more than one brand; INFO: no maker in the table |
| 2 | Brand ↔ ACPI OEM ID | Primary brand vs the OEM ID of every ACPI table header | every non-empty OEM ID matches | some match, some do not | FAIL: none match |
| 3 | Brand ↔ PCI SubVendor | Primary brand's SubVendor vs PCI SubVendor IDs | brand's ID present, no other table brand | brand's ID present plus another table brand (normal for passed-through cards) | FAIL: no device carries the brand's ID |
| 4 | Chassis type ↔ parts | Type 3 chassis vs Windows battery, AML `PNP0C0A`, Type 17 form factor, GPU names | no mismatch | laptop chassis (`0x08 0x09 0x0A 0x0E 0x1F`) without a Windows battery, without `PNP0C0A` (when ACPI tables were read) or with `DIMM`; desktop chassis (`0x03 0x04 0x06 0x07`) with `SODIMM` or a "Laptop" GPU | — |
| 5 | CPUID ↔ SMBIOS Type 4 | CPUID vendor and logical thread count vs the first Type 4 entry | vendor family and thread count agree | AMD vs Intel disagree, or thread counts differ | — |
| 6 | RAM ↔ Type 17 total | `GlobalMemoryStatusEx` total vs the sum of Type 17 sizes | difference ≤ 12 % of the Type 17 sum | difference above 12 % | — |
| 7 | BIOS version sync | Type 0 BIOS version vs registry `System\BIOS\BIOSVersion`; SSDT OEM table IDs | registry agrees (case-insensitive) or is absent; an SSDT table ID equal to the version is noted | registry value differs | — |
| 8 | Display adapters | Display-class devices, physical vs virtual (virtual vendor ID, name marker or "Basic Display") | physical adapters only | virtual adapters only | FAIL: physical and virtual together |
| 9 | Secure Boot + TPM 2.0 | Registry Secure Boot state vs TBS TPM version | Secure Boot on and TPM 2.0 | anything else (only when the Secure Boot state was readable) | — |

### Virtualization artefact inventory

Besides the consistency rules, several sections report the presence of
well-known virtualization-related identifiers so that a report shows exactly
which of them a machine exposes. The lists are in [`markers.go`](markers.go) and
[`probes_windows.go`](probes_windows.go):

- **String markers:** 31 case-insensitive tokens (for example `qemu`, `bochs`,
  `ovmf`, `virtio`, `vmware`, `vbox`, `hyper-v`, `swtpm`) checked in SMBIOS
  strings, ACPI headers, device names, disk identifiers, registry values and
  adapter names. Tokens of three letters or fewer (`kvm`, `xen`, `q35`) only
  match as whole words.
- **CPU:** the hypervisor-present bit and a table of 12 leaf `0x40000000`
  signatures (KVM, Hyper-V, VMware, VirtualBox, Xen, Parallels, QEMU TCG, bhyve,
  QNX, ACRN).
- **Firmware:** SMBIOS Type 0 VM bit, chassis type `0x01`/`0x02` (WARN), the
  `WAET` table, and nine AML tokens such as `QEMU0002` and `VMBATT`.
- **Devices:** 9 PCI vendor IDs (`1AF4`, `1B36`, `1234`, `15AD`, `80EE`, `5853`,
  `1414`, `1AB8`, `1D0F`), 11 MAC OUI prefixes, two USB IDs, and the ACPI PnP IDs
  `QEMU0002`, `VMBUS`, `VMBATT`.
- **Guest software:** 23 service keys, 17 driver files, 6 device nodes, 5 install
  folders and 10 process names of VirtIO, QEMU guest agent, SPICE, VirtualBox,
  VMware, Parallels and Xen tools.

### Reports and output files

- **Colour console report.** The console is switched to code page 65001 (UTF-8)
  and virtual-terminal processing is enabled, so status tags are coloured; if
  that fails the same report is printed without colour.
- **Automatic copies.** Unless `--no-save` is given, every run writes
  `vm-check-YYYYMMDD-HHMMSS.txt` (UTF-8 with BOM, so Notepad shows the Chinese
  text correctly) and `vm-check-YYYYMMDD-HHMMSS.json` into the folder that holds
  the executable, and prints their paths.
- **Machine-readable JSON.** `--json` prints the JSON to stdout instead of the
  text report. The JSON has the same sections, findings and summary.
- **Extra copy.** `--out PATH` writes one more file: JSON when `--json` is set or
  `PATH` ends in `.json`, otherwise the text report with BOM.
- **Summary of items to review.** The report ends with counts per status and a
  list of every WARN and FAIL, each with its category and first detail line.

### Single file and read only

- **No dependencies.** Pure Go with `CGO_ENABLED=0`; Windows APIs are loaded
  lazily from `kernel32`, `advapi32`, `setupapi`, `user32` and `tbs`. The TPM
  query is skipped when `Tbsi_GetDeviceInfo` is not available.
- **Read-only probes.** Registry keys are opened with `KEY_READ`, disks and device
  nodes are opened with zero access rights only to query them, and processes are
  listed from a Toolhelp32 snapshot. Apart from the console mode, the program
  changes nothing on the machine except writing its report files.
- **Elevation recorded.** The header states whether the process runs elevated
  (`TokenElevation`). Probes whose API call fails are omitted or reported as WARN
  instead of stopping the run.

## Architecture

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/architecture-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/architecture-light.svg">
  <img alt="Architecture: Windows data sources feed 12 probe sections, which fill the report and a CoherenceSnapshot evaluated by 9 rules" src="docs/images/architecture-light.svg" width="100%">
</picture>

- **Data sources.** CPU instructions come from two small assembly routines
  (`cpuidRaw`, `rdtscRaw`). Everything else is a Windows API reached through
  `syscall.NewLazyDLL`: firmware tables, SetupAPI, the registry, a storage IOCTL,
  kernel32/user32 system calls, TPM Base Services, plus Go's `os` and `net`.
- **Probe sections 1–12.** `RunPlatformProbes` in `probes_windows.go` calls each
  probe in turn. Every probe returns a list of `Finding` values
  (`category`, `check`, `status`, `value`, `detail`) that becomes one report
  section, and also stores the facts it read in a shared `CoherenceSnapshot`.
- **Evaluate.** After the last probe, `EvaluateCoherence` runs the nine rules on
  the snapshot and its findings are appended as section 13.
- **Report and output.** `Report.Finalize` counts PASS, WARN, FAIL and INFO and
  collects every WARN and FAIL. `Render` produces the text (with or without ANSI
  colour) and `main.go` marshals the JSON, then writes the console output, the two
  automatic copies and the optional `--out` file.

On other operating systems `probes_stub.go` replaces the Windows probes with the
CPU section only; it exists so that the parsers and rules can be unit-tested on
Linux.

## How it works

### Run sequence

```mermaid
flowchart TD
    A["vm-check.exe starts"] --> B["Parse flags<br/>--json --out --no-save --no-pause"]
    B --> C["Console setup<br/>code page 65001, VT colour"]
    C --> D["Header facts<br/>Windows build, arch, elevation"]
    D --> E["Sections 1-12<br/>read-only probes"]
    E -- "findings" --> R["Report.Sections"]
    E -- "facts" --> S["CoherenceSnapshot"]
    S --> F["Section 13<br/>9 coherence rules"]
    F --> R
    R --> G["Finalize<br/>count PASS / WARN / FAIL / INFO"]
    G --> H["Render text and marshal JSON"]
```

### Output routing

```mermaid
flowchart LR
    R["Rendered report"] --> J{"--json?"}
    J -- "yes" --> JO["stdout: JSON"]
    J -- "no" --> V{"VT colour enabled?"}
    V -- "yes" --> CO["stdout: ANSI text"]
    V -- "no" --> PL["stdout: plain text"]
    R --> NS{"--no-save?"}
    NS -- "no" --> SV["beside the exe:<br/>vm-check-YYYYMMDD-HHMMSS.txt (BOM)<br/>vm-check-YYYYMMDD-HHMMSS.json"]
    R --> O{"--out PATH?"}
    O -- "--json or .json" --> OJ["PATH: JSON"]
    O -- "otherwise" --> OT["PATH: text with BOM"]
    R --> P{"started from Explorer<br/>and no --no-pause?"}
    P -- "yes" --> W["wait for Enter"]
```

"Started from Explorer" means the process is the only one attached to its
console (`GetConsoleProcessList` returns 1), which is the case after a
double-click. Run from `cmd.exe` or PowerShell, the program never waits.

### Report layout

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/report-layout-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/report-layout-light.svg">
  <img alt="Layout diagram of the text report (header, numbered sections, findings, summary, items to review) and the JSON structure" src="docs/images/report-layout-light.svg" width="100%">
</picture>

This is a diagram of the templates in `report.go` and the JSON fields in
`report.go`/`main.go`, not a captured report. Each finding line is
`[status] check: value`, optionally followed by indented detail lines. The four
status tags are:

| Tag | Meaning | Colour |
| :--- | :--- | :--- |
| `通过` PASS | Consistent, and no virtualization-related identifier found | green |
| `警告` WARN | A difference worth reviewing, or a value that could not be read | yellow |
| `异常` FAIL | A virtualization-related identifier was found, or sources contradict each other | red |
| `信息` INFO | Informational value, no judgement | grey |

## In action

There was no Windows machine available while this README was written, so no
report is shown here. The pictures below are real output from the repository's
own tooling, run on Linux.

The unit tests and `go vet` (for the Linux and the Windows build):

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/term-go-test-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/term-go-test-light.svg">
  <img alt="Terminal: go test -v passes all six tests; go vet is clean for Linux and Windows" src="docs/images/term-go-test-light.svg">
</picture>

Cross-compiling the v1.2.0 sources: the resulting file is byte-identical to the
`vm-check.exe` attached to the v1.2.0 release (same SHA-256 as the release
asset).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/term-build-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/term-build-light.svg">
  <img alt="Terminal: cross-compiling vm-check.exe on Linux; the SHA-256 matches the v1.2.0 release asset" src="docs/images/term-build-light.svg">
</picture>

## Requirements

| To | You need |
| :--- | :--- |
| Run | Windows on x64 (the PE header declares subsystem version 10.0) |
| Colour output | A console that accepts virtual-terminal sequences; otherwise plain text is printed |
| Full results | Nothing extra; the header records whether the run was elevated, and reads that Windows refuses are reported as missing or WARN |
| Build | Go 1.24 or newer on any OS; no C compiler (`CGO_ENABLED=0`) |
| Test | Go 1.24+ on an x86-64 host (the CPU probe runs real `CPUID`) |

## Installation

### Prebuilt binary

Download `vm-check.exe` and `SHA256SUMS.txt` from the
[latest release](https://github.com/kiln-vm/kiln-vm-check/releases/latest), or
with the GitHub CLI:

```bash
gh release download v1.2.0 -R kiln-vm/kiln-vm-check
```

Check the hash on Windows and compare it with `SHA256SUMS.txt`:

```powershell
Get-FileHash .\vm-check.exe -Algorithm SHA256
```

Copy the file anywhere inside the Windows machine; there is nothing to install.

### From source

```bash
git clone https://github.com/kiln-vm/kiln-vm-check.git
cd kiln-vm-check
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o vm-check.exe .
```

The command works on Linux, macOS and Windows hosts. `vm-check.exe` and the
`vm-check-*.txt` / `vm-check-*.json` reports are listed in `.gitignore`.

## Quick start

1. Copy `vm-check.exe` into the Windows machine you want to inspect.
2. Double-click it, or run `vm-check.exe` from `cmd.exe` or PowerShell.
3. Read the summary at the end: the counts per status and the list of items to
   review.
4. Open `vm-check-YYYYMMDD-HHMMSS.txt` or `.json` next to the executable to keep
   or compare the result.

## Usage

```bat
:: full report in the console, plus the two automatic copies
vm-check.exe

:: console report only, nothing written to disk
vm-check.exe --no-save

:: also write the text report to a chosen path
vm-check.exe --out C:\reports\before.txt

:: JSON on stdout, one JSON copy at a chosen path, no automatic copies
vm-check.exe --json --no-save --out C:\reports\before.json
```

Flags may be written with one or two dashes (`-json` or `--json`), as with every
Go `flag` program.

**Reading the report.** Start with the summary at the bottom. Each listed item
names its category (for example `整机自洽校验` for the coherence rules) and the
check, so you can scroll up to the full finding and its detail lines. Rule 3, for
example, explains in its detail that a SubVendor from another brand is expected
for a passed-through card.

**Using the JSON.** The exit status does not depend on the findings (see
[Exit status](#exit-status)), so scripts should read `summary` instead:

```powershell
.\vm-check.exe --no-save --out report.json
$r = Get-Content .\report.json -Raw -Encoding UTF8 | ConvertFrom-Json
$r.summary | Select-Object pass, warn, fail, info
$r.summary.flags | Format-Table category, check, status, value
```

Keeping the JSON of two runs (for example before and after changing a hardware
profile) gives a direct, field-by-field comparison of what changed.

## Reference

### Command-line flags

| Flag | Default | Effect |
| :--- | :--- | :--- |
| `--json` | off | Print the report as JSON on stdout instead of text. Disables colour and the "saved" messages. |
| `--out PATH` | empty | Also write the report to `PATH`: JSON if `--json` is set or the extension is `.json` (lower case), otherwise text with a UTF-8 BOM. |
| `--no-save` | off | Do not write the automatic `vm-check-<stamp>.txt` / `.json` copies. |
| `--no-pause` | off | Do not wait for Enter when started from Explorer. |
| `--help` | | Print the flag list and exit with status 0. |

The usage text is Go's standard `flag` output and is the same on every platform;
this capture comes from a Linux test build of the same `main.go`:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/term-help-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/term-help-light.svg">
  <img alt="Terminal: vm-check --help lists the flags -json, -no-pause, -no-save and -out" src="docs/images/term-help-light.svg">
</picture>

### Exit status

| Status | When |
| :-: | :--- |
| `0` | The run completed (whatever the findings), or `--help` was given |
| `1` | The report could not be encoded as JSON |
| `2` | An unknown flag or a bad flag value (Go `flag` behaviour) |

Failures to write a report file are printed as `[警告]` on stderr and do not
change the exit status.

### Output files

| File | Written when | Content |
| :--- | :--- | :--- |
| `vm-check-YYYYMMDD-HHMMSS.txt` | default (no `--no-save`) | Plain text report, UTF-8 with BOM, local time stamp |
| `vm-check-YYYYMMDD-HHMMSS.json` | default (no `--no-save`) | JSON, two-space indent, trailing newline |
| `PATH` from `--out` | `--out` given | JSON or text with BOM, see the flag table |

The automatic copies go to the directory of the executable (from
`os.Executable`), falling back to the current directory.

### JSON fields

| Field | Type | Content |
| :--- | :--- | :--- |
| `tool`, `version` | string | `vm-check`, `1.2.0` |
| `timestamp` | string | Local time, `YYYY-MM-DD hh:mm:ss TZ` |
| `host_os` | string | `ProductName DisplayVersion (Build N.UBR)` from the registry |
| `arch` | string | `amd64` |
| `elevated` | bool | Whether the process token is elevated |
| `sections[].title` | string | Section title |
| `sections[].findings[]` | object | `category`, `check`, `status`, `value`, optional `detail` |
| `summary.pass` / `warn` / `fail` / `info` | number | Counts across all sections |
| `summary.flags[]` | array | Every WARN and FAIL finding; omitted when there are none |

`status` holds the Chinese tag: `通过`, `警告`, `异常` or `信息`.

### Built-in tables

| Table | Entries | Defined in |
| :--- | :-: | :--- |
| Virtualization string markers | 31 | `virtualStringMarkers`, `markers.go` |
| Hypervisor CPUID signatures | 12 | `knownHypervisorVendors`, `markers.go` |
| Virtual PCI vendor IDs | 9 | `virtualPCIVendors`, `markers.go` |
| Virtual MAC OUI prefixes | 11 | `virtualMACOUIs`, `markers.go` |
| AML tokens | 9 | `EvaluateACPIData`, `acpi.go` |
| OEM brands (keywords, SubVendor, ACPI OEM IDs) | 7 | `knownBrands`, `coherence.go` |
| Guest services / driver files / device nodes / folders / processes | 23 / 17 / 6 / 5 / 10 | `probeVMArtifacts`, `probes_windows.go` |

## Ecosystem

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/ecosystem-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/ecosystem-light.svg">
  <img alt="The Kiln ecosystem: five repositories from VM definition to verified guest" src="docs/images/ecosystem-light.svg" width="100%">
</picture>

kiln-vm-check is the last step of the pipeline: it runs inside the Windows guest
and reports how consistent the identity produced by kiln-hardware-profile,
kiln-ovmf and kiln-qemu looks from the inside. It also works on any other Windows
x64 machine, physical or virtual.

| Repository | Role | Latest | Language |
| :--- | :--- | :--- | :--- |
| [kiln](https://github.com/kiln-vm/kiln) | Orchestrator: `kilnd` daemon + `kiln` CLI | v0.9.3 | Rust |
| [kiln-qemu](https://github.com/kiln-vm/kiln-qemu) | QEMU 11.1.4 + 5 subsystem patches | v1.1.1 | C |
| [kiln-ovmf](https://github.com/kiln-vm/kiln-ovmf) | Dynamic OEM UEFI firmware (edk2-stable202611) | v1.1.1 | EDK II / Python |
| [kiln-hardware-profile](https://github.com/kiln-vm/kiln-hardware-profile) | Plan v2 plugin: coherent OEM hardware identity | v1.2.2 | Python |
| [kiln-vm-check](https://github.com/kiln-vm/kiln-vm-check) | Windows guest identity & consistency inspector | v1.2.0 | Go |

## Development

```bash
go test -v ./...                         # unit tests (any OS, x86-64 host)
go vet ./...                             # Linux build
GOOS=windows GOARCH=amd64 go vet ./...   # Windows build
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o vm-check.exe .
```

| Test | Covers |
| :--- | :--- |
| `TestFindVirtualMarkers` | Real OEM strings give no hits; eight virtual strings give the expected marker |
| `TestParsePCIHardwareIDs` | `SUBSYS_380117AA` is split into SubDevice `3801` and SubVendor `17AA` |
| `TestSMBIOSCleanAndDirty` | A synthetic RSMB buffer (Types 0, 3, 17, 127) parses without WARN/FAIL; setting the Type 0 VM bit is detected |
| `TestACPILenovoBatteryAMLIsClean` | A battery SSDT (`LENOVO` / `LPCN61WW`) has a clean header, no flags and a detected `PNP0C0A` |
| `TestCoherenceCleanAndMismatch` | A consistent laptop snapshot passes all nine rules; a contradictory one yields at least two FAIL and two WARN |
| `TestProbeCPUOnCurrentHost` | The CPU probe runs real `CPUID`/`RDTSC` and returns findings |

`TestACPILenovoBatteryAMLIsClean` reads the AML file named by the
`VM_CHECK_BATTERY_AML` environment variable, or
`../../kiln-hardware-profile/hardware-profile/assets/battery-lenovo-LPCN61WW.aml`
relative to the package; it is skipped when the file does not exist.

```bash
VM_CHECK_BATTERY_AML=/path/to/battery-lenovo-LPCN61WW.aml go test -v -run ACPI ./...
```

## Project layout

```text
kiln-vm-check/
├── docs/images/        # README pictures (SVG, light and dark)
├── main.go             # flags, console setup, report output, automatic copies
├── cpuid_amd64.s       # CPUID and RDTSC in Go assembly
├── cpuid.go            # CPU section: vendor, hypervisor leaves, TSC, timing
├── smbios.go           # RSMB parser and SMBIOS findings
├── acpi.go             # ACPI header parser, AML scan
├── coherence.go        # CoherenceSnapshot, brand table, the nine rules
├── probes_windows.go   # Windows probes (sections 1, 3-12) and registry helpers
├── probes_stub.go      # non-Windows stub: CPU section only, for tests
├── markers.go          # marker, signature, PCI vendor and OUI tables
├── report.go           # Finding / Section / Report types, text renderer
├── parsers_test.go     # unit tests
├── go.mod              # module vm-check, go 1.24
├── LICENSE
├── README.md
└── README.zh-CN.md
```

## License

kiln-vm-check is licensed under the [Apache License 2.0](LICENSE).
