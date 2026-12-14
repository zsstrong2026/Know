package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	"github.com/Tencent/WeKnora/internal/types"
)

// CLIProvider 把 Adapter 包装成引擎的 executor.Provider（Kind = "cli:<kind>"）。
type CLIProvider struct {
	A Adapter
	// Stager 可选：把节点启用的技能物化到工作区，让 CLI 能读到技能正文与资源。
	Stager executor.SkillStager
}

// Kind 返回注册表键。
func (p *CLIProvider) Kind() string {
	if p == nil || p.A == nil {
		return ""
	}
	return RegistryKey(p.A)
}

// Prepare 校验可执行文件在 PATH 上：缺失时给白话指引，而不是等运行时 exec 报错。
//
// 不做凭据强校验：部分 CLI 依赖本机登录态（claude login 等），没有 API Key 也能跑；
// 真缺凭据时由 CLI 自己报错，RunStream 会把 stderr 尾巴透出成节点理由。
func (p *CLIProvider) Prepare(_ context.Context, _ *types.SopNode, _ string) error {
	if p == nil || p.A == nil {
		return errors.New("CLI 执行器未就绪")
	}
	if _, err := exec.LookPath(p.A.BinaryName()); err != nil {
		return errors.New("未检测到 " + p.A.BinaryName() +
			" 命令，请先安装并加入 PATH（设置页有指引）")
	}
	return nil
}

// Execute 跑一次 CLI 节点：先把技能物化到工作区，再统一走 RunStream。
func (p *CLIProvider) Execute(
	ctx context.Context, tb executor.TaskBook, opts executor.ExecOptions,
) (executor.ExecResult, error) {
	if err := p.checkCredential(tb); err != nil {
		return executor.ExecResult{}, err
	}
	if p.Stager != nil && len(tb.Skills) > 0 {
		staged, err := p.Stager.Stage(ctx, tb.TenantID, tb.WorkspaceRoot, tb.Skills)
		if err != nil {
			// 物化失败不阻断执行：系统提示里的技能名单仍在，只是拿不到文件
			log.Printf("[sop-cli] 技能物化失败 node=%s: %v", tb.NodeID, err)
		} else if len(staged) > 0 {
			tb.SystemPrompt = appendSkillFiles(tb.SystemPrompt, staged)
		}
	}
	return RunStream(ctx, p.A, tb, opts.Emit)
}

// checkCredential 对「必须有凭据才能跑」的 CLI 做前置校验。
//
// 只拦住明确声明依赖凭据的适配器：claude 一类可以靠本机登录态运行，
// 统一强校验会把这类用法误伤。
func (p *CLIProvider) checkCredential(tb executor.TaskBook) error {
	if tb.Credential != nil {
		return nil
	}
	required, ok := p.A.(CredentialRequired)
	if !ok || !required.RequiresCredential() {
		return nil
	}
	return fmt.Errorf("未找到 %s 的 CLI 凭据：请先在设置页配置该 CLI 的 API Key、Base URL 与默认模型",
		p.A.Kind())
}

// appendSkillFiles 在系统提示末尾补充技能文件位置：引擎只渲染技能名单，
// CLI 需要真实路径才能读取 SKILL.md 与脚本。
func appendSkillFiles(system string, staged []executor.StagedSkill) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(system, "\n"))
	b.WriteString("\n\n## 技能文件位置\n\n")
	b.WriteString("本步骤启用的技能已放到工作区。动手前先读对应目录下的 SKILL.md，" +
		"需要脚本或模板时直接在该目录取用：\n\n")
	for _, skill := range staged {
		fmt.Fprintf(&b, "- %s：%s\n", skill.Name, skill.File)
	}
	return b.String()
}

// Cancel 中断在途执行：进程治理层的 ctx 取消已覆盖；这里是兜底（无状态 provider）。
func (p *CLIProvider) Cancel(_ context.Context) error { return nil }

// 编译期断言：适配器包装后满足引擎契约。
var _ executor.Provider = (*CLIProvider)(nil)

// marshalPayload 把任意值编码为事件 payload（失败返回 nil，事件照发）。
func marshalPayload(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}

// containsAnyFold 判断文本是否包含任一关键词（忽略大小写）。
func containsAnyFold(text string, keywords ...string) bool {
	lower := strings.ToLower(text)
	for _, kw := range keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}
