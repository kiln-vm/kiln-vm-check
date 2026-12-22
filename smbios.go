package main

import (
	"encoding/binary"
	"fmt"
	"strings"
)

type SMBIOSInfo struct {
	MajorVersion uint8
	MinorVersion uint8
	BIOS         SMBIOSBIOS
	System       SMBIOSSystem
	Board        SMBIOSBoard
	Chassis      SMBIOSChassis
	Processors   []SMBIOSProcessor
	OEMStrings   []string
	Memory       []SMBIOSMemory
	AllStrings   []string
}

type SMBIOSBIOS struct {
	Vendor      string
	Version     string
	ReleaseDate string
	Ext2Flags   uint8
	HasExt2     bool
	VMBitSet    bool
}

type SMBIOSSystem struct {
	Manufacturer string
	ProductName  string
	Version      string
	Serial       string
	UUID         string
	SKU          string
	Family       string
}

type SMBIOSBoard struct {
	Manufacturer string
	Product      string
	Version      string
	Serial       string
	AssetTag     string
}

type SMBIOSChassis struct {
	Manufacturer string
	TypeCode     uint8
	TypeName     string
	Version      string
	Serial       string
	AssetTag     string
}

type SMBIOSProcessor struct {
	Socket       string
	Manufacturer string
	Version      string
	MaxSpeedMHz  uint16
	CurSpeedMHz  uint16
	CoreCount    uint16
	ThreadCount  uint16
}

type SMBIOSMemory struct {
	DeviceLocator string
	BankLocator   string
	SizeMiB       uint64
	FormFactor    string
	MemType       string
	SpeedMTs      uint16
	Manufacturer  string
	Serial        string
	PartNumber    string
}

