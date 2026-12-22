package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const (
	toolName    = "vm-check"
	toolVersion = "1.2.0"
)

func main() {
	asJSON := flag.Bool("json", false, "在终端直接输出 JSON 格式")
	outPath := flag.String("out", "", "额外将报告保存到指定路径")
	noSave := flag.Bool("no-save", false, "不在程序同目录自动生成 .txt / .json 日志文件")
	noPause := flag.Bool("no-pause", false, "结束后不等待按回车退出")
	flag.Parse()

	explorer := LaunchedFromExplorer()
	ansi := InitConsole(!*asJSON)
	now := time.Now()

	rep := &Report{
		Tool:      toolName,
		Version:   toolVersion,
		Timestamp: now.Format("2006-01-02 15:04:05 MST"),
		HostOS:    DetectHostOS(),
		Arch:      runtime.GOARCH,
		Elevated:  IsElevated(),
	}

	RunPlatformProbes(rep)
	rep.Finalize()

	plainTxt := rep.Render(false)
	jsonBytes, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "生成 JSON 失败: %v\n", err)
		os.Exit(1)
	}
	jsonBytes = append(jsonBytes, '\n')

	if *asJSON {
		fmt.Print(string(jsonBytes))
	} else if ansi {
		fmt.Print(rep.Render(true))
	} else {
		fmt.Print(plainTxt)
	}

	// Prepend UTF-8 BOM for .txt so Windows Notepad displays Chinese cleanly.
	txtWithBOM := append([]byte{0xEF, 0xBB, 0xBF}, []byte(plainTxt)...)

	if !*noSave {
		baseDir := "."
		if exe, err := os.Executable(); err == nil {
			baseDir = filepath.Dir(exe)
		}
		stamp := now.Format("20060102-150405")
		txtFile := filepath.Join(baseDir, "vm-check-"+stamp+".txt")
		jsonFile := filepath.Join(baseDir, "vm-check-"+stamp+".json")

		var saved []string
		if err := os.WriteFile(txtFile, txtWithBOM, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "\n[警告] 保存文本日志失败 (%s): %v\n", txtFile, err)
		} else {
			saved = append(saved, txtFile)
		}
		if err := os.WriteFile(jsonFile, jsonBytes, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "\n[警告] 保存 JSON 日志失败 (%s): %v\n", jsonFile, err)
		} else {
			saved = append(saved, jsonFile)
		}
		if !*asJSON && len(saved) > 0 {
			fmt.Println("\n本次检查日志已自动保存：")
			for _, p := range saved {
				fmt.Printf("  - %s\n", p)
			}
		}
	}

	if *outPath != "" {
		data := txtWithBOM
		if *asJSON || filepath.Ext(*outPath) == ".json" {
			data = jsonBytes
		}
		if err := os.WriteFile(*outPath, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "\n[警告] 保存报告到 %s 失败: %v\n", *outPath, err)
		} else if !*asJSON {
			fmt.Printf("额外报告已保存到: %s\n", *outPath)
		}
	}

	if explorer && !*noPause {
		fmt.Print("\n按回车键退出...")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
}
