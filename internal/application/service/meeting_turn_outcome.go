package service

import "github.com/Tencent/WeKnora/internal/types"

// turnOutcome 一组发言任务的执行结果。
//
// 设计要点：单次发言失败不再就地落系统消息（旧行为会在多人会议里刷出多条碎片提示），
// 而是把「成功 / 失败 / 弃权」三类事实带回调用方，由调用方按整体结果决策：
//   - 部分失败：正常继续讨论；
//   - 全员失败：暂停本轮，并暴露「重试本轮」入口；
//   - 全员弃权（PASS）：视为讨论自然终止，不报错。
type turnOutcome struct {
	// messages 成功落库的发言（顺序分支有序，并发分支按任务下标有序）
	messages []*types.MeetingMessage
	// failed 发言失败的智能体
	failed []failedSpeaker
	// passed 主动弃权（PASS）的智能体 ID，用于区分「全员弃权」与「没有发言任务」
	passed []string
}

// failedSpeaker 一次发言失败的记录；Err 保留原始错误供日志与事件 payload 追溯
type failedSpeaker struct {
	AgentID   string
	AgentName string
	Err       error
}

// failedNames 失败者展示名列表（用于「「甲」「乙」发言均失败」这类提示文案）
func (o turnOutcome) failedNames() []string {
	names := make([]string, 0, len(o.failed))
	for _, f := range o.failed {
		names = append(names, f.AgentName)
	}
	return names
}

// failedReports 失败明细（写入事件 payload / 推送前端；只含可序列化字段）
func (o turnOutcome) failedReports() []map[string]any {
	out := make([]map[string]any, 0, len(o.failed))
	for _, f := range o.failed {
		out = append(out, map[string]any{
			"agent_id":   f.AgentID,
			"agent_name": f.AgentName,
			"error":      errText(f.Err),
		})
	}
	return out
}

// errText 安全取错误文本（nil 错误返回空串）
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
