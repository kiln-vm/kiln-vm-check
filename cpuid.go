//go:build amd64

package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"sort"
	"strings"
)

func cpuidRaw(leaf, subleaf uint32) (eax, ebx, ecx, edx uint32)
func rdtscRaw() uint64

func cpuidString3(ebx, ecx, edx uint32) string {
	var b [12]byte
	binary.LittleEndian.PutUint32(b[0:4], ebx)
	binary.LittleEndian.PutUint32(b[4:8], edx)
	binary.LittleEndian.PutUint32(b[8:12], ecx)
	return string(b[:])
}

func cpuidHypervisorString(ebx, ecx, edx uint32) string {
	var b [12]byte
	binary.LittleEndian.PutUint32(b[0:4], ebx)
	binary.LittleEndian.PutUint32(b[4:8], ecx)
	binary.LittleEndian.PutUint32(b[8:12], edx)
	return string(b[:])
}

func cpuBrandString() string {
	maxExt, _, _, _ := cpuidRaw(0x80000000, 0)
	if maxExt < 0x80000004 {
		return ""
	}
	var b [48]byte
	for i := uint32(0); i < 3; i++ {
		a, bx, c, d := cpuidRaw(0x80000002+i, 0)
		off := i * 16
		binary.LittleEndian.PutUint32(b[off+0:off+4], a)
		binary.LittleEndian.PutUint32(b[off+4:off+8], bx)
		binary.LittleEndian.PutUint32(b[off+8:off+12], c)
		binary.LittleEndian.PutUint32(b[off+12:off+16], d)
	}
	return CleanPrintable(b[:])
}

