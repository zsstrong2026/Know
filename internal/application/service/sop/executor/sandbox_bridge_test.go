package executor

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// 沙箱路径映射必须同时处理绝对路径与产物清单里的相对前缀：
// 前者是任务书里「产物写到哪」那句，后者是逐条交付物清单。
func TestSandboxPathsRewrite(t *testing.T) {
	paths := SandboxPaths{
		HostRoot:      "/sop-workspaces/runs/r1",
		HostInputsDir: "/sop-workspaces/runs/r1/inputs/market_research",
		HostOutDir:    "/sop-workspaces/runs/r1/out/market_research",
		OutDirRel:     "out/market_research",
		Root:          "/workspace",
		InputsDir:     "/workspace/input",
		OutDir:        "/workspace/output",
	}
	text := strings.Join([]string{
		"- 报告 → out/market_research/report.md（必须交）",
		"完成后把产物写到 /sop-workspaces/runs/r1/out/market_research 对应路径。",
		"上游的产物文件已经物化到 /sop-workspaces/runs/r1/inputs/market_research。",
		"项目简报全文：inputs/project-brief.md",
	}, "\n")

	got := paths.Rewrite(text)

	require.Equal(t, strings.Join([]string{
		"- 报告 → /workspace/output/report.md（必须交）",
		"完成后把产物写到 /workspace/output 对应路径。",
		"上游的产物文件已经物化到 /workspace/input。",
		"项目简报全文：/workspace/input/project-brief.md",
	}, "\n"), got, "绝对路径与产物清单相对前缀都要换成沙箱路径")
}

// 双击同一段文本不能产生二次替换：宿主路径换成沙箱路径后不应再被命中。
func TestSandboxPathsRewriteIsIdempotentEnough(t *testing.T) {
	paths := SandboxPaths{
		HostRoot:   "/sop-workspaces/runs/r1",
		HostOutDir: "/sop-workspaces/runs/r1/out/n1",
		OutDir:     "/workspace/output",
		InputsDir:  "/workspace/input",
	}
	once := paths.Rewrite("产物：/sop-workspaces/runs/r1/out/n1/a.md")
	require.Equal(t, "产物：/workspace/output/a.md", once)
}

// 没有沙箱目录时原样返回：宿主布局与 CLI 节点不该被改动。
func TestSandboxPathsRewriteNoopWithoutSandbox(t *testing.T) {
	zero := SandboxPaths{}
	in := "产物写到 /sop-workspaces/runs/r1/out/n1"
	require.Equal(t, in, zero.Rewrite(in))
	require.Empty(t, zero.Note())
}

// Note 要说明产物清单相对前缀最终落到哪，否则模型会照抄 relative 路径。
func TestSandboxPathsNoteExplainsRelativePrefix(t *testing.T) {
	paths := SandboxPaths{
		Root: "/workspace", InputsDir: "/workspace/input", OutDir: "/workspace/output",
		OutDirRel: "out/market_research",
	}
	note := paths.Note()
	require.Contains(t, note, "/workspace/output")
	require.Contains(t, note, "out/market_research/")
	require.Contains(t, note, "/workspace/input")
}
