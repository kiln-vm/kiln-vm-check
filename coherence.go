package main

import (
	"fmt"
	"math"
	"strings"
)

// CoherenceSnapshot holds cross-section facts collected during probes so we can
// evaluate whether the whole virtual machine looks like one coherent real PC.
type CoherenceSnapshot struct {
	CPUVendor     string
	CPUBrand      string
	LogicalCPUs   int
	HypervisorBit bool
	HypervisorSig string

	TotalPhysMiB uint64

	SMBIOS *SMBIOSInfo

	ACPIHeaders []ACPITableHeader
	HasACPIBatt bool

	GPUs          []GPUFact
	PCISubVendors map[string]int // SubVendor -> device count
	NICMACs       []NICFact

	RegBIOSVersion string
	HasWinBattery  bool
	BatteryKnown   bool
	SecureBootOn   bool
	SecureBootRead bool
	TPMVersion     uint32
}

type GPUFact struct {
	Name      string
	Vendor    string
	SubVendor string
	IsVirtual bool
}

type NICFact struct {
	Name     string
	MAC      string
	LocalBit bool
}

type brandSpec struct {
	Key       string
	Label     string
	SubVendor string
	Keywords  []string
	ACPIOEMs  []string
}

var knownBrands = []brandSpec{
	{Key: "lenovo", Label: "联想 (Lenovo)", SubVendor: "17AA", Keywords: []string{"lenovo"}, ACPIOEMs: []string{"LENOVO", "CB-01"}},
	{Key: "asus", Label: "华硕 (ASUS)", SubVendor: "1043", Keywords: []string{"asus", "asustek"}, ACPIOEMs: []string{"ALASKA", "_ASUS_", "ASUS"}},
	{Key: "msi", Label: "微星 (MSI)", SubVendor: "1462", Keywords: []string{"micro-star", "msi"}, ACPIOEMs: []string{"ALASKA", "MSI"}},
	{Key: "gigabyte", Label: "技嘉 (GIGABYTE)", SubVendor: "1458", Keywords: []string{"gigabyte"}, ACPIOEMs: []string{"ALASKA", "GBT", "GIGABY"}},
	{Key: "dell", Label: "戴尔 (Dell)", SubVendor: "1028", Keywords: []string{"dell"}, ACPIOEMs: []string{"DELL"}},
	{Key: "hp", Label: "惠普 (HP)", SubVendor: "103C", Keywords: []string{"hewlett", "hp inc", "hp "}, ACPIOEMs: []string{"HPQOEM", "HP"}},
	{Key: "acer", Label: "宏碁 (Acer)", SubVendor: "1025", Keywords: []string{"acer"}, ACPIOEMs: []string{"ACRSYS", "ACER"}},
}

func detectBrand(s string) (brandSpec, bool) {
	low := strings.ToLower(strings.TrimSpace(s))
	if low == "" {
		return brandSpec{}, false
	}
	for _, b := range knownBrands {
		for _, kw := range b.Keywords {
			if strings.Contains(low, kw) {
				return b, true
			}
		}
	}
	return brandSpec{}, false
}

func brandBySubVendor(sv string) (brandSpec, bool) {
	sv = strings.ToUpper(sv)
	for _, b := range knownBrands {
		if b.SubVendor == sv {
			return b, true
		}
	}
	return brandSpec{}, false
}

