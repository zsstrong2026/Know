// shell.go 定位执行脚本用的 bash。
//
// 平台差异只在 Windows：PATH 里的 "bash" 常常先命中 C:\Windows\System32\bash.exe
// （WSL 启动器）。它不执行我们传的脚本，而是把 WSL 自身的错误当成退出码 1 返回，
// 于是「exit 3」会被读成 1。POSIX 平台直接用 PATH 里的 bash。
package proc

// ShellBinary 返回执行脚本用的 bash 路径；找不到时返回 "bash" 交给系统解析。
func ShellBinary() string { return shellBinary() }
