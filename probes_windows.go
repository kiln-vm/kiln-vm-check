//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modAdvapi32 = syscall.NewLazyDLL("advapi32.dll")
	modSetupAPI = syscall.NewLazyDLL("setupapi.dll")
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modTbs      = syscall.NewLazyDLL("tbs.dll")

	procGetStdHandle                    = modKernel32.NewProc("GetStdHandle")
	procGetConsoleMode                  = modKernel32.NewProc("GetConsoleMode")
	procSetConsoleMode                  = modKernel32.NewProc("SetConsoleMode")
	procSetConsoleOutputCP              = modKernel32.NewProc("SetConsoleOutputCP")
	procSetConsoleCP                    = modKernel32.NewProc("SetConsoleCP")
	procGetConsoleProcessList           = modKernel32.NewProc("GetConsoleProcessList")
	procGlobalMemoryStatusEx            = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemFirmwareTable          = modKernel32.NewProc("GetSystemFirmwareTable")
	procEnumSystemFirmwareTables        = modKernel32.NewProc("EnumSystemFirmwareTables")
	procGetFirmwareType                 = modKernel32.NewProc("GetFirmwareType")
	procGetFirmwareEnvironmentVariableW = modKernel32.NewProc("GetFirmwareEnvironmentVariableW")
	procGetSystemPowerStatus            = modKernel32.NewProc("GetSystemPowerStatus")
	procGetTickCount64                  = modKernel32.NewProc("GetTickCount64")
	procCreateToolhelp32Snapshot        = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW                 = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW                  = modKernel32.NewProc("Process32NextW")

	procRegOpenKeyExW    = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegCloseKey      = modAdvapi32.NewProc("RegCloseKey")
	procRegQueryValueExW = modAdvapi32.NewProc("RegQueryValueExW")
	procRegEnumKeyExW    = modAdvapi32.NewProc("RegEnumKeyExW")
	procGetTokenInfo     = modAdvapi32.NewProc("GetTokenInformation")

	procSetupDiGetClassDevsW             = modSetupAPI.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInfo            = modSetupAPI.NewProc("SetupDiEnumDeviceInfo")
	procSetupDiGetDeviceRegistryProperty = modSetupAPI.NewProc("SetupDiGetDeviceRegistryPropertyW")
	procSetupDiDestroyDeviceInfoList     = modSetupAPI.NewProc("SetupDiDestroyDeviceInfoList")

	procGetSystemMetrics  = modUser32.NewProc("GetSystemMetrics")
	procTbsiGetDeviceInfo = modTbs.NewProc("Tbsi_GetDeviceInfo")
)

const (
	hkeyLocalMachine = syscall.Handle(0x80000002)
	keyRead          = 0x20019

	regSZ      = 1
	regBinary  = 3
	regDWORD   = 4
	regMultiSZ = 7

	digcfPresent    = 0x00000002
	digcfAllClasses = 0x00000004

	spdrpDeviceDesc   = 0x00000000
	spdrpHardwareID   = 0x00000001
	spdrpService      = 0x00000004
	spdrpClass        = 0x00000007
	spdrpMfg          = 0x0000000B
	spdrpFriendlyName = 0x0000000C

	ioctlStorageQueryProperty = 0x002D1400
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type spDevinfoData struct {
	cbSize    uint32
	classGuid [16]byte
	devInst   uint32
	reserved  uintptr
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

type tpmDeviceInfo struct {
	StructVersion    uint32
	TpmVersion       uint32
	TpmInterfaceType uint32
	TpmImpRevision   uint32
}

// InitConsole switches Windows console to UTF-8 (65001) and enables ANSI colors.
func InitConsole(wantANSI bool) bool {
	// Set UTF-8 codepage so Simplified Chinese never displays as GBK mojibake in CMD.
	procSetConsoleOutputCP.Call(65001)
	procSetConsoleCP.Call(65001)
	if !wantANSI {
		return false
	}
	const stdOutputHandle = ^uintptr(10) // -11
	h, _, _ := procGetStdHandle.Call(stdOutputHandle)
	if h == 0 || h == ^uintptr(0) {
		return false
	}
	var mode uint32
	r, _, _ := procGetConsoleMode.Call(h, uintptr(unsafe.Pointer(&mode)))
	if r == 0 {
		return false
	}
	const enableVT = 0x0004
	r, _, _ = procSetConsoleMode.Call(h, uintptr(mode|enableVT))
	return r != 0
}

// LaunchedFromExplorer returns true when this process owns the console alone (double-clicked in Explorer).
func LaunchedFromExplorer() bool {
	var pids [4]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

func IsElevated() bool {
	var token syscall.Token
	proc, err := syscall.GetCurrentProcess()
	if err != nil {
		return false
	}
	if err := syscall.OpenProcessToken(proc, syscall.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	var elev uint32
	var outLen uint32
	const tokenElevation = 20
	r, _, _ := procGetTokenInfo.Call(
		uintptr(token),
		tokenElevation,
		uintptr(unsafe.Pointer(&elev)),
		unsafe.Sizeof(elev),
		uintptr(unsafe.Pointer(&outLen)),
	)
	return r != 0 && elev != 0
}

func DetectHostOS() string {
	prod, _ := regReadString(hkeyLocalMachine, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "ProductName")
	disp, _ := regReadString(hkeyLocalMachine, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "DisplayVersion")
	build, _ := regReadString(hkeyLocalMachine, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "CurrentBuildNumber")
	ubr, ubrOK := regReadDWORD(hkeyLocalMachine, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "UBR")
	if build >= "22000" && strings.Contains(prod, "Windows 10") {
		prod = strings.Replace(prod, "Windows 10", "Windows 11", 1)
	}
	if ubrOK {
		return fmt.Sprintf("%s %s (Build %s.%d)", prod, disp, build, ubr)
	}
	return strings.TrimSpace(fmt.Sprintf("%s %s (Build %s)", prod, disp, build))
}

func RunPlatformProbes(r *Report) {
	snap := &CoherenceSnapshot{
		LogicalCPUs:   runtime.NumCPU(),
		PCISubVendors: make(map[string]int),
	}

	// 1. 系统概览
	r.AddSection("系统概览（内存 / 显示器 / 主机名）", probeSystemOverview(snap))

	// 2. CPU & CPUID
	_, ebx0, ecx0, edx0 := cpuidRaw(0, 0)
	snap.CPUVendor = cpuidString3(ebx0, ecx0, edx0)
	snap.CPUBrand = cpuBrandString()
	_, _, ecx1, _ := cpuidRaw(1, 0)
	snap.HypervisorBit = (ecx1 & (1 << 31)) != 0
	r.AddSection("CPU 与 CPUID 虚拟化检测", ProbeCPU())

	// 3. SMBIOS
	smbiosFindings := probeSMBIOS(snap)
	r.AddSection("SMBIOS 固件表（BIOS / 主板 / 机箱 / CPU / 内存条）", smbiosFindings)

	// 4. ACPI
	r.AddSection("ACPI 固件表与 AML 字节码扫描", probeACPI(snap))

	// 5. GPU & PCI / PCIe
	pciFindings, gpuFindings, usbFindings := probeDevices(snap)
	r.AddSection("显卡与显示适配器（GPU）", gpuFindings)
	r.AddSection("PCI / PCIe 总线设备（VID / DID / SubVendor）", pciFindings)

	// 6. 存储与硬盘
	r.AddSection("存储、NVMe 与硬盘（型号 / 固件 / 序列号）", probeStorage())

	// 7. 网卡与 MAC
	r.AddSection("网卡与 MAC 地址", probeNetwork(snap))

	// 8. USB 设备
	r.AddSection("已接入 USB 设备", usbFindings)

	// 9. UEFI 安全启动、TPM 2.0、VBS 与电源状态
	r.AddSection("UEFI 安全启动、TPM 2.0、VBS 与电源", probeFirmwareSecurity(snap))

	// 10. Windows 注册表硬件树与 ACPI 键
	r.AddSection("Windows 注册表硬件树与 ACPI 子键", probeRegistryHardware(snap))

	// 11. 虚拟化驱动与服务残留
	r.AddSection("虚拟化驱动、服务与文件残留", probeVMArtifacts())

	// 12. 整机硬件交叉自洽性检查
	r.AddSection("整机硬件交叉自洽性体检（全局一致性）", EvaluateCoherence(snap))
}

// --- Section 1: 系统概览 ---

func probeSystemOverview(snap *CoherenceSnapshot) []Finding {
	cat := "系统概览"
	var out []Finding

	var mem memoryStatusEx
	mem.Length = uint32(unsafe.Sizeof(mem))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&mem))); r != 0 {
		totalMiB := mem.TotalPhys / (1024 * 1024)
		availMiB := mem.AvailPhys / (1024 * 1024)
		totalGiB := float64(mem.TotalPhys) / (1024 * 1024 * 1024)
		snap.TotalPhysMiB = totalMiB
		st := StatusInfo
		detail := ""
		if totalGiB < 3.5 {
			st = StatusWarn
			detail = "物理内存小于 4 GiB，常被环境检测视为测试沙盒"
		}
		out = append(out, Finding{
			Category: cat,
			Check:    "系统物理内存",
			Status:   st,
			Value:    fmt.Sprintf("总计 %.2f GiB（%d MiB），当前可用 %d MiB（占用 %d%%）", totalGiB, totalMiB, availMiB, mem.MemoryLoad),
			Detail:   detail,
		})
	}

	cx, _, _ := procGetSystemMetrics.Call(0)
	cy, _, _ := procGetSystemMetrics.Call(1)
	mons, _, _ := procGetSystemMetrics.Call(80)
	out = append(out, Finding{
		Category: cat,
		Check:    "显示器分辨率",
		Status:   StatusInfo,
		Value:    fmt.Sprintf("%dx%d（共 %d 台显示器）", cx, cy, mons),
	})

	host, _ := os.Hostname()
	out = append(out, Finding{
		Category: cat,
		Check:    "计算机名",
		Status:   StatusInfo,
		Value:    host,
	})

	if tickMs, _, _ := procGetTickCount64.Call(); tickMs > 0 {
		secs := uint64(tickMs) / 1000
		mins := secs / 60
		hrs := mins / 60
		out = append(out, Finding{
			Category: cat,
			Check:    "系统已开机时长",
			Status:   StatusInfo,
			Value:    fmt.Sprintf("%d 小时 %d 分 %d 秒", hrs, mins%60, secs%60),
		})
	}

	if swdDevs, err := enumSetupDevices("SWD"); err == nil {
		var names []string
		for _, d := range swdDevs {
			if strings.EqualFold(d.Class, "AudioEndpoint") {
				names = append(names, d.Name())
			}
		}
		if len(names) == 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "音频/多媒体设备",
				Status:   StatusWarn,
				Value:    "未枚举到音频输出/输入端点（无声卡常出现在无头虚拟机）",
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "音频/多媒体设备",
				Status:   StatusInfo,
				Value:    fmt.Sprintf("共 %d 个：%s", len(names), strings.Join(names, " | ")),
			})
		}
	}

	return out
}

