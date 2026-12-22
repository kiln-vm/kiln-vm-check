package main

import (
	"fmt"
	"strings"
)

type Status string

const (
	StatusPass Status = "通过"
	StatusWarn Status = "警告"
	StatusFail Status = "异常"
	StatusInfo Status = "信息"
)

type Finding struct {
	Category string `json:"category"`
	Check    string `json:"check"`
	Status   Status `json:"status"`
	Value    string `json:"value"`
	Detail   string `json:"detail,omitempty"`
}

type Section struct {
	Title    string    `json:"title"`
	Findings []Finding `json:"findings"`
}

type Report struct {
	Tool      string    `json:"tool"`
	Version   string    `json:"version"`
	Timestamp string    `json:"timestamp"`
	HostOS    string    `json:"host_os"`
	Arch      string    `json:"arch"`
	Elevated  bool      `json:"elevated"`
	Sections  []Section `json:"sections"`
	Summary   Summary   `json:"summary"`
}

type Summary struct {
	Pass  int       `json:"pass"`
	Warn  int       `json:"warn"`
	Fail  int       `json:"fail"`
	Info  int       `json:"info"`
	Flags []Finding `json:"flags,omitempty"`
}

func (r *Report) AddSection(title string, findings []Finding) {
	r.Sections = append(r.Sections, Section{
		Title:    title,
		Findings: findings,
	})
}

func (r *Report) Finalize() {
	var s Summary
	for _, sec := range r.Sections {
		for _, f := range sec.Findings {
			switch f.Status {
			case StatusPass:
				s.Pass++
			case StatusWarn:
				s.Warn++
				s.Flags = append(s.Flags, f)
			case StatusFail:
				s.Fail++
				s.Flags = append(s.Flags, f)
			case StatusInfo:
				s.Info++
			}
		}
	}
	r.Summary = s
}

func (r *Report) Render(color bool) string {
	var b strings.Builder
	cyan, green, yellow, red, dim, bold, reset := "", "", "", "", "", "", ""
	if color {
		cyan = "\x1b[36m"
		green = "\x1b[32m"
		yellow = "\x1b[33m"
		red = "\x1b[31m"
		dim = "\x1b[90m"
		bold = "\x1b[1m"
		reset = "\x1b[0m"
	}

	adminStr := "否（普通权限）"
	if r.Elevated {
		adminStr = "是（管理员）"
	}

	fmt.Fprintf(&b, "%s========================================================================%s\n", cyan, reset)
	fmt.Fprintf(&b, "  %s%s v%s%s — Windows 硬件信息与虚拟化特征体检工具\n", bold, r.Tool, r.Version, reset)
	fmt.Fprintf(&b, "  时间: %s | 架构: %s | 管理员权限: %s\n", r.Timestamp, r.Arch, adminStr)
	if r.HostOS != "" {
		fmt.Fprintf(&b, "  系统: %s\n", r.HostOS)
	}
	fmt.Fprintf(&b, "%s========================================================================%s\n", cyan, reset)

	for i, sec := range r.Sections {
		fmt.Fprintf(&b, "\n%s[%d] %s%s\n", bold+cyan, i+1, sec.Title, reset)
		fmt.Fprintf(&b, "%s------------------------------------------------------------------------%s\n", dim, reset)
		for _, f := range sec.Findings {
			tagColor := dim
			switch f.Status {
			case StatusPass:
				tagColor = green
			case StatusWarn:
				tagColor = yellow
			case StatusFail:
				tagColor = red
			case StatusInfo:
				tagColor = dim
			}
			val := strings.TrimSpace(f.Value)
			if val == "" {
				val = "-"
			}
			fmt.Fprintf(&b, "  %s[%s]%s %s: %s\n", tagColor, f.Status, reset, f.Check, val)
			if f.Detail != "" {
				for _, line := range strings.Split(f.Detail, "\n") {
					if strings.TrimSpace(line) != "" {
						fmt.Fprintf(&b, "         %s%s%s\n", dim, line, reset)
					}
				}
			}
		}
	}

	fmt.Fprintf(&b, "\n%s========================================================================%s\n", cyan, reset)
	fmt.Fprintf(&b, "  %s体检汇总%s   %s通过: %d%s   %s警告: %d%s   %s异常: %d%s   %s信息: %d%s\n",
		bold, reset,
		green, r.Summary.Pass, reset,
		yellow, r.Summary.Warn, reset,
		red, r.Summary.Fail, reset,
		dim, r.Summary.Info, reset,
	)
	fmt.Fprintf(&b, "%s========================================================================%s\n", cyan, reset)

	if len(r.Summary.Flags) == 0 {
		fmt.Fprintf(&b, "  %s全部检查项干净，未发现明显的虚拟化特征或配置异常。%s\n", green, reset)
	} else {
		fmt.Fprintf(&b, "  发现以下需关注项（共 %d 项）：\n", len(r.Summary.Flags))
		for _, f := range r.Summary.Flags {
			c := yellow
			if f.Status == StatusFail {
				c = red
			}
			fmt.Fprintf(&b, "    %s[%s]%s [%s] %s: %s\n", c, f.Status, reset, f.Category, f.Check, f.Value)
			if f.Detail != "" {
				first := strings.Split(f.Detail, "\n")[0]
				fmt.Fprintf(&b, "           %s-> %s%s\n", dim, first, reset)
			}
		}
	}
	return b.String()
}
