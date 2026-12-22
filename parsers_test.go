package main

import (
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

func TestFindVirtualMarkers(t *testing.T) {
	clean := []string{
		"LENOVO Legion R9000P ARX8",
		"Samsung M425R1GB4PB0-CWM 8192 MiB DDR5",
		"NVIDIA GeForce RTX 4060 Laptop GPU",
		"AMD Ryzen 9 7945HX with Radeon Graphics",
		"SK hynix BC711 HFM512GD3JX013N",
	}
	for _, s := range clean {
		if hits := FindVirtualMarkers(s); len(hits) != 0 {
			t.Errorf("unexpected hits for clean string %q: %v", s, hits)
		}
	}

	dirty := map[string]string{
		"QEMU HARDDISK":       "qemu",
		"BOCHS BXPC":          "bochs",
		"OVMF / EDK II":       "ovmf",
		"Red Hat VirtIO SCSI": "virtio",
		"VMBATT Virtual":      "vmbatt",
		"Standard PC (Q35)":   "q35",
		"VMware Virtual SVGA": "vmware",
		"innotek GmbH VBOX":   "vbox",
	}
	for s, want := range dirty {
		hits := FindVirtualMarkers(s)
		found := false
		for _, h := range hits {
			if h == want {
				found = true
			}
		}
		if !found {
			t.Errorf("expected marker %q in %q, got %v", want, s, hits)
		}
	}
}

func TestParsePCIHardwareIDs(t *testing.T) {
	ids, ok := ParsePCIHardwareIDs([]string{
		`PCI\VEN_8086&DEV_10D3&SUBSYS_380117AA&REV_00`,
		`PCI\VEN_8086&DEV_10D3&CC_020000`,
	})
	if !ok {
		t.Fatal("expected match")
	}
	if ids.Vendor != "8086" || ids.Device != "10D3" || ids.SubDevice != "3801" || ids.SubVendor != "17AA" {
		t.Fatalf("unexpected parsed PCI IDs: %+v", ids)
	}
}

func buildSMBIOSStruct(typ uint8, fixed []byte, strs []string) []byte {
	var out []byte
	fixed[0] = typ
	fixed[1] = uint8(len(fixed))
	out = append(out, fixed...)
	if len(strs) == 0 {
		out = append(out, 0, 0)
	} else {
		for _, s := range strs {
			out = append(out, []byte(s)...)
			out = append(out, 0)
		}
		out = append(out, 0)
	}
	return out
}

func TestSMBIOSCleanAndDirty(t *testing.T) {
	t0 := make([]byte, 0x18)
	t0[0x04] = 1
	t0[0x05] = 2
	t0[0x08] = 3
	t0[0x13] = 0x08
	b0 := buildSMBIOSStruct(0, t0, []string{"LENOVO", "LPCN61WW", "06/18/2025"})

	t3 := make([]byte, 0x0D)
	t3[0x04] = 1
	t3[0x05] = 0x0A
	b3 := buildSMBIOSStruct(3, t3, []string{"LENOVO"})

	t17 := make([]byte, 0x20)
	binary.LittleEndian.PutUint16(t17[0x0C:0x0E], 8192)
	t17[0x0E] = 0x0D
	t17[0x12] = 0x22
	binary.LittleEndian.PutUint16(t17[0x15:0x17], 5600)
	t17[0x17] = 1
	t17[0x18] = 2
	t17[0x1A] = 3
	b17 := buildSMBIOSStruct(17, t17, []string{"Samsung", "34A19C02", "M425R1GB4PB0-CWM"})

	end := buildSMBIOSStruct(127, make([]byte, 4), nil)
	body := append(append(append(b0, b3...), b17...), end...)

	raw := make([]byte, 8+len(body))
	raw[1] = 3
	raw[2] = 5
	binary.LittleEndian.PutUint32(raw[4:8], uint32(len(body)))
	copy(raw[8:], body)

	info, err := ParseRawSMBIOS(raw)
	if err != nil {
		t.Fatalf("ParseRawSMBIOS failed: %v", err)
	}
	if info.BIOS.VMBitSet {
		t.Fatal("expected VM bit clear")
	}
	if info.Chassis.TypeCode != 0x0A || !strings.Contains(info.Chassis.TypeName, "Notebook") {
		t.Fatalf("unexpected chassis: %+v", info.Chassis)
	}
	if len(info.Memory) != 1 || info.Memory[0].SizeMiB != 8192 || info.Memory[0].PartNumber != "M425R1GB4PB0-CWM" {
		t.Fatalf("unexpected memory: %+v", info.Memory)
	}
	findings := EvaluateSMBIOS(info)
	for _, f := range findings {
		if f.Status == StatusFail || f.Status == StatusWarn {
			t.Errorf("unexpected flag on clean SMBIOS: %+v", f)
		}
	}

	raw[8+0x13] = 0x18
	info2, err := ParseRawSMBIOS(raw)
	if err != nil {
		t.Fatalf("ParseRawSMBIOS failed: %v", err)
	}
	if !info2.BIOS.VMBitSet {
		t.Fatal("expected VM bit set")
	}
}

func TestACPILenovoBatteryAMLIsClean(t *testing.T) {
	amlPath := os.Getenv("VM_CHECK_BATTERY_AML")
	if amlPath == "" {
		amlPath = "../../kiln-hardware-profile/hardware-profile/assets/battery-lenovo-LPCN61WW.aml"
	}
	data, err := os.ReadFile(amlPath)
	if err != nil {
		t.Skipf("battery AML not present at %s: %v", amlPath, err)
	}
	hdr, err := ParseACPIHeader(data)
	if err != nil {
		t.Fatalf("ParseACPIHeader: %v", err)
	}
	if hdr.Signature != "SSDT" || hdr.OEMID != "LENOVO" || hdr.OEMTableID != "LPCN61WW" || hdr.CreatorID != "LPCN" {
		t.Fatalf("unexpected battery ACPI header: %+v", hdr)
	}
	findings := EvaluateACPIData([]ACPITableBlob{{Sig: "SSDT", Data: data}})
	sawBattery := false
	for _, f := range findings {
		if f.Status == StatusFail || f.Status == StatusWarn {
			t.Errorf("unexpected flag on clean battery AML: %+v", f)
		}
		if f.Check == "ACPI 电池 / 电源 / TPM2" && strings.Contains(f.Value, "电池(PNP0C0A)=有") {
			sawBattery = true
		}
	}
	if !sawBattery {
		t.Errorf("expected PNP0C0A battery HID to be detected")
	}
}

func TestCoherenceCleanAndMismatch(t *testing.T) {
	cleanSnap := &CoherenceSnapshot{
		CPUVendor:    "AuthenticAMD",
		CPUBrand:     "AMD Ryzen 9 7945HX",
		LogicalCPUs:  16,
		TotalPhysMiB: 8050,
		SMBIOS: &SMBIOSInfo{
			BIOS:    SMBIOSBIOS{Vendor: "LENOVO", Version: "LPCN61WW"},
			System:  SMBIOSSystem{Manufacturer: "LENOVO", ProductName: "82WM"},
			Board:   SMBIOSBoard{Manufacturer: "LENOVO", Product: "LNVNB161216"},
			Chassis: SMBIOSChassis{Manufacturer: "LENOVO", TypeCode: 0x0A, TypeName: chassisTypeName(0x0A)},
			Processors: []SMBIOSProcessor{{
				Manufacturer: "Advanced Micro Devices, Inc.",
				Version:      "AMD Ryzen 9 7945HX",
				Socket:       "FP8",
				ThreadCount:  16,
			}},
			Memory: []SMBIOSMemory{{
				SizeMiB:    8192,
				FormFactor: "SODIMM",
				PartNumber: "M425R1GB4PB0-CWM",
			}},
		},
		ACPIHeaders: []ACPITableHeader{
			{Signature: "FACP", OEMID: "LENOVO", OEMTableID: "CB-01"},
			{Signature: "SSDT", OEMID: "LENOVO", OEMTableID: "LPCN61WW"},
		},
		HasACPIBatt:    true,
		GPUs:           []GPUFact{{Name: "NVIDIA GeForce RTX 4060 Laptop GPU", Vendor: "10DE", SubVendor: "17AA", IsVirtual: false}},
		PCISubVendors:  map[string]int{"17AA": 6},
		RegBIOSVersion: "LPCN61WW",
		BatteryKnown:   true,
		HasWinBattery:  true,
		SecureBootRead: true,
		SecureBootOn:   true,
		TPMVersion:     2,
	}
	for _, f := range EvaluateCoherence(cleanSnap) {
		if f.Status != StatusPass {
			t.Errorf("expected PASS on coherent Lenovo laptop snapshot, got %+v", f)
		}
	}

	// Now introduce brand/chassis/RAM/GPU contradictions and verify warnings/failures trigger.
	badSnap := *cleanSnap
	badSnap.TotalPhysMiB = 16000 // mismatch with 8192 MiB Type 17
	badSnap.HasWinBattery = false
	badSnap.GPUs = append(badSnap.GPUs, GPUFact{Name: "QEMU Standard VGA", Vendor: "1234", IsVirtual: true})
	badSnap.PCISubVendors = map[string]int{"1043": 4} // ASUS SubVendor on Lenovo board!
	badFindings := EvaluateCoherence(&badSnap)
	failCount, warnCount := 0, 0
	for _, f := range badFindings {
		if f.Status == StatusFail {
			failCount++
		}
		if f.Status == StatusWarn {
			warnCount++
		}
	}
	if failCount < 2 || warnCount < 2 {
		t.Fatalf("expected >=2 FAILs and >=2 WARNs on contradictory snapshot, got fail=%d warn=%d: %+v", failCount, warnCount, badFindings)
	}
}

func TestProbeCPUOnCurrentHost(t *testing.T) {
	findings := ProbeCPU()
	if len(findings) < 3 {
		t.Fatalf("expected CPU findings, got %d", len(findings))
	}
}