// --- Section 3: SMBIOS ---

func probeSMBIOS(snap *CoherenceSnapshot) []Finding {
	const sigRSMB = 0x52534D42 // 'RSMB'
	raw, err := getFirmwareTable(sigRSMB, 0)
	if err != nil {
		return []Finding{{
			Category: "SMBIOS 固件表",
			Check:    "读取 RSMB 表",
			Status:   StatusWarn,
			Value:    "读取失败: " + err.Error(),
		}}
	}
	info, err := ParseRawSMBIOS(raw)
	if err != nil {
		return []Finding{{
			Category: "SMBIOS 固件表",
			Check:    "解析 RSMB 表",
			Status:   StatusWarn,
			Value:    err.Error(),
		}}
	}
	snap.SMBIOS = info
	return EvaluateSMBIOS(info)
}

// --- Section 4: ACPI ---

func probeACPI(snap *CoherenceSnapshot) []Finding {
	const sigACPI = 0x41435049 // 'ACPI'
	var blobs []ACPITableBlob
	seenBlob := make(map[string]bool)

	sz, _, _ := procEnumSystemFirmwareTables.Call(sigACPI, 0, 0)
	if sz >= 4 {
		buf := make([]byte, sz)
		ret, _, _ := procEnumSystemFirmwareTables.Call(sigACPI, uintptr(unsafe.Pointer(&buf[0])), sz)
		for i := 0; i+4 <= int(ret); i += 4 {
			id := binary.LittleEndian.Uint32(buf[i : i+4])
			sig := CleanPrintable(buf[i : i+4])
			data, err := getFirmwareTable(sigACPI, id)
			if err != nil || len(data) < 36 {
				continue
			}
			key := fmt.Sprintf("%s:%d:%x", sig, len(data), data[:36])
			if !seenBlob[key] {
				seenBlob[key] = true
				blobs = append(blobs, ACPITableBlob{Sig: sig, Data: data})
			}
		}
	}

	for _, tbl := range []string{"SSDT", "DSDT"} {
		for _, data := range readRegistryACPITables(tbl) {
			if len(data) < 36 {
				continue
			}
			sig := CleanPrintable(data[0:4])
			key := fmt.Sprintf("%s:%d:%x", sig, len(data), data[:36])
			if !seenBlob[key] {
				seenBlob[key] = true
				blobs = append(blobs, ACPITableBlob{Sig: sig, Data: data})
			}
		}
	}

	for _, tb := range blobs {
		if hdr, err := ParseACPIHeader(tb.Data); err == nil {
			snap.ACPIHeaders = append(snap.ACPIHeaders, hdr)
			if hdr.Signature == "DSDT" || hdr.Signature == "SSDT" {
				if strings.Contains(string(tb.Data), "PNP0C0A") || containsBytes(tb.Data, []byte{0x41, 0xD0, 0x0C, 0x0A}) {
					snap.HasACPIBatt = true
				}
			}
		}
	}

	return EvaluateACPIData(blobs)
}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 || len(haystack) < len(needle) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func readRegistryACPITables(tableName string) [][]byte {
	var out [][]byte
	base := `HARDWARE\ACPI\` + tableName
	walkRegBinaries(hkeyLocalMachine, base, 0, &out)
	return out
}

func walkRegBinaries(root syscall.Handle, path string, depth int, out *[][]byte) {
	if depth > 5 {
		return
	}
	subkeys, err := regEnumSubkeys(root, path)
	if err != nil {
		return
	}
	if data, ok := regReadBinary(root, path, "00000000"); ok && len(data) >= 36 {
		*out = append(*out, data)
	}
	for _, sk := range subkeys {
		walkRegBinaries(root, path+`\`+sk, depth+1, out)
	}
}

func getFirmwareTable(provider, tableID uint32) ([]byte, error) {
	sz, _, err := procGetSystemFirmwareTable.Call(uintptr(provider), uintptr(tableID), 0, 0)
	if sz == 0 {
		return nil, fmt.Errorf("GetSystemFirmwareTable size=0 (%v)", err)
	}
	buf := make([]byte, sz)
	ret, _, err := procGetSystemFirmwareTable.Call(
		uintptr(provider),
		uintptr(tableID),
		uintptr(unsafe.Pointer(&buf[0])),
		sz,
	)
	if ret == 0 {
		return nil, fmt.Errorf("GetSystemFirmwareTable 读取失败 (%v)", err)
	}
	return buf[:ret], nil
}

// --- Section 5 & 8: PCI, GPU, USB ---

type winDevice struct {
	Desc     string
	Friendly string
	Class    string
	Mfg      string
	Service  string
	HWIDs    []string
}

func (d winDevice) Name() string {
	if d.Friendly != "" {
		return d.Friendly
	}
	if d.Desc != "" {
		return d.Desc
	}
	if len(d.HWIDs) > 0 {
		return d.HWIDs[0]
	}
	return "（未知设备）"
}

func enumSetupDevices(enumerator string) ([]winDevice, error) {
	var enumPtr uintptr
	if enumerator != "" {
		u, err := syscall.UTF16PtrFromString(enumerator)
		if err != nil {
			return nil, err
		}
		enumPtr = uintptr(unsafe.Pointer(u))
	}
	h, _, err := procSetupDiGetClassDevsW.Call(0, enumPtr, 0, digcfPresent|digcfAllClasses)
	if h == 0 || h == ^uintptr(0) {
		return nil, fmt.Errorf("SetupDiGetClassDevsW(%s): %v", enumerator, err)
	}
	defer procSetupDiDestroyDeviceInfoList.Call(h)

	var devs []winDevice
	for idx := uint32(0); ; idx++ {
		var did spDevinfoData
		did.cbSize = uint32(unsafe.Sizeof(did))
		ok, _, _ := procSetupDiEnumDeviceInfo.Call(h, uintptr(idx), uintptr(unsafe.Pointer(&did)))
		if ok == 0 {
			break
		}
		d := winDevice{
			Desc:     getDevPropString(h, &did, spdrpDeviceDesc),
			Friendly: getDevPropString(h, &did, spdrpFriendlyName),
			Class:    getDevPropString(h, &did, spdrpClass),
			Mfg:      getDevPropString(h, &did, spdrpMfg),
			Service:  getDevPropString(h, &did, spdrpService),
			HWIDs:    getDevPropMultiString(h, &did, spdrpHardwareID),
		}
		devs = append(devs, d)
	}
	return devs, nil
}

func getDevPropRaw(h uintptr, did *spDevinfoData, prop uint32) ([]byte, uint32) {
	var regType uint32
	var req uint32
	procSetupDiGetDeviceRegistryProperty.Call(
		h, uintptr(unsafe.Pointer(did)), uintptr(prop),
		uintptr(unsafe.Pointer(&regType)), 0, 0, uintptr(unsafe.Pointer(&req)),
	)
	if req == 0 {
		return nil, 0
	}
	buf := make([]byte, req)
	ok, _, _ := procSetupDiGetDeviceRegistryProperty.Call(
		h, uintptr(unsafe.Pointer(did)), uintptr(prop),
		uintptr(unsafe.Pointer(&regType)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(req), uintptr(unsafe.Pointer(&req)),
	)
	if ok == 0 {
		return nil, 0
	}
	return buf, regType
}

func getDevPropString(h uintptr, did *spDevinfoData, prop uint32) string {
	buf, _ := getDevPropRaw(h, did, prop)
	if len(buf) < 2 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(bytesToUTF16(buf)))
}

func getDevPropMultiString(h uintptr, did *spDevinfoData, prop uint32) []string {
	buf, _ := getDevPropRaw(h, did, prop)
	if len(buf) < 2 {
		return nil
	}
	return parseUTF16MultiSZ(bytesToUTF16(buf))
}

func probeDevices(snap *CoherenceSnapshot) (pciFindings, gpuFindings, usbFindings []Finding) {
	pciDevs, err := enumSetupDevices("PCI")
	if err != nil {
		pciFindings = append(pciFindings, Finding{Category: "PCI 总线", Check: "枚举 PCI 设备", Status: StatusWarn, Value: err.Error()})
	} else {
		var badVendors []string
		var badSubVendors []string
		var badNames []string
		var allLines []string
		var keyControllers []string

		for _, d := range pciDevs {
			ids, hasIDs := ParsePCIHardwareIDs(d.HWIDs)
			idStr := "-"
			if hasIDs {
				if ids.SubVendor != "" {
					idStr = fmt.Sprintf("%s:%s (子ID %s:%s)", ids.Vendor, ids.Device, ids.SubVendor, ids.SubDevice)
					snap.PCISubVendors[ids.SubVendor]++
				} else {
					idStr = fmt.Sprintf("%s:%s", ids.Vendor, ids.Device)
				}
			}
			line := fmt.Sprintf("[%-14s] %-28s %s (厂商=%s, 驱动=%s)", d.Class, idStr, d.Name(), d.Mfg, d.Service)
			allLines = append(allLines, line)

			if hasIDs {
				if vname, ok := virtualPCIVendors[ids.Vendor]; ok {
					badVendors = append(badVendors, fmt.Sprintf("%s -> 虚拟厂商 %s（%s）", line, ids.Vendor, vname))
				}
				if ids.SubVendor != "" {
					if vname, ok := virtualPCIVendors[ids.SubVendor]; ok {
						badSubVendors = append(badSubVendors, fmt.Sprintf("%s -> 虚拟 SubVendor %s（%s）", line, ids.SubVendor, vname))
					}
				}
			}
			if hits := FindVirtualMarkers(d.Name() + " " + d.Mfg); len(hits) > 0 {
				badNames = append(badNames, fmt.Sprintf("%s -> 命中[%s]", line, strings.Join(hits, ",")))
			}

			if strings.EqualFold(d.Class, "Display") {
				st := StatusPass
				isVirt := false
				detail := fmt.Sprintf("PCI=%s  厂商=%s  驱动=%s", idStr, d.Mfg, d.Service)
				if hasIDs {
					if vname, ok := virtualPCIVendors[ids.Vendor]; ok {
						st = StatusFail
						isVirt = true
						detail += fmt.Sprintf("\n检测到虚拟显卡厂商 %s（%s）", ids.Vendor, vname)
					}
				}
				if hits := FindVirtualMarkers(d.Name() + " " + d.Mfg); len(hits) > 0 {
					st = StatusFail
					isVirt = true
					detail += "\n命中虚拟化关键字: " + strings.Join(hits, ", ")
				}
				if strings.Contains(strings.ToLower(d.Name()), "basic display") {
					isVirt = true
				}
				snap.GPUs = append(snap.GPUs, GPUFact{
					Name:      d.Name(),
					Vendor:    ids.Vendor,
					SubVendor: ids.SubVendor,
					IsVirtual: isVirt,
				})
				gpuFindings = append(gpuFindings, Finding{
					Category: "显卡 GPU",
					Check:    "显示适配器",
					Status:   st,
					Value:    d.Name(),
					Detail:   detail,
				})
			}

			switch strings.ToLower(d.Class) {
			case "scsiadapter", "hdc", "net", "usb":
				keyControllers = append(keyControllers, line)
			}
		}

		pciFindings = append(pciFindings, Finding{
			Category: "PCI 总线",
			Check:    "PCI 设备统计与核心控制器",
			Status:   StatusInfo,
			Value:    fmt.Sprintf("共枚举到 %d 个 PCI / PCIe 设备", len(pciDevs)),
			Detail:   strings.Join(keyControllers, "\n"),
		})

		if len(badVendors) > 0 {
			pciFindings = append(pciFindings, Finding{
				Category: "PCI 总线",
				Check:    "虚拟 PCI Vendor ID 检查",
				Status:   StatusFail,
				Value:    fmt.Sprintf("发现 %d 个设备使用虚拟厂商 ID（1AF4/1B36/1234/...）", len(badVendors)),
				Detail:   strings.Join(badVendors, "\n"),
			})
		} else {
			pciFindings = append(pciFindings, Finding{
				Category: "PCI 总线",
				Check:    "虚拟 PCI Vendor ID 检查",
				Status:   StatusPass,
				Value:    "无虚拟厂商 ID（未见 1AF4 / 1B36 / 1234 / 15AD / 80EE）",
			})
		}

		if len(badSubVendors) > 0 {
			pciFindings = append(pciFindings, Finding{
				Category: "PCI 总线",
				Check:    "虚拟 PCI SubVendor ID 检查",
				Status:   StatusFail,
				Value:    fmt.Sprintf("发现 %d 个设备残留虚拟 SubVendor（如 0x1AF4）", len(badSubVendors)),
				Detail:   strings.Join(badSubVendors, "\n"),
			})
		} else {
			pciFindings = append(pciFindings, Finding{
				Category: "PCI 总线",
				Check:    "虚拟 PCI SubVendor ID 检查",
				Status:   StatusPass,
				Value:    "全部干净（无 0x1AF4 等虚拟子厂商残留）",
			})
		}

		if len(badNames) > 0 {
			pciFindings = append(pciFindings, Finding{
				Category: "PCI 总线",
				Check:    "PCI 设备名称扫描",
				Status:   StatusFail,
				Value:    fmt.Sprintf("发现 %d 个设备名称/厂商含虚拟化字样", len(badNames)),
				Detail:   strings.Join(badNames, "\n"),
			})
		} else {
			pciFindings = append(pciFindings, Finding{
				Category: "PCI 总线",
				Check:    "PCI 设备名称扫描",
				Status:   StatusPass,
				Value:    "所有 PCI 设备名称与厂商字段干净",
			})
		}

		pciFindings = append(pciFindings, Finding{
			Category: "PCI 总线",
			Check:    "全部 PCI 设备明细",
			Status:   StatusInfo,
			Value:    fmt.Sprintf("共 %d 项", len(allLines)),
			Detail:   strings.Join(allLines, "\n"),
		})
	}

	if len(gpuFindings) == 0 {
		gpuFindings = append(gpuFindings, Finding{
			Category: "显卡 GPU",
			Check:    "显示适配器",
			Status:   StatusWarn,
			Value:    "未枚举到 PCI 显卡设备（请检查显卡驱动或基本显示适配器）",
		})
	}

	// USB 设备
	usbDevs, err := enumSetupDevices("USB")
	if err != nil {
		usbFindings = append(usbFindings, Finding{Category: "USB 设备", Check: "枚举 USB", Status: StatusWarn, Value: err.Error()})
	} else {
		var lines []string
		var badUSB []string
		for _, d := range usbDevs {
			hwid := ""
			if len(d.HWIDs) > 0 {
				hwid = d.HWIDs[0]
			}
			line := fmt.Sprintf("%-36s  %s (厂商=%s)", hwid, d.Name(), d.Mfg)
			lines = append(lines, line)
			upperID := strings.ToUpper(hwid)
			if strings.Contains(upperID, "VID_0627") || strings.Contains(upperID, "VID_0409&PID_55AA") {
				badUSB = append(badUSB, line+" -> QEMU 虚拟 USB 设备 ID")
			} else if hits := FindVirtualMarkers(d.Name() + " " + d.Mfg); len(hits) > 0 {
				badUSB = append(badUSB, fmt.Sprintf("%s -> 命中[%s]", line, strings.Join(hits, ",")))
			}
		}
		if len(badUSB) > 0 {
			usbFindings = append(usbFindings, Finding{
				Category: "USB 设备",
				Check:    "虚拟 USB 设备检查",
				Status:   StatusFail,
				Value:    fmt.Sprintf("发现 %d 个虚拟 USB 设备（如 QEMU Tablet / Hub）", len(badUSB)),
				Detail:   strings.Join(badUSB, "\n"),
			})
		} else {
			usbFindings = append(usbFindings, Finding{
				Category: "USB 设备",
				Check:    "虚拟 USB 设备检查",
				Status:   StatusPass,
				Value:    "无 QEMU 虚拟 USB 设备（无 VID_0627 等残留）",
			})
		}
		usbFindings = append(usbFindings, Finding{
			Category: "USB 设备",
			Check:    "当前已接入 USB 清单",
			Status:   StatusInfo,
			Value:    fmt.Sprintf("共 %d 项", len(lines)),
			Detail:   strings.Join(lines, "\n"),
		})
	}

	return pciFindings, gpuFindings, usbFindings
}

// --- Section 6: 存储与硬盘 ---

type physicalDiskInfo struct {
	Drive   string
	BusType string
	Vendor  string
	Product string
	Rev     string
	Serial  string
}

func queryPhysicalDrive(idx int) (physicalDiskInfo, bool) {
	path := fmt.Sprintf(`\\.\PhysicalDrive%d`, idx)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return physicalDiskInfo{}, false
	}
	h, err := syscall.CreateFile(
		p,
		0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil,
		syscall.OPEN_EXISTING,
		0,
		0,
	)
	if err != nil || h == syscall.InvalidHandle {
		return physicalDiskInfo{}, false
	}
	defer syscall.CloseHandle(h)

	var query [3]uint32
	buf := make([]byte, 4096)
	var ret uint32
	err = syscall.DeviceIoControl(
		h,
		ioctlStorageQueryProperty,
		(*byte)(unsafe.Pointer(&query[0])),
		uint32(unsafe.Sizeof(query)),
		&buf[0],
		uint32(len(buf)),
		&ret,
		nil,
	)
	if err != nil || ret < 36 {
		return physicalDiskInfo{}, false
	}

	cstr := func(off uint32) string {
		if off == 0 || int(off) >= int(ret) {
			return ""
		}
		end := int(off)
		for end < int(ret) && buf[end] != 0 {
			end++
		}
		return CleanPrintable(buf[off:end])
	}

	vendorOff := binary.LittleEndian.Uint32(buf[12:16])
	productOff := binary.LittleEndian.Uint32(buf[16:20])
	revOff := binary.LittleEndian.Uint32(buf[20:24])
	serialOff := binary.LittleEndian.Uint32(buf[24:28])
	busByte := buf[28]

	return physicalDiskInfo{
		Drive:   fmt.Sprintf("物理磁盘 %d (PhysicalDrive%d)", idx, idx),
		BusType: storageBusName(busByte),
		Vendor:  cstr(vendorOff),
		Product: cstr(productOff),
		Rev:     cstr(revOff),
		Serial:  cstr(serialOff),
	}, true
}

func storageBusName(b byte) string {
	switch b {
	case 0x01:
		return "SCSI"
	case 0x03:
		return "ATA"
	case 0x07:
		return "USB"
	case 0x0A:
		return "SAS"
	case 0x0B:
		return "SATA"
	case 0x0F:
		return "虚拟文件磁盘"
	case 0x10:
		return "存储空间虚拟盘"
	case 0x11:
		return "NVMe"
	default:
		return fmt.Sprintf("总线(0x%02X)", b)
	}
}

func probeStorage() []Finding {
	cat := "存储硬盘"
	var out []Finding

	foundDisks := 0
	for i := 0; i < 16; i++ {
		d, ok := queryPhysicalDrive(i)
		if !ok {
			continue
		}
		foundDisks++
		val := fmt.Sprintf("[%s] 厂商=%q  型号=%q  固件=%q  序列号=%q", d.BusType, d.Vendor, d.Product, d.Rev, d.Serial)
		f := checkStringField(cat, d.Drive, val)
		if f.Status == StatusPass && d.Serial == "" {
			f.Status = StatusWarn
			f.Detail = "未读到硬盘序列号（为空）"
		}
		out = append(out, f)
	}
	if foundDisks == 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "物理磁盘 IOCTL 查询",
			Status:   StatusInfo,
			Value:    "未通过 PhysicalDrive0..15 读到磁盘属性",
		})
	}

	var scsiEntries []string
	var badScsi []string
	ports, _ := regEnumSubkeys(hkeyLocalMachine, `HARDWARE\DEVICEMAP\Scsi`)
	for _, port := range ports {
		pPath := `HARDWARE\DEVICEMAP\Scsi\` + port
		buses, _ := regEnumSubkeys(hkeyLocalMachine, pPath)
		for _, bus := range buses {
			bPath := pPath + `\` + bus
			targets, _ := regEnumSubkeys(hkeyLocalMachine, bPath)
			for _, tgt := range targets {
				tPath := bPath + `\` + tgt
				luns, _ := regEnumSubkeys(hkeyLocalMachine, tPath)
				for _, lun := range luns {
					lPath := tPath + `\` + lun
					ident, _ := regReadString(hkeyLocalMachine, lPath, "Identifier")
					typ, _ := regReadString(hkeyLocalMachine, lPath, "Type")
					ser, _ := regReadString(hkeyLocalMachine, lPath, "SerialNumber")
					if ident == "" && typ == "" {
						continue
					}
					line := fmt.Sprintf("%s/%s: 类型=%q  标识=%q  序列号=%q", port, tgt, typ, ident, ser)
					scsiEntries = append(scsiEntries, line)
					if hits := FindVirtualMarkers(ident + " " + ser); len(hits) > 0 {
						badScsi = append(badScsi, fmt.Sprintf("%s -> 命中[%s]", line, strings.Join(hits, ",")))
					}
				}
			}
		}
	}
	if len(badScsi) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "注册表 DEVICEMAP\\Scsi",
			Status:   StatusFail,
			Value:    fmt.Sprintf("发现 %d 条虚拟磁盘标识", len(badScsi)),
			Detail:   strings.Join(badScsi, "\n"),
		})
	} else if len(scsiEntries) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "注册表 DEVICEMAP\\Scsi",
			Status:   StatusPass,
			Value:    fmt.Sprintf("共 %d 条记录，全部干净", len(scsiEntries)),
			Detail:   strings.Join(scsiEntries, "\n"),
		})
	}

	return out
}

// --- Section 7: 网卡与 MAC ---

func probeNetwork(snap *CoherenceSnapshot) []Finding {
	cat := "网卡与MAC"
	var out []Finding

	ifaces, err := net.Interfaces()
	if err != nil {
		return []Finding{{Category: cat, Check: "网卡枚举", Status: StatusWarn, Value: err.Error()}}
	}

	count := 0
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || len(iface.HardwareAddr) < 6 {
			continue
		}
		count++
		mac := strings.ToUpper(iface.HardwareAddr.String())
		oui := mac[:8]
		localBit := (iface.HardwareAddr[0] & 0x02) != 0
		snap.NICMACs = append(snap.NICMACs, NICFact{Name: iface.Name, MAC: mac, LocalBit: localBit})

		st := StatusPass
		var reasons []string
		if vname, ok := virtualMACOUIs[oui]; ok {
			st = StatusFail
			reasons = append(reasons, fmt.Sprintf("命中已知虚拟化 OUI 前缀 %s（%s）", oui, vname))
		}
		if localBit {
			if st == StatusPass {
				st = StatusWarn
			}
			reasons = append(reasons, "MAC 首字节本地管理位（0x02）为 1 —— 常见于自动生成的虚拟 MAC")
		}
		if hits := FindVirtualMarkers(iface.Name); len(hits) > 0 {
			st = StatusFail
			reasons = append(reasons, "网卡名称命中虚拟化关键字: "+strings.Join(hits, ", "))
		}

		upStr := "未连接"
		if iface.Flags&net.FlagUp != 0 {
			upStr = "已启用"
		}
		localStr := "否(真实厂商OUI)"
		if localBit {
			localStr = "是(本地随机位)"
		}
		out = append(out, Finding{
			Category: cat,
			Check:    "网卡 " + iface.Name,
			Status:   st,
			Value:    fmt.Sprintf("MAC=%s（OUI=%s，本地位=%s，%s）", mac, oui, localStr, upStr),
			Detail:   strings.Join(reasons, "\n"),
		})
	}
	if count == 0 {
		out = append(out, Finding{Category: cat, Check: "网卡列表", Status: StatusInfo, Value: "未找到带 MAC 的非回环网卡"})
	}
	return out
}

// --- Section 9: UEFI 安全启动、TPM 2.0、VBS、电源与 ACPI PnP ---

func probeFirmwareSecurity(snap *CoherenceSnapshot) []Finding {
	cat := "固件安全与电源"
	var out []Finding

	var fwType uint32
	if r, _, _ := procGetFirmwareType.Call(uintptr(unsafe.Pointer(&fwType))); r != 0 {
		switch fwType {
		case 2:
			out = append(out, Finding{Category: cat, Check: "固件启动模式", Status: StatusPass, Value: "UEFI"})
		case 1:
			out = append(out, Finding{Category: cat, Check: "固件启动模式", Status: StatusWarn, Value: "传统 Legacy BIOS"})
		default:
			out = append(out, Finding{Category: cat, Check: "固件启动模式", Status: StatusInfo, Value: fmt.Sprintf("未知（%d）", fwType)})
		}
	}

	sbEnabled, sbOK := regReadDWORD(hkeyLocalMachine, `SYSTEM\CurrentControlSet\Control\SecureBoot\State`, "UEFISecureBootEnabled")
	setupMode, smOK := regReadDWORD(hkeyLocalMachine, `SYSTEM\CurrentControlSet\Control\SecureBoot\State`, "UEFISecureBootSetupMode")
	if sbOK {
		snap.SecureBootRead = true
		snap.SecureBootOn = (sbEnabled == 1)
		if sbEnabled == 1 {
			val := "已开启（UEFISecureBootEnabled=1）"
			if smOK {
				val += fmt.Sprintf("，SetupMode=%d", setupMode)
			}
			out = append(out, Finding{Category: cat, Check: "UEFI 安全启动", Status: StatusPass, Value: val})
		} else {
			val := "未开启（UEFISecureBootEnabled=0）"
			if smOK {
				val += fmt.Sprintf("，SetupMode=%d", setupMode)
			}
			out = append(out, Finding{
				Category: cat,
				Check:    "UEFI 安全启动",
				Status:   StatusWarn,
				Value:    val,
				Detail:   "安全启动未启用或处于无密钥 Setup Mode",
			})
		}
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "UEFI 安全启动",
			Status:   StatusWarn,
			Value:    "注册表无 SecureBoot\\State 项",
		})
	}

	if v, ok := readUEFIVarByte("SecureBoot"); ok {
		sm, smRead := readUEFIVarByte("SetupMode")
		val := fmt.Sprintf("SecureBoot=%d", v)
		if smRead {
			val += fmt.Sprintf("，SetupMode=%d", sm)
		}
		out = append(out, Finding{Category: cat, Check: "UEFI NVRAM 原始变量", Status: StatusInfo, Value: val})
	}

	var tpm tpmDeviceInfo
	if procTbsiGetDeviceInfo.Find() == nil {
		res, _, _ := procTbsiGetDeviceInfo.Call(unsafe.Sizeof(tpm), uintptr(unsafe.Pointer(&tpm)))
		if res == 0 {
			snap.TPMVersion = tpm.TpmVersion
			verStr := fmt.Sprintf("TPM %d.0（接口类型=%d，实现版本=0x%X）",
				tpm.TpmVersion, tpm.TpmInterfaceType, tpm.TpmImpRevision)
			if tpm.TpmVersion == 2 {
				out = append(out, Finding{Category: cat, Check: "TPM 安全芯片（TBS）", Status: StatusPass, Value: verStr})
			} else {
				out = append(out, Finding{Category: cat, Check: "TPM 安全芯片（TBS）", Status: StatusWarn, Value: verStr})
			}
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "TPM 安全芯片（TBS）",
				Status:   StatusWarn,
				Value:    fmt.Sprintf("不可用（Tbsi_GetDeviceInfo=0x%X）", res),
			})
		}
	}

	tpmSpec, _ := regReadString(hkeyLocalMachine, `SYSTEM\CurrentControlSet\Services\TPM\WMI`, "SpecVersion")
	tpmMfrID, tpmMfrOK := regReadDWORD(hkeyLocalMachine, `SYSTEM\CurrentControlSet\Services\TPM\WMI`, "ManufacturerId")
	if tpmSpec != "" || tpmMfrOK {
		mfrASCII := ""
		if tpmMfrOK {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], tpmMfrID)
			mfrASCII = CleanPrintable(b[:])
		}
		val := fmt.Sprintf("规范=%q  厂商ID=0x%08X（%q）", tpmSpec, tpmMfrID, mfrASCII)
		st := StatusInfo
		detail := ""
		if strings.EqualFold(mfrASCII, "IBM ") || strings.EqualFold(mfrASCII, "IBM") || strings.EqualFold(mfrASCII, "SW  ") {
			st = StatusWarn
			detail = "TPM 厂商标识为软件模拟实现（IBM / swtpm），属于非物理 TPM 芯片的客观差异"
		}
		out = append(out, Finding{Category: cat, Check: "TPM 厂商元数据", Status: st, Value: val, Detail: detail})
	}

	vbs, vbsOK := regReadDWORD(hkeyLocalMachine, `SYSTEM\CurrentControlSet\Control\DeviceGuard`, "EnableVirtualizationBasedSecurity")
	hvci, hvciOK := regReadDWORD(hkeyLocalMachine, `SYSTEM\CurrentControlSet\Control\DeviceGuard\Scenarios\HypervisorEnforcedCodeIntegrity`, "Enabled")
	onOff := func(ok bool, v uint32) string {
		if ok && v == 1 {
			return "开启"
		}
		return "关闭"
	}
	out = append(out, Finding{
		Category: cat,
		Check:    "VBS / 内核隔离（HVCI）",
		Status:   StatusInfo,
		Value:    fmt.Sprintf("VBS=%s，内存完整性(HVCI)=%s", onOff(vbsOK, vbs), onOff(hvciOK, hvci)),
	})

	var sps systemPowerStatus
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&sps))); r != 0 {
		hasBatt := (sps.BatteryFlag&128) == 0 && sps.BatteryFlag != 255
		snap.BatteryKnown = true
		snap.HasWinBattery = hasBatt
		acStr := map[byte]string{0: "电池供电", 1: "已接通电源", 255: "未知"}[sps.ACLineStatus]
		battStr := "无电池"
		if hasBatt {
			battStr = fmt.Sprintf("有电池（电量 %d%%）", sps.BatteryLifePercent)
		}
		var chassisCode uint8
		if snap.SMBIOS != nil {
			chassisCode = snap.SMBIOS.Chassis.TypeCode
		}
		isLaptop := chassisCode == 0x08 || chassisCode == 0x09 || chassisCode == 0x0A || chassisCode == 0x0E || chassisCode == 0x1F
		st := StatusPass
		detail := ""
		if isLaptop && !hasBatt {
			st = StatusWarn
			detail = fmt.Sprintf("SMBIOS 机箱类型为笔记本（%s），但 Windows 未检测到系统电池", chassisTypeName(chassisCode))
		}
		out = append(out, Finding{
			Category: cat,
			Check:    "系统电源与电池状态",
			Status:   st,
			Value:    fmt.Sprintf("外接电源=%s，电池=%s", acStr, battStr),
			Detail:   detail,
		})
	}

	if acpiDevs, err := enumSetupDevices("ACPI"); err == nil {
		var badACPI []string
		var notable []string
		for _, d := range acpiDevs {
			joinedIDs := strings.ToUpper(strings.Join(d.HWIDs, " "))
			if strings.Contains(joinedIDs, "QEMU0002") || strings.Contains(joinedIDs, "VMBUS") || strings.Contains(joinedIDs, "VMBATT") {
				badACPI = append(badACPI, fmt.Sprintf("%s (%s)", d.Name(), strings.Join(d.HWIDs, ", ")))
			} else if hits := FindVirtualMarkers(d.Name() + " " + d.Mfg); len(hits) > 0 {
				badACPI = append(badACPI, fmt.Sprintf("%s -> 命中[%s]", d.Name(), strings.Join(hits, ",")))
			}
			if strings.Contains(joinedIDs, "PNP0C0A") || strings.Contains(joinedIDs, "ACPI0003") || strings.Contains(joinedIDs, "MSFT0101") {
				firstID := ""
				if len(d.HWIDs) > 0 {
					firstID = d.HWIDs[0]
				}
				notable = append(notable, fmt.Sprintf("%s（%s，驱动=%s）", d.Name(), firstID, d.Service))
			}
		}
		if len(badACPI) > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "ACPI PnP 设备扫描",
				Status:   StatusFail,
				Value:    fmt.Sprintf("发现 %d 个虚拟 ACPI 设备", len(badACPI)),
				Detail:   strings.Join(badACPI, "\n"),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "ACPI PnP 设备扫描",
				Status:   StatusPass,
				Value:    fmt.Sprintf("已扫描 %d 个 ACPI 设备，无 QEMU0002 / VMBUS / VMBATT", len(acpiDevs)),
				Detail:   strings.Join(notable, "\n"),
			})
		}
	}

	return out
}

func readUEFIVarByte(name string) (byte, bool) {
	const efiGlobalGUID = "{8be4df61-93ca-11d2-aa0d-00e098032b8c}"
	nPtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	gPtr, err := syscall.UTF16PtrFromString(efiGlobalGUID)
	if err != nil {
		return 0, false
	}
	var val [4]byte
	ret, _, _ := procGetFirmwareEnvironmentVariableW.Call(
		uintptr(unsafe.Pointer(nPtr)),
		uintptr(unsafe.Pointer(gPtr)),
		uintptr(unsafe.Pointer(&val[0])),
		uintptr(len(val)),
	)
	if ret == 0 {
		return 0, false
	}
	return val[0], true
}

// --- Section 10: Windows 注册表硬件树 ---

func probeRegistryHardware(snap *CoherenceSnapshot) []Finding {
	cat := "注册表硬件树"
	var out []Finding

	if bv, ok := regReadString(hkeyLocalMachine, `HARDWARE\DESCRIPTION\System\BIOS`, "BIOSVersion"); ok {
		snap.RegBIOSVersion = bv
	}

	type regTarget struct {
		label string
		path  string
		vals  []string
	}
	targets := []regTarget{
		{
			label: "System\\BIOS",
			path:  `HARDWARE\DESCRIPTION\System\BIOS`,
			vals:  []string{"BIOSVendor", "BIOSVersion", "BIOSReleaseDate", "SystemManufacturer", "SystemProductName", "SystemVersion", "BaseBoardManufacturer", "BaseBoardProduct"},
		},
		{
			label: "System 根节点",
			path:  `HARDWARE\DESCRIPTION\System`,
			vals:  []string{"SystemBiosVersion", "VideoBiosVersion", "SystemBiosDate", "Identifier"},
		},
		{
			label: "处理器键 CentralProcessor\\0",
			path:  `HARDWARE\DESCRIPTION\System\CentralProcessor\0`,
			vals:  []string{"ProcessorNameString", "VendorIdentifier", "Identifier"},
		},
		{
			label: "Control\\SystemInformation",
			path:  `SYSTEM\CurrentControlSet\Control\SystemInformation`,
			vals:  []string{"SystemManufacturer", "SystemProductName", "BIOSVersion", "BIOSReleaseDate"},
		},
	}

	for _, t := range targets {
		var parts []string
		for _, vname := range t.vals {
			if val, ok := regReadAnyString(hkeyLocalMachine, t.path, vname); ok && val != "" {
				parts = append(parts, fmt.Sprintf("%s=%q", vname, val))
			}
		}
		if len(parts) == 0 {
			continue
		}
		joined := strings.Join(parts, "  ")
		out = append(out, checkStringField(cat, t.label, joined))
	}

	var acpiKeyPaths []string
	var badAcpiKeys []string
	for _, tbl := range []string{"DSDT", "FADT", "RSDT", "SSDT"} {
		base := `HARDWARE\ACPI\` + tbl
		oems, err := regEnumSubkeys(hkeyLocalMachine, base)
		if err != nil {
			continue
		}
		for _, oem := range oems {
			tabs, _ := regEnumSubkeys(hkeyLocalMachine, base+`\`+oem)
			if len(tabs) == 0 {
				entry := tbl + `\` + oem
				acpiKeyPaths = append(acpiKeyPaths, entry)
				if hits := FindVirtualMarkers(entry); len(hits) > 0 {
					badAcpiKeys = append(badAcpiKeys, fmt.Sprintf("%s -> 命中[%s]", entry, strings.Join(hits, ",")))
				}
				continue
			}
			for _, tab := range tabs {
				entry := tbl + `\` + oem + `\` + tab
				acpiKeyPaths = append(acpiKeyPaths, entry)
				if hits := FindVirtualMarkers(entry); len(hits) > 0 {
					badAcpiKeys = append(badAcpiKeys, fmt.Sprintf("%s -> 命中[%s]", entry, strings.Join(hits, ",")))
				}
			}
		}
	}
	if len(badAcpiKeys) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "注册表 HARDWARE\\ACPI 子键",
			Status:   StatusFail,
			Value:    fmt.Sprintf("发现 %d 个虚拟 OEM 子键名", len(badAcpiKeys)),
			Detail:   strings.Join(badAcpiKeys, "\n"),
		})
	} else if len(acpiKeyPaths) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "注册表 HARDWARE\\ACPI 子键",
			Status:   StatusPass,
			Value:    strings.Join(acpiKeyPaths, ", "),
		})
	}

	return out
}

// --- Section 11: 虚拟化驱动与服务 ---

func probeVMArtifacts() []Finding {
	cat := "驱动与服务"
	var out []Finding

	vmServices := []struct {
		name string
		desc string
	}{
		{"viostor", "VirtIO 磁盘驱动"},
		{"vioscsi", "VirtIO SCSI 驱动"},
		{"netkvm", "VirtIO 网卡驱动"},
		{"balloon", "VirtIO 内存气球驱动"},
		{"vioserial", "VirtIO 串口驱动"},
		{"viorng", "VirtIO 随机数驱动"},
		{"vioinput", "VirtIO 输入驱动"},
		{"viogpudo", "VirtIO 显卡驱动"},
		{"qxldod", "QEMU QXL 显卡驱动"},
		{"qemuga", "QEMU Guest Agent"},
		{"QEMU-GA", "QEMU Guest Agent"},
		{"spice-agent", "SPICE 代理服务"},
		{"vdservice", "SPICE 剪贴板/显示服务"},
		{"VBoxGuest", "VirtualBox 增强工具"},
		{"VBoxMouse", "VirtualBox 鼠标驱动"},
		{"VBoxSF", "VirtualBox 共享目录"},
		{"VBoxVideo", "VirtualBox 显卡驱动"},
		{"vmtoolsd", "VMware Tools 服务"},
		{"VMTools", "VMware Tools 服务"},
		{"vmmouse", "VMware 鼠标驱动"},
		{"vmhgfs", "VMware 共享目录"},
		{"vm3dmp", "VMware 显卡驱动"},
		{"vmci", "VMware VMCI 驱动"},
	}

	var foundSvcs []string
	for _, s := range vmServices {
		keyPath := `SYSTEM\CurrentControlSet\Services\` + s.name
		if regKeyExists(hkeyLocalMachine, keyPath) {
			startType, _ := regReadDWORD(hkeyLocalMachine, keyPath, "Start")
			foundSvcs = append(foundSvcs, fmt.Sprintf("%s（%s，Start=%d）", s.name, s.desc, startType))
		}
	}

	if len(foundSvcs) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化客户机服务",
			Status:   StatusFail,
			Value:    fmt.Sprintf("检测到 %d 个虚拟化驱动/代理服务", len(foundSvcs)),
			Detail:   strings.Join(foundSvcs, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化客户机服务",
			Status:   StatusPass,
			Value:    "无残留（未发现 VirtIO / QEMU-GA / SPICE / VBox / VMware 服务）",
		})
	}

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	drvDir := filepath.Join(sysRoot, "System32", "drivers")
	vmDriverFiles := []string{
		"viostor.sys", "vioscsi.sys", "netkvm.sys", "balloon.sys", "vioser.sys",
		"viorng.sys", "vioinput.sys", "viogpudo.sys", "qxldod.sys",
		"VBoxMouse.sys", "VBoxGuest.sys", "VBoxSF.sys", "VBoxVideo.sys",
		"vmmouse.sys", "vmhgfs.sys", "vm3dmp.sys", "vmci.sys",
	}
	var foundFiles []string
	for _, fn := range vmDriverFiles {
		full := filepath.Join(drvDir, fn)
		if _, err := os.Stat(full); err == nil {
			foundFiles = append(foundFiles, full)
		}
	}
	if len(foundFiles) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化驱动文件（System32\\drivers）",
			Status:   StatusFail,
			Value:    fmt.Sprintf("检测到 %d 个虚拟化 .sys 驱动文件", len(foundFiles)),
			Detail:   strings.Join(foundFiles, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化驱动文件（System32\\drivers）",
			Status:   StatusPass,
			Value:    "干净（System32\\drivers 未发现虚拟化驱动文件）",
		})
	}

	// 虚拟化设备节点检查（只读存在性检测）
	vmDeviceNodes := []string{
		`\\.\VBoxGuest`,
		`\\.\VBoxMiniRdrDN`,
		`\\.\VBoxTrayIPC`,
		`\\.\HGFS`,
		`\\.\vmci`,
		`\\.\QEMUFWCF`,
	}
	var foundNodes []string
	for _, dev := range vmDeviceNodes {
		if winPathExists(dev) {
			foundNodes = append(foundNodes, dev)
		}
	}
	if len(foundNodes) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化设备句柄（\\\\.\\*）",
			Status:   StatusFail,
			Value:    fmt.Sprintf("发现 %d 个虚拟机设备节点", len(foundNodes)),
			Detail:   strings.Join(foundNodes, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化设备句柄（\\\\.\\*）",
			Status:   StatusPass,
			Value:    "干净（未检测到 VBox / VMware / QEMUFWCF 设备节点）",
		})
	}

	// 常见虚拟机增强工具安装目录
	vmDirs := []string{
		`C:\Program Files\Virtio-Win`,
		`C:\Program Files\Qemu-ga`,
		`C:\Program Files\SPICE Guest Tools`,
		`C:\Program Files\Oracle\VirtualBox Guest Additions`,
		`C:\Program Files\VMware\VMware Tools`,
	}
	var foundDirs []string
	for _, dir := range vmDirs {
		if _, err := os.Stat(dir); err == nil {
			foundDirs = append(foundDirs, dir)
		}
	}
	if len(foundDirs) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟机增强工具目录",
			Status:   StatusFail,
			Value:    fmt.Sprintf("发现 %d 个残留安装目录", len(foundDirs)),
			Detail:   strings.Join(foundDirs, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟机增强工具目录",
			Status:   StatusPass,
			Value:    "干净（Program Files 下无 Virtio-Win / Qemu-ga / SPICE / VBox / VMware 工具目录）",
		})
	}

	// 运行中的虚拟化代理进程扫描
	vmProcSet := map[string]string{
		"qemu-ga.exe":     "QEMU Guest Agent",
		"vdagent.exe":     "SPICE Agent",
		"vdservice.exe":   "SPICE Service",
		"vboxservice.exe": "VirtualBox Service",
		"vboxtray.exe":    "VirtualBox Tray",
		"vmtoolsd.exe":    "VMware Tools",
		"vmwaretray.exe":  "VMware Tray",
		"vmwareuser.exe":  "VMware User",
		"prl_tools.exe":   "Parallels Tools",
		"xenservice.exe":  "Xen Service",
	}
	var foundProcs []string
	for _, pname := range listProcessNames() {
		if desc, ok := vmProcSet[strings.ToLower(pname)]; ok {
			foundProcs = append(foundProcs, fmt.Sprintf("%s（%s）", pname, desc))
		}
	}
	if len(foundProcs) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "运行中的虚拟化代理进程",
			Status:   StatusFail,
			Value:    fmt.Sprintf("发现 %d 个虚拟化后台进程", len(foundProcs)),
			Detail:   strings.Join(foundProcs, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "运行中的虚拟化代理进程",
			Status:   StatusPass,
			Value:    "干净（未运行 qemu-ga / spice / VBox / VMware 进程）",
		})
	}

	return out
}

func winPathExists(path string) bool {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	h, err := syscall.CreateFile(
		p,
		0,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil,
		syscall.OPEN_EXISTING,
		0,
		0,
	)
	if err != nil || h == syscall.InvalidHandle {
		return false
	}
	syscall.CloseHandle(h)
	return true
}

type processEntry32W struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

func listProcessNames() []string {
	const th32csSnapProcess = 0x00000002
	h, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if h == 0 || h == ^uintptr(0) {
		return nil
	}
	defer syscall.CloseHandle(syscall.Handle(h))

	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	ok, _, _ := procProcess32FirstW.Call(h, uintptr(unsafe.Pointer(&entry)))
	if ok == 0 {
		return nil
	}
	var out []string
	for {
		name := syscall.UTF16ToString(entry.ExeFile[:])
		if name != "" {
			out = append(out, name)
		}
		ok, _, _ = procProcess32NextW.Call(h, uintptr(unsafe.Pointer(&entry)))
		if ok == 0 {
			break
		}
	}
	return out
}

// --- Windows Registry Helpers ---

func regOpen(root syscall.Handle, path string) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var h syscall.Handle
	r, _, _ := procRegOpenKeyExW.Call(
		uintptr(root),
		uintptr(unsafe.Pointer(p)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&h)),
	)
	if r != 0 {
		return 0, syscall.Errno(r)
	}
	return h, nil
}

func regKeyExists(root syscall.Handle, path string) bool {
	h, err := regOpen(root, path)
	if err != nil {
		return false
	}
	procRegCloseKey.Call(uintptr(h))
	return true
}

func regQueryRaw(root syscall.Handle, path, name string) ([]byte, uint32, bool) {
	h, err := regOpen(root, path)
	if err != nil {
		return nil, 0, false
	}
	defer procRegCloseKey.Call(uintptr(h))

	vPtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, 0, false
	}
	var typ uint32
	var sz uint32
	r, _, _ := procRegQueryValueExW.Call(
		uintptr(h), uintptr(unsafe.Pointer(vPtr)), 0,
		uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&sz)),
	)
	if r != 0 || sz == 0 {
		return nil, 0, false
	}
	buf := make([]byte, sz)
	r, _, _ = procRegQueryValueExW.Call(
		uintptr(h), uintptr(unsafe.Pointer(vPtr)), 0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)),
	)
	if r != 0 {
		return nil, 0, false
	}
	return buf[:sz], typ, true
}

func regReadString(root syscall.Handle, path, name string) (string, bool) {
	buf, typ, ok := regQueryRaw(root, path, name)
	if !ok || len(buf) < 2 {
		return "", false
	}
	if typ == regMultiSZ {
		return strings.Join(parseUTF16MultiSZ(bytesToUTF16(buf)), " / "), true
	}
	return strings.TrimSpace(syscall.UTF16ToString(bytesToUTF16(buf))), true
}

func regReadAnyString(root syscall.Handle, path, name string) (string, bool) {
	buf, typ, ok := regQueryRaw(root, path, name)
	if !ok || len(buf) == 0 {
		return "", false
	}
	switch typ {
	case regSZ, 2:
		return strings.TrimSpace(syscall.UTF16ToString(bytesToUTF16(buf))), true
	case regMultiSZ:
		return strings.Join(parseUTF16MultiSZ(bytesToUTF16(buf)), " / "), true
	case regDWORD:
		if len(buf) >= 4 {
			return fmt.Sprintf("%d", binary.LittleEndian.Uint32(buf[:4])), true
		}
	case regBinary:
		return CleanPrintable(buf), true
	}
	return "", false
}

func regReadDWORD(root syscall.Handle, path, name string) (uint32, bool) {
	buf, typ, ok := regQueryRaw(root, path, name)
	if !ok || typ != regDWORD || len(buf) < 4 {
		return 0, false
	}
	return binary.LittleEndian.Uint32(buf[:4]), true
}

func regReadBinary(root syscall.Handle, path, name string) ([]byte, bool) {
	buf, _, ok := regQueryRaw(root, path, name)
	return buf, ok
}

func regEnumSubkeys(root syscall.Handle, path string) ([]string, error) {
	h, err := regOpen(root, path)
	if err != nil {
		return nil, err
	}
	defer procRegCloseKey.Call(uintptr(h))

	var out []string
	var nameBuf [256]uint16
	for idx := uint32(0); ; idx++ {
		nameLen := uint32(len(nameBuf))
		r, _, _ := procRegEnumKeyExW.Call(
			uintptr(h),
			uintptr(idx),
			uintptr(unsafe.Pointer(&nameBuf[0])),
			uintptr(unsafe.Pointer(&nameLen)),
			0, 0, 0, 0,
		)
		if r != 0 {
			break
		}
		out = append(out, syscall.UTF16ToString(nameBuf[:nameLen]))
	}
	sort.Strings(out)
	return out, nil
}

func bytesToUTF16(b []byte) []uint16 {
	n := len(b) / 2
	out := make([]uint16, n)
	for i := 0; i < n; i++ {
		out[i] = binary.LittleEndian.Uint16(b[i*2 : i*2+2])
	}
	return out
}

func parseUTF16MultiSZ(u []uint16) []string {
	var out []string
	start := 0
	for i, c := range u {
		if c == 0 {
			if i == start {
				break
			}
			s := strings.TrimSpace(syscall.UTF16ToString(u[start:i]))
			if s != "" {
				out = append(out, s)
			}
			start = i + 1
		}
	}
	return out
}
