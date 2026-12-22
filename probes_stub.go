//go:build !windows

package main

import "runtime"

func InitConsole(wantANSI bool) bool { return wantANSI }
func LaunchedFromExplorer() bool     { return false }
func IsElevated() bool               { return false }
func DetectHostOS() string           { return runtime.GOOS + "/" + runtime.GOARCH }

func RunPlatformProbes(r *Report) {
	r.AddSection("CPU 与 CPUID 虚拟化检测", ProbeCPU())
}
