//go:build !windows

package proc

// shellBinary POSIX 环境直接用 PATH 里的 bash。
func shellBinary() string { return "bash" }
