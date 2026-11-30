//go:build windows

package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// shellBinary 在 Windows 上按「显式环境变量 → Git for Windows 安装目录 →
// PATH 里 git 同级的 bin」的顺序找 Git Bash，最后才回落到 PATH 里的 bash。
//
// 之所以不能直接返回 "bash"：C:\Windows\System32 通常排在 Git 的目录之前，
// 命中的 WSL 启动器会把脚本原样丢掉并返回 1（见 shell.go 的说明）。
func shellBinary() string {
	if v := strings.TrimSpace(os.Getenv("SOP_BASH")); v != "" {
		return v
	}
	for _, candidate := range gitBashCandidates() {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	// Git for Windows 的目录布局固定：<root>/cmd/git.exe 与 <root>/bin/bash.exe 同级，
	// 从 git 的实际位置反推，能覆盖非默认安装路径。
	if gitPath, err := exec.LookPath("git"); err == nil {
		root := filepath.Dir(filepath.Dir(gitPath))
		candidate := filepath.Join(root, "bin", "bash.exe")
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	return "bash"
}

// gitBashCandidates 列出常见的 Git for Windows 安装位置。
func gitBashCandidates() []string {
	roots := []string{
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
	}
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		roots = append(roots, filepath.Join(local, "Programs"))
	}
	out := make([]string, 0, len(roots))
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		out = append(out, filepath.Join(root, "Git", "bin", "bash.exe"))
	}
	return out
}
