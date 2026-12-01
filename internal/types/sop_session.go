package types

import "time"

// ---- 常量：事项会话类型（分析会话 / 运行节点会话）----
const (
	SopSessionKindAnalysis = "analysis"
	SopSessionKindNode     = "node"
)

// SopItemSession 事项相关的会话摘要（事项详情「会话」tab 用）。
//
// 两类来源共用同一张 sessions 表，靠 description 的 SOP 标记区分：
//   - 分析会话：[SOP] ai item=<事项 id>；
//   - 节点会话：[SOP] run=<运行 id> node=<节点 id>。
//
// 这里只做投影，不改会话本体：点开仍然走现有对话页。
type SopItemSession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind ∈ analysis/node。
	Kind   string `json:"kind"`
	RunID  string `json:"run_id"`
	NodeID string `json:"node_id"`
	// NodeName 是节点在运行快照里的可读名（取不到时退回节点 id）。
	NodeName  string    `json:"node_name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
