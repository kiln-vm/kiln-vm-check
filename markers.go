package main

import (
	"regexp"
	"strings"
)

// Known virtualization / hypervisor string markers (matched case-insensitively).
var virtualStringMarkers = []string{
	"qemu",
	"bochs",
	"bxpc",
	"seabios",
	"ovmf",
	"edk ii",
	"tianocore",
	"kvm",
	"virtio",
	"vmware",
	"virtualbox",
	"vbox",
	"innotek",
	"xen",
	"parallels",
	"bhyve",
	"red hat",
	"redhat",
	"standard pc",
	"q35",
	"i440fx",
	"vmbatt",
	"pwrtest",
	"virtual battery",
	"virtual disk",
	"virtual hd",
	"virtual machine",
	"msft virtual",
	"hyper-v",
	"microsoft corporation virtual",
	"swtpm",
}

// Known hypervisor CPUID leaf 0x40000000 vendor strings.
var knownHypervisorVendors = map[string]string{
	"KVMKVMKVM\x00\x00\x00": "KVM",
	"KVMKVMKVM":             "KVM",
	"Microsoft Hv":          "Microsoft Hyper-V (or KVM hv-* enlightenments)",
	"VMwareVMware":          "VMware",
	"VBoxVBoxVBox":          "VirtualBox",
	"XenVMMXenVMM":          "Xen",
	"prl hyperv  ":          "Parallels",
	"TCGTCGTCGTCG":          "QEMU TCG (software emulation)",
	"bhyve bhyve ":          "bhyve",
	"QNXQVMBSQG  ":          "QNX",
	"ACRNACRNACRN":          "ACRN",
	"SRESRESRESRE":          "Project ACRN / SRE",
}

// Known virtual PCI Vendor IDs (4-hex uppercase).
var virtualPCIVendors = map[string]string{
	"1AF4": "Red Hat / VirtIO / Qumranet",
	"1B36": "Red Hat / QEMU PCIe",
	"1234": "QEMU / Bochs VGA",
	"15AD": "VMware",
	"80EE": "VirtualBox (InnoTek)",
	"5853": "XenSource",
	"1414": "Microsoft Hyper-V",
	"1AB8": "Parallels",
	"1D0F": "Amazon AWS Nitro/EC2",
}

// Known virtual NIC MAC OUI prefixes (uppercase XX:XX:XX).
var virtualMACOUIs = map[string]string{
	"52:54:00": "QEMU / KVM / libvirt",
	"00:0C:29": "VMware",
	"00:50:56": "VMware",
	"00:05:69": "VMware",
	"00:1C:14": "VMware",
	"08:00:27": "VirtualBox",
	"0A:00:27": "VirtualBox",
	"00:15:5D": "Microsoft Hyper-V",
	"00:16:3E": "Xen",
	"00:1C:42": "Parallels",
	"00:03:FF": "Microsoft Virtual PC",
}

// FindVirtualMarkers returns all virtual marker tokens found in text.
func FindVirtualMarkers(text string) []string {
	low := strings.ToLower(text)
	if low == "" {
		return nil
	}
	var hits []string
	seen := make(map[string]bool)
	for _, m := range virtualStringMarkers {
		if !strings.Contains(low, m) {
			continue
		}
		// Avoid false positives like "kvm" or "xen" inside unrelated words if short (<=3 chars).
		if len(m) <= 3 && !containsWordToken(low, m) {
			continue
		}
		if !seen[m] {
			seen[m] = true
			hits = append(hits, m)
		}
	}
	return hits
}

func containsWordToken(s, tok string) bool {
	idx := 0
	for {
		pos := strings.Index(s[idx:], tok)
		if pos < 0 {
			return false
		}
		start := idx + pos
		end := start + len(tok)
		leftOK := start == 0 || !isAlpha(s[start-1])
		rightOK := end == len(s) || !isAlpha(s[end])
		if leftOK && rightOK {
			return true
		}
		idx = start + 1
	}
}

func isAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

var pciIDRegex = regexp.MustCompile(`(?i)VEN_([0-9A-F]{4})&DEV_([0-9A-F]{4})(?:&SUBSYS_([0-9A-F]{4})([0-9A-F]{4}))?`)

type PCIIDs struct {
	Vendor    string
	Device    string
	SubDevice string
	SubVendor string
}

// ParsePCIHardwareIDs parses Windows Hardware ID strings such as:
// PCI\VEN_8086&DEV_10D3&SUBSYS_380117AA&REV_00
// Note: in Windows SUBSYS_DDDDVVVV, the first 4 hex digits are Subsystem Device ID,
// and the last 4 hex digits are Subsystem Vendor ID.
func ParsePCIHardwareIDs(hwids []string) (PCIIDs, bool) {
	var best PCIIDs
	found := false
	for _, id := range hwids {
		m := pciIDRegex.FindStringSubmatch(id)
		if len(m) == 0 {
			continue
		}
		cur := PCIIDs{
			Vendor: strings.ToUpper(m[1]),
			Device: strings.ToUpper(m[2]),
		}
		if m[3] != "" && m[4] != "" {
			cur.SubDevice = strings.ToUpper(m[3])
			cur.SubVendor = strings.ToUpper(m[4])
			return cur, true
		}
		if !found {
			best = cur
			found = true
		}
	}
	return best, found
}

// CleanPrintable trims trailing NULs and non-printable bytes from firmware ASCII fields.
func CleanPrintable(b []byte) string {
	var out strings.Builder
	for _, c := range b {
		if c == 0 {
			continue
		}
		if c >= 0x20 && c <= 0x7e {
			out.WriteByte(c)
		} else {
			out.WriteByte('.')
		}
	}
	return strings.TrimSpace(out.String())
}