// ProbeCPU inspects CPUID leaves, hypervisor bits, invariant TSC, and basic RDTSC overhead.
func ProbeCPU() []Finding {
	cat := "CPU / CPUID"
	var out []Finding

	maxStd, ebx0, ecx0, edx0 := cpuidRaw(0, 0)
	vendor := cpuidString3(ebx0, ecx0, edx0)
	brand := cpuBrandString()

	out = append(out, Finding{
		Category: cat,
		Check:    "处理器厂商与型号",
		Status:   StatusInfo,
		Value:    fmt.Sprintf("%s | %s（%d 逻辑线程，最大标准叶 0x%X）", vendor, brand, runtime.NumCPU(), maxStd),
	})

	// Leaf 1 ECX bit 31: Hypervisor Present bit.
	_, _, ecx1, _ := cpuidRaw(1, 0)
	hvBit := (ecx1 & (1 << 31)) != 0
	if hvBit {
		out = append(out, Finding{
			Category: cat,
			Check:    "Hypervisor 标志位（Leaf 1）",
			Status:   StatusFail,
			Value:    "已置位（CPUID.1:ECX[31] = 1）",
			Detail:   "CPU 直接对外声明当前处于虚拟化环境中（hypervisor=on）",
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "Hypervisor 标志位（Leaf 1）",
			Status:   StatusPass,
			Value:    "未置位（CPUID.1:ECX[31] = 0，已隐藏）",
		})
	}

	// Leaf 0x40000000: Hypervisor signature leaf.
	hvMax, hbx, hcx, hdx := cpuidRaw(0x40000000, 0)
	hvRaw := cpuidHypervisorString(hbx, hcx, hdx)
	hvTrim := strings.TrimRight(hvRaw, "\x00")
	hvKnown, isKnown := knownHypervisorVendors[hvRaw]
	if !isKnown {
		hvKnown, isKnown = knownHypervisorVendors[hvTrim]
	}

	if isKnown {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化签名叶（0x40000000）",
			Status:   StatusFail,
			Value:    fmt.Sprintf("检测到 %q（%s，max=0x%X）", CleanPrintable([]byte(hvRaw)), hvKnown, hvMax),
			Detail:   "CPUID 0x40000000 暴露了已知的虚拟化平台签名",
		})
	} else if hvBit {
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化签名叶（0x40000000）",
			Status:   StatusWarn,
			Value:    fmt.Sprintf("原始值=%q（max=0x%X, ebx=0x%08X ecx=0x%08X edx=0x%08X）", CleanPrintable([]byte(hvRaw)), hvMax, hbx, hcx, hdx),
			Detail:   "Hypervisor 标志位已开启，但返回了非标准签名",
		})
	} else {
		if hits := FindVirtualMarkers(CleanPrintable([]byte(hvRaw))); len(hits) > 0 {
			out = append(out, Finding{
				Category: cat,
				Check:    "虚拟化签名叶（0x40000000）",
				Status:   StatusFail,
				Value:    fmt.Sprintf("疑似半隐藏：标志位为 0，但仍泄露 %q", CleanPrintable([]byte(hvRaw))),
				Detail:   "命中虚拟化关键字: " + strings.Join(hits, ", "),
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "虚拟化签名叶（0x40000000）",
				Status:   StatusPass,
				Value:    fmt.Sprintf("无虚拟化签名（eax=0x%08X ebx=0x%08X ecx=0x%08X edx=0x%08X）", hvMax, hbx, hcx, hdx),
			})
		}
	}

	if hvBit || isKnown {
		ifEax, _, _, _ := cpuidRaw(0x40000001, 0)
		var sig [4]byte
		binary.LittleEndian.PutUint32(sig[:], ifEax)
		out = append(out, Finding{
			Category: cat,
			Check:    "虚拟化接口叶（0x40000001）",
			Status:   StatusInfo,
			Value:    fmt.Sprintf("eax=0x%08X（%q）", ifEax, CleanPrintable(sig[:])),
		})
	}

	// Invariant TSC (Leaf 0x80000007 EDX bit 8).
	maxExt, _, _, _ := cpuidRaw(0x80000000, 0)
	if maxExt >= 0x80000007 {
		_, _, _, edx7 := cpuidRaw(0x80000007, 0)
		invtsc := (edx7 & (1 << 8)) != 0
		if invtsc {
			out = append(out, Finding{
				Category: cat,
				Check:    "不变时间戳计数器（invtsc）",
				Status:   StatusPass,
				Value:    "支持（0x80000007:EDX[8] = 1）",
			})
		} else {
			out = append(out, Finding{
				Category: cat,
				Check:    "不变时间戳计数器（invtsc）",
				Status:   StatusWarn,
				Value:    "未开启（0x80000007:EDX[8] = 0）",
			})
		}
	}

	// Basic diagnostic measurement of RDTSC monotonicity & CPUID cycle cost (informational).
	const samples = 64
	deltas := make([]uint64, 0, samples)
	monotonic := true
	for i := 0; i < samples; i++ {
		t1 := rdtscRaw()
		_, _, _, _ = cpuidRaw(0, 0)
		t2 := rdtscRaw()
		if t2 < t1 {
			monotonic = false
			continue
		}
		deltas = append(deltas, t2-t1)
	}
	if len(deltas) > 0 {
		sort.Slice(deltas, func(i, j int) bool { return deltas[i] < deltas[j] })
		median := deltas[len(deltas)/2]
		minD := deltas[0]
		p90 := deltas[(len(deltas)*9)/10]
		st := StatusInfo
		monoStr := "单调递增正常"
		detail := "参考值：实体机单次 CPUID 中位数约 80–250 周期；KVM 虚拟化因 VM-Exit 通常 >500 周期（仅作硬件时序信息参考）"
		if !monotonic {
			st = StatusWarn
			monoStr = "出现倒退！"
			detail = "采样期间检测到 RDTSC 时间戳非单调递增"
		}
		out = append(out, Finding{
			Category: cat,
			Check:    "RDTSC / CPUID 指令周期",
			Status:   st,
			Value:    fmt.Sprintf("最小=%d  中位数=%d  P90=%d 周期（%s）", minD, median, p90, monoStr),
			Detail:   detail,
		})
	}

	return out
}
