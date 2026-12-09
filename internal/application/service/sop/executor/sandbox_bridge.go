package executor

import (
	"context"
	"strings"
)

// SandboxPaths 是一次执行中模型实际可见的沙箱目录。
//
// 平台智能体跑在沙箱里，模型只能看到 /workspace 这类沙箱路径；而任务书里的
// 产出路径是宿主机上的运行工作区。两者必须显式映射，否则模型会照着任务书去写
// 一个沙箱里不存在的目录，工具直接拒绝。
type SandboxPaths struct {
	// HostInputsDir 是宿主机上的节点输入目录（TaskBook.InputsDir）。
	HostInputsDir string
	// HostOutDir 是宿主机上的节点产物目录（TaskBook.OutDir）。
	HostOutDir string
	// HostRoot 是宿主机上的运行根（TaskBook.WorkspaceRoot）。
	HostRoot string
	// OutDirRel 是 HostOutDir 相对 HostRoot 的斜杠路径（如 out/<node>），
	// 任务书产物清单里的相对路径就按它开头。
	OutDirRel string
	// InputsDir 是沙箱内读取上游产物的目录。
	InputsDir string
	// OutDir 是沙箱内写本节点产物的目录。
	OutDir string
	// Root 是沙箱内的工作区根。
	Root string
	// KeepInputPaths 是本次已写入沙箱输入目录的文件路径（如上游产物与项目
	// 简报）。智能体回合开始时的附件暂存会清理输入目录，这些路径需要显式
	// 声明保留，否则会被当成陈旧附件删除。
	KeepInputPaths []string
}

// Usable 表示这次映射拿到了可用的沙箱目录。零值表示本次执行不走沙箱。
func (p SandboxPaths) Usable() bool {
	return strings.TrimSpace(p.InputsDir) != "" && strings.TrimSpace(p.OutDir) != ""
}

// Rewrite 把任务书里的宿主机绝对路径换成等价的沙箱路径。
//
// 只替换绝对路径这类特征明显的片段，避免误伤正文：相对路径（如产物清单里的
// out/<node>/a.md）交给 Note 说明，不做文本替换。
func (p SandboxPaths) Rewrite(text string) string {
	if !p.Usable() || text == "" {
		return text
	}
	for _, pair := range [][2]string{
		{p.HostInputsDir, p.InputsDir},
		{p.HostOutDir, p.OutDir},
		{p.HostRoot, p.Root},
	} {
		if strings.TrimSpace(pair[0]) == "" || pair[0] == pair[1] {
			continue
		}
		text = strings.ReplaceAll(text, pair[0], pair[1])
	}
	// 产物清单按「相对运行根」写（out/<node>/a.md），模型会把它理解成输出目录
	// 下的 <node>/a.md，多写一层节点目录。这里把相对前缀直接换成输出目录。
	if rel := strings.Trim(strings.TrimSpace(p.OutDirRel), "/"); rel != "" {
		text = strings.ReplaceAll(text, rel+"/", strings.TrimRight(p.OutDir, "/")+"/")
	}
	// 简报落在运行根的 inputs/ 下，而节点输入目录是 inputs/<node>/，两者不同级。
	// 它随输入一起推上去，这里把它指到沙箱内的实际位置。
	if brief := strings.TrimSpace(p.InputsDir); brief != "" {
		text = strings.ReplaceAll(text, "inputs/project-brief.md", brief+"/project-brief.md")
	}
	return text
}

// Note 返回一段路径映射说明，追加到任务书末尾。
//
// 任务书按宿主工作区组织内容，产物清单写的是相对运行根的路径；模型在沙箱里
// 看不到那棵树，只有这段说明能告诉它相对路径最终落在哪。
func (p SandboxPaths) Note() string {
	if !p.Usable() {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## 路径说明\n\n")
	b.WriteString("你在沙箱里工作，只能读写下列目录：\n\n")
	if root := strings.TrimSpace(p.Root); root != "" {
		b.WriteString("- 工作区根：" + root + "\n")
	}
	b.WriteString("- 上游产物（只读）：" + p.InputsDir + "\n")
	b.WriteString("- 产物输出目录：" + p.OutDir + "\n\n")
	if rel := strings.Trim(strings.TrimSpace(p.OutDirRel), "/"); rel != "" {
		b.WriteString("产物清单里列出的文件请直接写到 `" + strings.TrimRight(p.OutDir, "/") +
			"/` 下，不要重复创建清单里的目录层级（清单中的 `" + rel + "/` 就对应这个目录）。\n\n")
	}
	b.WriteString("任务书里出现的宿主机绝对路径在沙箱内不存在，请一律使用上面这些路径。\n")
	return b.String()
}

// SandboxBridge 在节点执行前后搬运文件：执行前把宿主机输入推进沙箱，
// 执行后把沙箱产物拉回宿主机产物目录。
//
// 之所以由执行器而不是引擎调用：会话（以及它绑定的沙箱）是在执行器里创建或
// 复用的，引擎渲染任务书时还不知道 sessionID。
type SandboxBridge interface {
	// PrepareNodeSandbox 解析本节点的沙箱目录，并把宿主机上的上游产物上传到
	// SandboxPaths.InputsDir。返回零值表示本次不走沙箱。
	PrepareNodeSandbox(ctx context.Context, tb TaskBook, sessionID string) (SandboxPaths, error)

	// CollectNodeArtifacts 把沙箱产物目录里的文件拉回宿主机 tb.OutDir，
	// 供引擎的产物校验与门禁按宿主路径读取。
	CollectNodeArtifacts(ctx context.Context, tb TaskBook, sessionID string, paths SandboxPaths) error
}