// ParseRawSMBIOS parses the Windows GetSystemFirmwareTable('RSMB', 0) buffer.
// Windows prepends an 8-byte RawSMBIOSData header:
// [0] Used20CallingMethod, [1] Major, [2] Minor, [3] DmiRevision, [4..8] Length (uint32 LE).
func ParseRawSMBIOS(raw []byte) (*SMBIOSInfo, error) {
	if len(raw) < 8 {
		return nil, fmt.Errorf("RSMB buffer too short (%d bytes)", len(raw))
	}
	info := &SMBIOSInfo{
		MajorVersion: raw[1],
		MinorVersion: raw[2],
	}
	tableLen := int(binary.LittleEndian.Uint32(raw[4:8]))
	table := raw[8:]
	if tableLen > 0 && tableLen < len(table) {
		table = table[:tableLen]
	}

	off := 0
	for off+4 <= len(table) {
		typ := table[off]
		length := int(table[off+1])
		if length < 4 || off+length > len(table) {
			break
		}
		fixed := table[off : off+length]

		// Parse null-terminated strings following the formatted section.
		strStart := off + length
		var strs []string
		pos := strStart
		for pos < len(table) {
			if table[pos] == 0 {
				if pos == strStart {
					// Empty string set ends with \0\0.
					pos += 2
				} else {
					pos++
				}
				break
			}
			end := pos
			for end < len(table) && table[end] != 0 {
				end++
			}
			s := strings.TrimSpace(string(table[pos:end]))
			strs = append(strs, s)
			if s != "" {
				info.AllStrings = append(info.AllStrings, fmt.Sprintf("Type%d:%s", typ, s))
			}
			pos = end + 1
			if pos < len(table) && table[pos] == 0 {
				pos++
				break
			}
		}

		getStr := func(idxOffset int) string {
			if idxOffset >= len(fixed) {
				return ""
			}
			idx := int(fixed[idxOffset])
			if idx == 0 || idx > len(strs) {
				return ""
			}
			return strs[idx-1]
		}

		switch typ {
		case 0: // BIOS
			b := SMBIOSBIOS{
				Vendor:      getStr(0x04),
				Version:     getStr(0x05),
				ReleaseDate: getStr(0x08),
			}
			if len(fixed) > 0x13 {
				b.HasExt2 = true
				b.Ext2Flags = fixed[0x13]
				b.VMBitSet = (b.Ext2Flags & 0x10) != 0
			}
			info.BIOS = b

		case 1: // System
			sys := SMBIOSSystem{
				Manufacturer: getStr(0x04),
				ProductName:  getStr(0x05),
				Version:      getStr(0x06),
				Serial:       getStr(0x07),
				SKU:          getStr(0x19),
				Family:       getStr(0x1A),
			}
			if len(fixed) >= 0x18 {
				sys.UUID = formatSMBIOSUUID(fixed[0x08:0x18])
			}
			info.System = sys

		case 2: // Baseboard
			info.Board = SMBIOSBoard{
				Manufacturer: getStr(0x04),
				Product:      getStr(0x05),
				Version:      getStr(0x06),
				Serial:       getStr(0x07),
				AssetTag:     getStr(0x08),
			}

		case 3: // Chassis
			var code uint8
			if len(fixed) > 0x05 {
				code = fixed[0x05] & 0x7F
			}
			info.Chassis = SMBIOSChassis{
				Manufacturer: getStr(0x04),
				TypeCode:     code,
				TypeName:     chassisTypeName(code),
				Version:      getStr(0x06),
				Serial:       getStr(0x07),
				AssetTag:     getStr(0x08),
			}

		case 4: // Processor
			p := SMBIOSProcessor{
				Socket:       getStr(0x04),
				Manufacturer: getStr(0x07),
				Version:      getStr(0x10),
			}
			if len(fixed) >= 0x16 {
				p.MaxSpeedMHz = binary.LittleEndian.Uint16(fixed[0x14:0x16])
			}
			if len(fixed) >= 0x18 {
				p.CurSpeedMHz = binary.LittleEndian.Uint16(fixed[0x16:0x18])
			}
			if len(fixed) >= 0x26 {
				p.CoreCount = uint16(fixed[0x23])
				p.ThreadCount = uint16(fixed[0x25])
			}
			if len(fixed) >= 0x2E && p.CoreCount == 0xFF {
				p.CoreCount = binary.LittleEndian.Uint16(fixed[0x2A:0x2C])
			}
			if len(fixed) >= 0x30 && p.ThreadCount == 0xFF {
				p.ThreadCount = binary.LittleEndian.Uint16(fixed[0x2E:0x30])
			}
			info.Processors = append(info.Processors, p)

		case 11: // OEM Strings
			info.OEMStrings = append(info.OEMStrings, strs...)

		case 17: // Memory Device
			if len(fixed) >= 0x0E {
				rawSize := binary.LittleEndian.Uint16(fixed[0x0C:0x0E])
				if rawSize != 0 && rawSize != 0xFFFF {
					var sizeMiB uint64
					if rawSize == 0x7FFF && len(fixed) >= 0x20 {
						sizeMiB = uint64(binary.LittleEndian.Uint32(fixed[0x1C:0x20]) & 0x7FFFFFFF)
					} else if rawSize&0x8000 != 0 {
						// KiB -> MiB
						sizeMiB = uint64(rawSize&0x7FFF) / 1024
					} else {
						sizeMiB = uint64(rawSize)
					}
					mem := SMBIOSMemory{
						DeviceLocator: getStr(0x10),
						BankLocator:   getStr(0x11),
						SizeMiB:       sizeMiB,
						Manufacturer:  getStr(0x17),
						Serial:        getStr(0x18),
						PartNumber:    getStr(0x1A),
					}
					if len(fixed) > 0x0E {
						mem.FormFactor = memoryFormFactor(fixed[0x0E])
					}
					if len(fixed) > 0x12 {
						mem.MemType = memoryTypeName(fixed[0x12])
					}
					if len(fixed) >= 0x17 {
						mem.SpeedMTs = binary.LittleEndian.Uint16(fixed[0x15:0x17])
					}
					info.Memory = append(info.Memory, mem)
				}
			}

		case 127: // End-of-table
			return info, nil
		}

		if pos <= off {
			break
		}
		off = pos
	}
	return info, nil
}

