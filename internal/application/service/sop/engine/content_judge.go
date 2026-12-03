// content_judge.go 定义「AI 内容校验」的请求/结果契约与正文取样规则。
//
// 引擎只负责把交付物正文读出来交给判定函数，具体调用哪个模型、
// 怎么构造提示词由上层（service/sop）实现——这样 engine 仍然不感知模型服务。
package engine

import (
	"context"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// ContentSampleCharLimit 单份交付物送审的最大字符数（超出截断）。
	ContentSampleCharLimit = 12000
	// ContentSampleTotalCharLimit 单次判定所有样本的合计字符上限。
	ContentSampleTotalCharLimit = 40000
	// ContentJudgeTimeout 内容校验的独立超时：与节点执行超时解耦，
	// 模型慢不能拖住整条流程。
	ContentJudgeTimeout = 60 * time.Second
)

// ContentSample 一份待判定的交付物正文样本。
type ContentSample struct {
	Name      string
	Path      string
	MediaType string
	Text      string
	// Truncated 正文是否被截断：提示词里要说明「尾部缺失不算不通过」。
	Truncated bool
}

// ContentJudgeRequest 一次内容判定请求。
type ContentJudgeRequest struct {
	TenantID   uint64
	NodeName   string
	TaskPrompt string   // 这一步要做什么，给模型作判断上下文
	Criteria   []string // 验收标准（必填，至少一条）
	Samples    []ContentSample
}

// ContentJudgeResult 判定结论；Failures 每条形如「判据：理由」。
type ContentJudgeResult struct {
	Pass     bool
	Failures []string
}

// ContentJudgeFunc 内容判定实现（真实实现由 service/sop 注入；nil=不校验）。
type ContentJudgeFunc func(ctx context.Context, req ContentJudgeRequest) (ContentJudgeResult, error)

// CollectContentSamples 读取参与内容校验的交付物正文。
//
// 只收 judge=true、格式为文本类、文件存在且非空的产物；读不到或非 UTF-8 的
// 单个样本直接跳过（不判失败）。返回的 note 说明为什么没有样本可判。
func CollectContentSamples(ws *Workspace, node *types.SopNode) (samples []ContentSample, note string) {
	if ws == nil || node == nil {
		return nil, "运行工作区不可用，跳过内容校验"
	}
	skipped := 0
	total := 0
	for _, a := range node.ArtifactOutputs {
		if !a.JudgeEnabled() || !types.SopMediaIsText(a.MediaType) {
			continue
		}
		full, err := SafeWorkspacePath(ws, a.Path)
		if err != nil {
			skipped++
			continue
		}
		raw, err := os.ReadFile(full)
		if err != nil || len(raw) == 0 || !utf8.Valid(raw) {
			skipped++
			continue
		}
		remaining := ContentSampleTotalCharLimit - total
		if remaining <= 0 {
			skipped++
			continue
		}
		limit := ContentSampleCharLimit
		if remaining < limit {
			limit = remaining
		}
		text, truncated := clipSample(string(raw), limit)
		total += utf8.RuneCountInString(text)
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = a.Path
		}
		samples = append(samples, ContentSample{
			Name: name, Path: a.Path, MediaType: a.MediaType, Text: text, Truncated: truncated,
		})
	}
	if len(samples) == 0 {
		if skipped > 0 {
			return nil, "交付物内容无法读取，跳过内容校验"
		}
		return nil, "没有需要做内容校验的交付物"
	}
	return samples, ""
}

// clipSample 按字符截断正文；被截断时在末尾留标记，便于模型理解上下文不完整。
func clipSample(text string, limit int) (string, bool) {
	rs := []rune(text)
	if len(rs) <= limit {
		return text, false
	}
	return string(rs[:limit]) + "\n\n（内容过长，以下已省略）", true
}