// EvaluateCoherence runs cross-component consistency checks across the whole system snapshot.
func EvaluateCoherence(s *CoherenceSnapshot) []Finding {
	cat := "整机自洽校验"
	var out []Finding

	// 1. SMBIOS 内部品牌一致性（整机 / 主板 / 机箱）
	var primaryBrand brandSpec
	hasPrimaryBrand := false
	if s.SMBIOS != nil {
		bSys, okSys := detectBrand(s.SMBIOS.System.Manufacturer)
		bBrd, okBrd := detectBrand(s.SMBIOS.Board.Manufacturer)
		bChs, okChs := detectBrand(s.SMBIOS.Chassis.Manufacturer)

		if okSys {
			primaryBrand = bSys
			hasPrimaryBrand = true
		} else if okBrd {
			primaryBrand = bBrd
			hasPrimaryBrand = true
		}

		brandSet := make(map[string]string)
		if okSys {
			brandSet[bSys.Key] = bSys.Label
		}
		if okBrd {
			brandSet[bBrd.Key] = bBrd.Label
		}
		if okChs {
			brandSet[bChs.Key] = bChs.Label
		}

		if len(brandSet) == 1 && hasPrimaryBrand {
			out = append(out, Finding{
				Category: cat,
				Check:    "整机/主板/机箱品牌一致",
				Status:   StatusPass,
				Value:    fmt.Sprintf("统一为 %s（System=%q, Board=%q, Chassis=%q）", primaryBrand.Label, s.SMBIOS.System.Manufacturer, s.SMBIOS.Board.Manufacturer, s.SMBIOS.Chassis.Manufacturer),
			})
		} else if len(brandSet) > 1 {
			var labels []string
			for _, l := range brandSet {
				labels = append(labels, l)
			}
			out = append(out, Finding{
				Category: cat,
				Check:    "整机/主板/机箱品牌一致",
				Status:   StatusFail,
				Value:    "SMBIOS 存在多个冲突品牌：" + strings.Join(labels, " / "),
				Detail:   fmt.Sprintf("System=%q, Board=%q, Chassis=%q", s.SMBIOS.System.Manufacturer, s.SMBIOS.Board.Manufacturer, s.SMBIOS.Chassis.Manufacturer),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "整机/主板/机箱品牌一致",
				Status:   StatusInfo,
				Value:    fmt.Sprintf("System=%q, Board=%q, Chassis=%q（未在内置主流 OEM 列表中）", s.SMBIOS.System.Manufacturer, s.SMBIOS.Board.Manufacturer, s.SMBIOS.Chassis.Manufacturer),
			})
		}
	}

	// 2. SMBIOS 品牌 ↔ ACPI 表头 OEM ID 一致性
	if hasPrimaryBrand && len(s.ACPIHeaders) > 0 {
		matched := 0
		var mismatches []string
		for _, h := range s.ACPIHeaders {
			if h.OEMID == "" {
				continue
			}
			oemUp := strings.ToUpper(h.OEMID)
			ok := false
			for _, allow := range primaryBrand.ACPIOEMs {
				if strings.HasPrefix(oemUp, allow) || strings.Contains(oemUp, allow) {
					ok = true
					break
				}
			}
			if ok {
				matched++
			} else {
				mismatches = append(mismatches, fmt.Sprintf("%s(OEM=%q Table=%q)", h.Signature, h.OEMID, h.OEMTableID))
			}
		}
		if len(mismatches) == 0 && matched > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "品牌 ↔ ACPI 表头对齐",
				Status:   StatusPass,
				Value:    fmt.Sprintf("全部 %d 张 ACPI 表均与 %s 匹配", matched, primaryBrand.Label),
			})
		} else if matched > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "品牌 ↔ ACPI 表头对齐",
				Status:   StatusWarn,
				Value:    fmt.Sprintf("%d 张表匹配 %s，另有 %d 张 OEM ID 不同", matched, primaryBrand.Label, len(mismatches)),
				Detail:   "不一致的表: " + strings.Join(mismatches, ", "),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "品牌 ↔ ACPI 表头对齐",
				Status:   StatusFail,
				Value:    fmt.Sprintf("ACPI 表头未与 SMBIOS 品牌 %s 对齐", primaryBrand.Label),
				Detail:   strings.Join(mismatches, ", "),
			})
		}
	}

	// 3. SMBIOS 品牌 ↔ PCI 主板控制器 SubVendor 一致性
	if hasPrimaryBrand && len(s.PCISubVendors) > 0 {
		ownCount := s.PCISubVendors[primaryBrand.SubVendor]
		var otherOEMs []string
		for sv, cnt := range s.PCISubVendors {
			if sv == primaryBrand.SubVendor {
				continue
			}
			if otherB, ok := brandBySubVendor(sv); ok {
				otherOEMs = append(otherOEMs, fmt.Sprintf("%s(%s, %d个设备)", otherB.Label, sv, cnt))
			}
		}
		if ownCount > 0 && len(otherOEMs) == 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "品牌 ↔ PCI SubVendor 对齐",
				Status:   StatusPass,
				Value:    fmt.Sprintf("%d 个 PCI 设备 SubVendor 匹配 %s（0x%s），无混用其他 OEM 品牌", ownCount, primaryBrand.Label, primaryBrand.SubVendor),
			})
		} else if ownCount > 0 && len(otherOEMs) > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "品牌 ↔ PCI SubVendor 对齐",
				Status:   StatusWarn,
				Value:    fmt.Sprintf("主品牌 %s（%d 个）同时混入了其他 OEM SubVendor", primaryBrand.Label, ownCount),
				Detail:   "其他 OEM SubVendor: " + strings.Join(otherOEMs, ", ") + "（若是直通独立硬件如异品牌显卡/网卡则属正常）",
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "品牌 ↔ PCI SubVendor 对齐",
				Status:   StatusFail,
				Value:    fmt.Sprintf("未发现任何 PCI 设备使用 %s 的 SubVendor（0x%s）", primaryBrand.Label, primaryBrand.SubVendor),
				Detail:   "若为其他 OEM 混入: " + strings.Join(otherOEMs, ", "),
			})
		}
	}

	// 4. 机箱形态 ↔ 电池 / 内存形态 / 显卡形态 自洽检查
	if s.SMBIOS != nil && s.SMBIOS.Chassis.TypeCode != 0 {
		c := s.SMBIOS.Chassis.TypeCode
		isLaptop := c == 0x08 || c == 0x09 || c == 0x0A || c == 0x0E || c == 0x1F
		isDesktop := c == 0x03 || c == 0x04 || c == 0x06 || c == 0x07

		var issues []string
		var okNotes []string

		if isLaptop {
			if s.BatteryKnown {
				if s.HasWinBattery {
					okNotes = append(okNotes, "系统电池已就绪")
				} else {
					issues = append(issues, "机箱为笔记本，但系统未识别到电池")
				}
			}
			if s.HasACPIBatt {
				okNotes = append(okNotes, "ACPI 含 PNP0C0A 电池表")
			} else if len(s.ACPIHeaders) > 0 {
				issues = append(issues, "机箱为笔记本，但 ACPI 表未扫描到 PNP0C0A 电池")
			}
			for _, m := range s.SMBIOS.Memory {
				if m.FormFactor == "DIMM" {
					issues = append(issues, fmt.Sprintf("笔记本机箱配了台式机内存形态（%s %s）", m.FormFactor, m.PartNumber))
				} else if m.FormFactor == "SODIMM" {
					okNotes = append(okNotes, "内存为笔记本 SODIMM")
				}
			}
		} else if isDesktop {
			for _, m := range s.SMBIOS.Memory {
				if m.FormFactor == "SODIMM" {
					issues = append(issues, fmt.Sprintf("台式机机箱配了笔记本内存形态（%s %s）", m.FormFactor, m.PartNumber))
				} else if m.FormFactor == "DIMM" {
					okNotes = append(okNotes, "内存为台式机 DIMM")
				}
			}
			for _, g := range s.GPUs {
				if strings.Contains(strings.ToLower(g.Name), "laptop") {
					issues = append(issues, fmt.Sprintf("台式机机箱装了笔记本版显卡（%s）", g.Name))
				}
			}
		}

		if len(issues) > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "机箱形态 ↔ 部件搭配自洽",
				Status:   StatusWarn,
				Value:    fmt.Sprintf("机箱=%s，发现 %d 处搭配不一致", s.SMBIOS.Chassis.TypeName, len(issues)),
				Detail:   strings.Join(issues, "\n"),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "机箱形态 ↔ 部件搭配自洽",
				Status:   StatusPass,
				Value:    fmt.Sprintf("机箱=%s，部件搭配一致（%s）", s.SMBIOS.Chassis.TypeName, strings.Join(okNotes, "、")),
			})
		}
	}

	// 5. CPU 平台一致（真实 CPUID ↔ SMBIOS Type 4）
	if s.SMBIOS != nil && len(s.SMBIOS.Processors) > 0 {
		p0 := s.SMBIOS.Processors[0]
		cpuidIsAMD := strings.Contains(strings.ToLower(s.CPUVendor), "amd")
		cpuidIsIntel := strings.Contains(strings.ToLower(s.CPUVendor), "intel")
		t4Low := strings.ToLower(p0.Manufacturer + " " + p0.Version + " " + p0.Socket)
		t4IsAMD := strings.Contains(t4Low, "amd") || strings.Contains(t4Low, "ryzen") || strings.Contains(t4Low, "fp") || strings.Contains(t4Low, "am4") || strings.Contains(t4Low, "am5")
		t4IsIntel := strings.Contains(t4Low, "intel") || strings.Contains(t4Low, "core") || strings.Contains(t4Low, "lga") || strings.Contains(t4Low, "bga")

		var cpuIssues []string
		if cpuidIsAMD && t4IsIntel && !t4IsAMD {
			cpuIssues = append(cpuIssues, fmt.Sprintf("CPUID 为 AMD（%s），但 SMBIOS Type 4 写的是 Intel（%s / %s）", s.CPUBrand, p0.Manufacturer, p0.Version))
		}
		if cpuidIsIntel && t4IsAMD && !t4IsIntel {
			cpuIssues = append(cpuIssues, fmt.Sprintf("CPUID 为 Intel（%s），但 SMBIOS Type 4 写的是 AMD（%s / %s）", s.CPUBrand, p0.Manufacturer, p0.Version))
		}
		if s.LogicalCPUs > 0 && p0.ThreadCount > 0 && int(p0.ThreadCount) != s.LogicalCPUs {
			cpuIssues = append(cpuIssues, fmt.Sprintf("系统逻辑线程数=%d，SMBIOS Type 4 声明线程数=%d", s.LogicalCPUs, p0.ThreadCount))
		}

		if len(cpuIssues) > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "CPUID ↔ SMBIOS CPU 对齐",
				Status:   StatusWarn,
				Value:    fmt.Sprintf("发现 %d 处 CPU 信息不一致", len(cpuIssues)),
				Detail:   strings.Join(cpuIssues, "\n"),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "CPUID ↔ SMBIOS CPU 对齐",
				Status:   StatusPass,
				Value:    fmt.Sprintf("厂商与线程数一致（%s，插槽=%q，%d 线程）", s.CPUVendor, p0.Socket, s.LogicalCPUs),
			})
		}
	}

	// 6. 系统物理内存总量 ↔ SMBIOS Type 17 内存条容量总和
	if s.SMBIOS != nil && len(s.SMBIOS.Memory) > 0 && s.TotalPhysMiB > 0 {
		var smbiosMiB uint64
		for _, m := range s.SMBIOS.Memory {
			smbiosMiB += m.SizeMiB
		}
		// Windows reserves a small slice (~100–500 MiB) for firmware/MMIO, so allow up to 12% difference.
		diffRatio := math.Abs(float64(smbiosMiB)-float64(s.TotalPhysMiB)) / float64(smbiosMiB)
		if diffRatio <= 0.12 {
			out = append(out, Finding{
				Category: cat,
				Check:    "实际内存 ↔ SMBIOS 内存容量",
				Status:   StatusPass,
				Value:    fmt.Sprintf("一致（系统可见 %d MiB，SMBIOS 申报总计 %d MiB，共 %d 条）", s.TotalPhysMiB, smbiosMiB, len(s.SMBIOS.Memory)),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "实际内存 ↔ SMBIOS 内存容量",
				Status:   StatusWarn,
				Value:    fmt.Sprintf("容量偏差较大（系统可见 %d MiB，SMBIOS 申报 %d MiB）", s.TotalPhysMiB, smbiosMiB),
				Detail:   "SMBIOS Type 17 内存条容量总和与操作系统实际物理内存明显不符",
			})
		}
	}

	// 7. BIOS 版本 ↔ 注册表 ↔ ACPI 电池 SSDT 版本同步
	if s.SMBIOS != nil && s.SMBIOS.BIOS.Version != "" {
		biosVer := s.SMBIOS.BIOS.Version
		var verNotes []string
		var verIssues []string
		if s.RegBIOSVersion != "" {
			if strings.EqualFold(strings.TrimSpace(s.RegBIOSVersion), strings.TrimSpace(biosVer)) {
				verNotes = append(verNotes, "与注册表 BIOSVersion 一致")
			} else {
				verIssues = append(verIssues, fmt.Sprintf("SMBIOS BIOS=%q 但注册表=%q", biosVer, s.RegBIOSVersion))
			}
		}
		// Check if any SSDT table ID matches BIOS version (e.g. Lenovo LPCN61WW)
		ssdtMatches := false
		for _, h := range s.ACPIHeaders {
			if h.Signature == "SSDT" && strings.EqualFold(strings.TrimSpace(h.OEMTableID), strings.TrimSpace(biosVer)) {
				ssdtMatches = true
			}
		}
		if ssdtMatches {
			verNotes = append(verNotes, fmt.Sprintf("电池/OEM SSDT TableID 已精确同步为 %s", biosVer))
		}
		if len(verIssues) > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "BIOS 版本跨源同步",
				Status:   StatusWarn,
				Value:    biosVer,
				Detail:   strings.Join(verIssues, "\n"),
			})
		} else {
			extra := ""
			if len(verNotes) > 0 {
				extra = "（" + strings.Join(verNotes, "，") + "）"
			}
			out = append(out, Finding{
				Category: cat,
				Check:    "BIOS 版本跨源同步",
				Status:   StatusPass,
				Value:    biosVer + extra,
			})
		}
	}

	// 8. 显卡纯粹性检查（是否存在“真实物理独显 + 虚拟显卡并存”）
	if len(s.GPUs) > 0 {
		realCount := 0
		virtCount := 0
		var names []string
		for _, g := range s.GPUs {
			names = append(names, g.Name)
			if g.IsVirtual {
				virtCount++
			} else {
				realCount++
			}
		}
		if realCount > 0 && virtCount > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "显示适配器纯粹性",
				Status:   StatusFail,
				Value:    fmt.Sprintf("同时存在物理独显（%d）与虚拟显卡（%d）", realCount, virtCount),
				Detail:   "当前显卡: " + strings.Join(names, " | ") + "；建议关闭虚拟显示（display.type = \"none\"）",
			})
		} else if realCount > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "显示适配器纯粹性",
				Status:   StatusPass,
				Value:    "仅存在物理显卡（无虚拟显卡残留）：" + strings.Join(names, " | "),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "显示适配器纯粹性",
				Status:   StatusWarn,
				Value:    "仅检测到虚拟显卡：" + strings.Join(names, " | "),
			})
		}
	}

	// 9. 安全启动 + TPM 2.0 现代 Win11 平台完整度
	if s.SecureBootRead {
		if s.SecureBootOn && s.TPMVersion == 2 {
			out = append(out, Finding{
				Category: cat,
				Check:    "Win11 平台安全完整度",
				Status:   StatusPass,
				Value:    "UEFI 安全启动已开启 + TPM 2.0 已就绪",
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "Win11 平台安全完整度",
				Status:   StatusWarn,
				Value:    fmt.Sprintf("安全启动=%v，TPM 版本=%d.0", s.SecureBootOn, s.TPMVersion),
				Detail:   "现代物理 Win11 主机通常同时开启 UEFI 安全启动并具备 TPM 2.0",
			})
		}
	}

	return out
}
