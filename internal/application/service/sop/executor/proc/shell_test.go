package proc

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// Windows 上解析到的 bash 不能是 System32 的 WSL 启动器：
// 它不执行脚本，会把任意脚本的退出码变成 1（曾让门禁脚本恒判失败）。
func TestShellBinaryAvoidsWSLStubOnWindows(t *testing.T) {
	got := ShellBinary()
	if runtime.GOOS != "windows" {
		if got != "bash" {
			t.Fatalf("POSIX 应直接用 PATH 里的 bash，实际 %q", got)
		}
		return
	}
	lower := strings.ToLower(got)
	if strings.Contains(lower, `windows\system32`) {
		t.Fatalf("解析到了 WSL 启动器：%q", got)
	}
	if st, err := os.Stat(got); err == nil && st.IsDir() {
		t.Fatalf("解析结果不是可执行文件：%q", got)
	}
}

// SOP_BASH 显式覆盖优先。
func TestShellBinaryRespectsEnvOverride(t *testing.T) {
	t.Setenv("SOP_BASH", `C:\custom\bash.exe`)
	if got := ShellBinary(); got != `C:\custom\bash.exe` {
		t.Fatalf("SOP_BASH 应优先，实际 %q", got)
	}
}
