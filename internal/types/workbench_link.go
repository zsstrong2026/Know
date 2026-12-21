package types

import (
	"strings"
	"time"
	"unicode/utf8"
)

// 工作台反向链接（P4-2 自动提及 + 显式双链一期）。
//
// 两种链接并存，由 workbench_item_links.link_kind 区分：
//   - mention  自动提及：正文里出现另一个条目的标题即算引用（既有口径）；
//   - explicit 显式链接：用户在 page 正文里通过 [[ 选择的条目引用，
//     带来源块 ID、锚点（整篇 / 标题）与上下文摘要。
//
// 数据落在 workbench_item_links 表：
//
//	source_item_id = 引用方
//	target_type    = 'item'
//	target_id      = 被引用方
//
// 「反向链接」= 以 target_id 反查谁引用了我。
const (
	WorkbenchLinkTargetItem = "item"

	// 链接分类（workbench_item_links.link_kind）。
	WorkbenchLinkKindExplicit = "explicit"
	WorkbenchLinkKindMention  = "mention"

	// 显式链接锚点类型（workbench_item_links.anchor_type）。
	WorkbenchAnchorItem    = "item"
	WorkbenchAnchorHeading = "heading"

	// WorkbenchBacklinksMaxLimit 反向链接单组单次返回上限（链接组 / 提及组各 50）。
	WorkbenchBacklinksMaxLimit = 50
	// WorkbenchItemMentionsLimit 一次保存最多记录的提及数，防长文刷爆关联表。
	WorkbenchItemMentionsLimit = 50
	// WorkbenchMentionTitleMinRunes 标题至少这么长才参与提及匹配：
	// 单字标题（如「日」「周」）几乎必然在正文里出现，会产生海量误报。
	WorkbenchMentionTitleMinRunes = 2

	// WorkbenchExplicitLinksMax 单篇保存最多记录的显式链接数（按正文出现顺序截断）。
	WorkbenchExplicitLinksMax = 200
	// WorkbenchLinkContextMaxRunes 来源块上下文摘要的截断长度（rune）。
	WorkbenchLinkContextMaxRunes = 120
	// WorkbenchHeadingIndexMax 单条目标题索引（heading_index）最多标题数。
	WorkbenchHeadingIndexMax = 500
	// WorkbenchHeadingTitleMaxRunes 标题索引中单条标题文本截断长度（rune）。
	WorkbenchHeadingTitleMaxRunes = 200
	// WorkbenchLinkResolveMax 链接目标解析接口单次最多解析的条目数。
	WorkbenchLinkResolveMax = 100
	// WorkbenchResolveIncludeHeadingsMax 解析接口单次最多附带返回标题列表的条目数。
	WorkbenchResolveIncludeHeadingsMax = 10
)

// ResolveWorkbenchLinksRequest 链接目标批量解析请求（[[ 选择器与链接节点渲染共用）。
type ResolveWorkbenchLinksRequest struct {
	ItemIDs []string             `json:"item_ids"`
	Anchors []WorkbenchAnchorRef `json:"anchors"`
	// IncludeHeadingsFor 命中时在对应 items[] 上返回 heading_index 的全部标题，供 # 标题候选。
	IncludeHeadingsFor []string `json:"include_headings_for,omitempty"`
}

// WorkbenchAnchorRef 需要解析的标题锚点引用。
type WorkbenchAnchorRef struct {
	ItemID   string `json:"item_id"`
	AnchorID string `json:"anchor_id"`
}

// ResolvedWorkbenchLinkItem 一个链接目标的解析结果。
type ResolvedWorkbenchLinkItem struct {
	ID       string                `json:"id"`
	Title    string                `json:"title"`
	Kind     string                `json:"kind"`
	Exists   bool                  `json:"exists"`
	Headings []WorkbenchHeadingRef `json:"headings,omitempty"`
}

// ResolvedWorkbenchAnchor 一个标题锚点的解析结果。
type ResolvedWorkbenchAnchor struct {
	ItemID   string `json:"item_id"`
	AnchorID string `json:"anchor_id"`
	Exists   bool   `json:"exists"`
	Title    string `json:"title"`
}

// ResolveWorkbenchLinksResult 批量解析结果。不存在的目标也逐项返回 exists=false。
type ResolveWorkbenchLinksResult struct {
	Items   []ResolvedWorkbenchLinkItem `json:"items"`
	Anchors []ResolvedWorkbenchAnchor   `json:"anchors"`
}

// WorkbenchLinkTarget 一次引用关系的目标端。
//
// LinkKind 为空按 mention 处理（兼容既有只填 TargetType/TargetID 的调用方）。
// SourceBlockID / AnchorType / AnchorID / ContextSnippet 仅 explicit 使用。
type WorkbenchLinkTarget struct {
	TargetType     string `json:"target_type"`
	TargetID       string `json:"target_id"`
	LinkKind       string `json:"link_kind,omitempty"`
	SourceBlockID  string `json:"source_block_id,omitempty"`
	AnchorType     string `json:"anchor_type,omitempty"`
	AnchorID       string `json:"anchor_id,omitempty"`
	ContextSnippet string `json:"context_snippet,omitempty"`
}

// WorkbenchExplicitLink 客户端随保存上报的一条显式链接。
type WorkbenchExplicitLink struct {
	SourceBlockID string `json:"source_block_id"`
	TargetItemID  string `json:"target_item_id"`
	AnchorType    string `json:"anchor_type"`
	AnchorID      string `json:"anchor_id,omitempty"`
	Context       string `json:"context,omitempty"`
}

// Valid 校验显式链接自身可独立判定的不变量（目标归属/存在性由服务层批量校验）。
func (l WorkbenchExplicitLink) Valid() bool {
	if strings.TrimSpace(l.SourceBlockID) == "" || strings.TrimSpace(l.TargetItemID) == "" {
		return false
	}
	switch l.AnchorType {
	case WorkbenchAnchorItem:
		return true
	case WorkbenchAnchorHeading:
		return strings.TrimSpace(l.AnchorID) != ""
	default:
		return false
	}
}

// WorkbenchHeadingRef 条目正文中的一个标题块（客户端上报的标题索引项）。
type WorkbenchHeadingRef struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// TruncateWorkbenchLinkContext 规范化并截断显式链接的来源块上下文。
// 按 rune 截断，避免把中文截成半个字符。
func TruncateWorkbenchLinkContext(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= WorkbenchLinkContextMaxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:WorkbenchLinkContextMaxRunes])
}

// WorkbenchBacklink 一条反向链接：谁引用了我。
//
// 显式链接行带 LinkKind / SourceBlockID / AnchorType / AnchorID / ContextSnippet；
// 提及行只有基础字段（新字段为空，序列化时省略）。
type WorkbenchBacklink struct {
	// ID 是引用方条目 id；点击可跳转。
	ID string `json:"id"`
	// Title / Kind / UpdatedAt 取自引用方条目快照，用于列表展示。
	Title     string    `json:"title"`
	Kind      string    `json:"kind"`
	UpdatedAt time.Time `json:"updated_at"`

	// 以下字段仅显式链接有值；旧响应字段为超集，读取方按 link_kind 分组。
	LinkKind       string `json:"link_kind,omitempty"`
	SourceBlockID  string `json:"source_block_id,omitempty"`
	AnchorType     string `json:"anchor_type,omitempty"`
	AnchorID       string `json:"anchor_id,omitempty"`
	ContextSnippet string `json:"context_snippet,omitempty"`
}
