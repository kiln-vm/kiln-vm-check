package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

type ACPITableHeader struct {
	Signature       string
	Length          uint32
	Revision        uint8
	OEMID           string
	OEMTableID      string
	OEMRevision     uint32
	CreatorID       string
	CreatorRevision uint32
}

// ParseACPIHeader parses the standard 36-byte ACPI SDT header.
func ParseACPIHeader(data []byte) (ACPITableHeader, error) {
	if len(data) < 36 {
		return ACPITableHeader{}, fmt.Errorf("ACPI table too short (%d bytes)", len(data))
	}
	return ACPITableHeader{
		Signature:       CleanPrintable(data[0:4]),
		Length:          binary.LittleEndian.Uint32(data[4:8]),
		Revision:        data[8],
		OEMID:           CleanPrintable(data[10:16]),
		OEMTableID:      CleanPrintable(data[16:24]),
		OEMRevision:     binary.LittleEndian.Uint32(data[24:28]),
		CreatorID:       CleanPrintable(data[28:32]),
		CreatorRevision: binary.LittleEndian.Uint32(data[32:36]),
	}, nil
}

type ACPITableBlob struct {
	Sig  string
	Data []byte
}

// EvaluateACPIData analyzes all collected ACPI tables (headers + AML content).
func EvaluateACPIData(tables []ACPITableBlob) []Finding {
	cat := "ACPI 固件表"
	var out []Finding
	if len(tables) == 0 {
		return []Finding{{
			Category: cat,
			Check:    "ACPI 表枚举",
			Status:   StatusWarn,
			Value:    "未能枚举到 ACPI 表",
		}}
	}

	var sigs []string
	var tableRows []string
	var badHeaders []string
	var amlHits []string
	hasWAET := false
	hasBatteryHID := false
	hasACAdapterHID := false
	hasTPM2 := false
	oemIDs := make(map[string]int)

	badAMLTokens := []string{
		"QEMU0002",
		"VMBATT",
		"PWRTEST",
		"Virtual Battery",
		"QEMU",
		"BOCHS",
		"BXPC",
		"VBOX",
		"VMWARE",
	}

	for _, tb := range tables {
		hdr, err := ParseACPIHeader(tb.Data)
		if err != nil {
			continue
		}
		sigs = append(sigs, hdr.Signature)
		if hdr.OEMID != "" {
			oemIDs[hdr.OEMID]++
		}
		if hdr.Signature == "WAET" {
			hasWAET = true
		}
		if hdr.Signature == "TPM2" {
			hasTPM2 = true
		}

		hdrLine := fmt.Sprintf("%-4s  OEM=%-8q  表ID=%-10q  创建者=%-6q  大小=%dB",
			hdr.Signature, hdr.OEMID, hdr.OEMTableID, hdr.CreatorID, hdr.Length)
		tableRows = append(tableRows, hdrLine)
		if hits := FindVirtualMarkers(hdr.OEMID + " " + hdr.OEMTableID + " " + hdr.CreatorID); len(hits) > 0 {
			badHeaders = append(badHeaders, fmt.Sprintf("%s -> 命中[%s]", hdrLine, strings.Join(hits, ",")))
		}

		// Scan DSDT and SSDT binary AML for known virtual device strings / HIDs.
		if hdr.Signature == "DSDT" || hdr.Signature == "SSDT" {
			// EisaId("PNP0C0A") compiles in AML to compressed 4-byte EISA ID 41 D0 0C 0A.
			if bytes.Contains(tb.Data, []byte("PNP0C0A")) || bytes.Contains(tb.Data, []byte{0x41, 0xD0, 0x0C, 0x0A}) {
				hasBatteryHID = true
			}
			if bytes.Contains(tb.Data, []byte("ACPI0003")) {
				hasACAdapterHID = true
			}
			upperData := bytes.ToUpper(tb.Data)
			for _, tok := range badAMLTokens {
				if bytes.Contains(upperData, []byte(strings.ToUpper(tok))) {
					amlHits = append(amlHits, fmt.Sprintf("%s 内含 %q", hdr.Signature, tok))
				}
			}
		}
	}

	out = append(out, Finding{
		Category: cat,
		Check:    "已读取 ACPI 表清单",
		Status:   StatusInfo,
		Value:    fmt.Sprintf("共 %d 张表：%s", len(sigs), strings.Join(sigs, ", ")),
		Detail:   strings.Join(tableRows, "\n"),
	})

	var oemSummary []string
	for id, cnt := range oemIDs {
		oemSummary = append(oemSummary, fmt.Sprintf("%s(%d张)", id, cnt))
	}
	out = append(out, Finding{
		Category: cat,
		Check:    "表头 OEM ID 分布",
		Status:   StatusInfo,
		Value:    strings.Join(oemSummary, ", "),
	})

	if len(badHeaders) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "ACPI 表头特征扫描",
			Status:   StatusFail,
			Value:    fmt.Sprintf("发现 %d 张表头含虚拟化标识", len(badHeaders)),
			Detail:   strings.Join(badHeaders, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "ACPI 表头特征扫描",
			Status:   StatusPass,
			Value:    "所有 ACPI 表头 OEM/Table/Creator 均干净",
		})
	}

	if hasWAET {
		out = append(out, Finding{
			Category: cat,
			Check:    "WAET 虚拟化优化表",
			Status:   StatusWarn,
			Value:    "存在 WAET 表（Windows ACPI Emulated Devices Table）",
			Detail:   "WAET 通常由虚拟化平台（QEMU/Hyper-V/VMware）生成，用于优化虚拟时钟",
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "WAET 虚拟化优化表",
			Status:   StatusPass,
			Value:    "不存在",
		})
	}

	if len(amlHits) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "DSDT / SSDT 字节码扫描",
			Status:   StatusFail,
			Value:    fmt.Sprintf("在 AML 字节码中发现 %d 处虚拟化特征", len(amlHits)),
			Detail:   strings.Join(amlHits, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "DSDT / SSDT 字节码扫描",
			Status:   StatusPass,
			Value:    "未发现 QEMU0002 / VMBATT / BOCHS / QEMU 等残留字样",
		})
	}

	yesNo := func(b bool) string {
		if b {
			return "有"
		}
		return "无"
	}
	out = append(out, Finding{
		Category: cat,
		Check:    "ACPI 电池 / 电源 / TPM2",
		Status:   StatusInfo,
		Value:    fmt.Sprintf("电池(PNP0C0A)=%s，交流电源(ACPI0003)=%s，TPM2表=%s", yesNo(hasBatteryHID), yesNo(hasACAdapterHID), yesNo(hasTPM2)),
	})

	return out
}