func formatSMBIOSUUID(b []byte) string {
	// SMBIOS 2.6+ stores first 3 fields little-endian.
	d1 := binary.LittleEndian.Uint32(b[0:4])
	d2 := binary.LittleEndian.Uint16(b[4:6])
	d3 := binary.LittleEndian.Uint16(b[6:8])
	return fmt.Sprintf("%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		d1, d2, d3, b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15])
}

func chassisTypeName(code uint8) string {
	switch code {
	case 0x01:
		return "Other（其他/QEMU默认）"
	case 0x02:
		return "Unknown（未知）"
	case 0x03:
		return "Desktop（台式机）"
	case 0x04:
		return "Low Profile Desktop（卧式台式机）"
	case 0x06:
		return "Mini Tower（迷你塔式）"
	case 0x07:
		return "Tower（塔式机箱）"
	case 0x08:
		return "Portable（便携机）"
	case 0x09:
		return "Laptop（笔记本）"
	case 0x0A:
		return "Notebook（笔记本）"
	case 0x0B:
		return "Hand Held（掌机）"
	case 0x0E:
		return "Sub Notebook（轻薄本）"
	case 0x11:
		return "Main Server Chassis（服务器）"
	case 0x17:
		return "Rack Mount Chassis（机架式）"
	case 0x1F:
		return "Convertible（二合一翻转本）"
	case 0x20:
		return "Detachable（可拆分平板本）"
	default:
		return fmt.Sprintf("类型 0x%02X", code)
	}
}

func memoryFormFactor(code uint8) string {
	switch code {
	case 0x09:
		return "DIMM"
	case 0x0D:
		return "SODIMM"
	case 0x03:
		return "SIMM"
	case 0x0F:
		return "FB-DIMM"
	default:
		return fmt.Sprintf("0x%02X", code)
	}
}

func memoryTypeName(code uint8) string {
	switch code {
	case 0x18:
		return "DDR3"
	case 0x1A:
		return "DDR4"
	case 0x1E:
		return "LPDDR4"
	case 0x22:
		return "DDR5"
	case 0x23:
		return "LPDDR5"
	case 0x07:
		return "RAM"
	default:
		return fmt.Sprintf("0x%02X", code)
	}
}

func EvaluateSMBIOS(info *SMBIOSInfo) []Finding {
	cat := "SMBIOS 固件表"
	var out []Finding

	out = append(out, Finding{
		Category: cat,
		Check:    "SMBIOS 版本",
		Status:   StatusInfo,
		Value:    fmt.Sprintf("%d.%d", info.MajorVersion, info.MinorVersion),
	})

	// Type 0 VM bit check
	if info.BIOS.HasExt2 {
		st := StatusPass
		val := fmt.Sprintf("0（已清除，ext2=0x%02X）", info.BIOS.Ext2Flags)
		detail := ""
		if info.BIOS.VMBitSet {
			st = StatusFail
			val = fmt.Sprintf("1（已置位！ext2=0x%02X）", info.BIOS.Ext2Flags)
			detail = "SMBIOS Type 0 扩展字节 2 的第 4 位直接声明这是一台虚拟机（需设置 vm=off）"
		}
		out = append(out, Finding{Category: cat, Check: "Type 0 虚拟机标志位", Status: st, Value: val, Detail: detail})
	}

	// Type 0 BIOS strings
	biosSummary := fmt.Sprintf("厂商=%q  版本=%q  日期=%q", info.BIOS.Vendor, info.BIOS.Version, info.BIOS.ReleaseDate)
	out = append(out, checkStringField(cat, "Type 0 BIOS 信息", biosSummary))

	// Type 1 System
	sysSummary := fmt.Sprintf("制造商=%q  型号=%q  版本=%q  序列号=%q  UUID=%s",
		info.System.Manufacturer, info.System.ProductName, info.System.Version, info.System.Serial, info.System.UUID)
	out = append(out, checkStringField(cat, "Type 1 整机系统信息", sysSummary))

	// Type 2 Baseboard
	boardSummary := fmt.Sprintf("厂商=%q  型号=%q  版本=%q  序列号=%q",
		info.Board.Manufacturer, info.Board.Product, info.Board.Version, info.Board.Serial)
	out = append(out, checkStringField(cat, "Type 2 主板信息", boardSummary))

	// Type 3 Chassis
	chVal := fmt.Sprintf("厂商=%q  机箱类型=0x%02X（%s）  序列号=%q",
		info.Chassis.Manufacturer, info.Chassis.TypeCode, info.Chassis.TypeName, info.Chassis.Serial)
	chFinding := checkStringField(cat, "Type 3 机箱信息", chVal)
	if chFinding.Status == StatusPass && (info.Chassis.TypeCode == 0x01 || info.Chassis.TypeCode == 0x02) {
		chFinding.Status = StatusWarn
		chFinding.Detail = "机箱类型为 0x01 Other 或 0x02 Unknown（QEMU 原版默认值）"
	}
	out = append(out, chFinding)

	// Type 4 Processor
	for i, p := range info.Processors {
		val := fmt.Sprintf("插槽=%q  厂商=%q  型号=%q  %d核/%d线程  最大频率=%dMHz",
			p.Socket, p.Manufacturer, p.Version, p.CoreCount, p.ThreadCount, p.MaxSpeedMHz)
		out = append(out, checkStringField(cat, fmt.Sprintf("Type 4 处理器 #%d", i), val))
	}

	// Type 11 OEM Strings
	if len(info.OEMStrings) > 0 {
		joined := strings.Join(info.OEMStrings, " | ")
		out = append(out, checkStringField(cat, "Type 11 OEM 字符串", joined))
	} else {
		out = append(out, Finding{Category: cat, Check: "Type 11 OEM 字符串", Status: StatusInfo, Value: "（无）"})
	}

	// Type 17 Memory
	if len(info.Memory) == 0 {
		out = append(out, Finding{Category: cat, Check: "Type 17 内存条", Status: StatusWarn, Value: "未读到已插内存条信息"})
	} else {
		for i, m := range info.Memory {
			val := fmt.Sprintf("%d MiB（%.0f GB） %s %s %d MT/s  厂商=%q  料号=%q  序列号=%q",
				m.SizeMiB, float64(m.SizeMiB)/1024.0, m.MemType, m.FormFactor, m.SpeedMTs, m.Manufacturer, m.PartNumber, m.Serial)
			f := checkStringField(cat, fmt.Sprintf("Type 17 内存条 #%d", i), val)
			if f.Status == StatusPass && (m.Manufacturer == "" || m.PartNumber == "") {
				f.Status = StatusWarn
				f.Detail = "缺少内存厂商名或真实料号"
			}
			out = append(out, f)
		}
	}

	// Full table sweep for any missed virtual strings
	var extraHits []string
	for _, s := range info.AllStrings {
		if hits := FindVirtualMarkers(s); len(hits) > 0 {
			extraHits = append(extraHits, fmt.Sprintf("%s [%s]", s, strings.Join(hits, ",")))
		}
	}
	if len(extraHits) > 0 {
		out = append(out, Finding{
			Category: cat,
			Check:    "SMBIOS 全表关键字扫描",
			Status:   StatusFail,
			Value:    fmt.Sprintf("发现 %d 条字符串含虚拟化特征", len(extraHits)),
			Detail:   strings.Join(extraHits, "\n"),
		})
	} else {
		out = append(out, Finding{
			Category: cat,
			Check:    "SMBIOS 全表关键字扫描",
			Status:   StatusPass,
			Value:    fmt.Sprintf("已扫描全部 %d 条字符串，全部干净", len(info.AllStrings)),
		})
	}

	return out
}

func checkStringField(cat, check, value string) Finding {
	hits := FindVirtualMarkers(value)
	if len(hits) > 0 {
		return Finding{
			Category: cat,
			Check:    check,
			Status:   StatusFail,
			Value:    value,
			Detail:   "命中虚拟化关键字: " + strings.Join(hits, ", "),
		}
	}
	return Finding{
		Category: cat,
		Check:    check,
		Status:   StatusPass,
		Value:    value,
	}
}
