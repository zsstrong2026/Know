package types

import (
	"time"

	"gorm.io/gorm"
)

// 个性探索：方向（兴趣向 / 成长向 / 兼顾）与按方向生成的探索结果。
// 结果读取三类摘要（主题洞察最新报告、自我洞悉、Myra 画像），可联网检索，
// 只把中性检索词发往搜索服务商；不回写画像。
const (
	InsightExploreIntentInterest = "interest"
	InsightExploreIntentGrowth   = "growth"
	InsightExploreIntentBoth     = "both"

	InsightExploreSourceBuiltin = "builtin"
	InsightExploreSourceAI      = "ai"
	InsightExploreSourceCustom  = "custom"

	InsightExploreStatusGenerating = "generating"
	InsightExploreStatusReady      = "ready"
	InsightExploreStatusFailed     = "failed"
	InsightExploreStatusCancelled  = "cancelled"

	InsightExploreStageQueries  = "queries"
	InsightExploreStageSearch   = "search"
	InsightExploreStageGenerate = "generate"
	InsightExploreStageDone     = "done"

	InsightExploreNameMaxRunes        = 20
	InsightExploreDescMaxRunes        = 200
	InsightExploreMaxDirections       = 20
	InsightExploreMaxQueries          = 3
	InsightExploreQueryMaxRunes       = 40
	InsightExploreSearchPerQuery      = 5
	InsightExploreMaxSearchResults    = 12
	InsightExploreSuggestBothInterest = 3
	InsightExploreSuggestBothGrowth   = 2
)

// InsightExploreDirection 是一个探索方向。内置方向首次进入时幂等种入，可编辑、可删除、可恢复。
type InsightExploreDirection struct {
	ID          string         `json:"id"          gorm:"type:varchar(36);primaryKey"`
	TenantID    uint64         `json:"-"           gorm:"column:tenant_id"`
	OwnerID     string         `json:"-"           gorm:"column:owner_id"`
	Name        string         `json:"name"        gorm:"type:varchar(40)"`
	Description string         `json:"description" gorm:"type:text"`
	Intent      string         `json:"intent"      gorm:"type:varchar(16)"`
	Source      string         `json:"source"      gorm:"type:varchar(16)"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `json:"-"           gorm:"index"`
}

// TableName 固定表名。
func (InsightExploreDirection) TableName() string { return "insight_explore_directions" }

// InsightExploreResult 是一次方向探索的结果。历史结果保留，默认展示最新。
type InsightExploreResult struct {
	ID           string     `json:"id"           gorm:"type:varchar(36);primaryKey"`
	TenantID     uint64     `json:"-"            gorm:"column:tenant_id"`
	OwnerID      string     `json:"-"            gorm:"column:owner_id"`
	DirectionID  string     `json:"direction_id" gorm:"column:direction_id"`
	Status       string     `json:"status"       gorm:"type:varchar(16)"`
	Stage        string     `json:"stage"        gorm:"type:varchar(24)"`
	Progress     int        `json:"progress"`
	Web          bool       `json:"web"`
	QueriesJSON  JSON       `json:"-"            gorm:"column:queries_json;type:jsonb"`
	ContentJSON  JSON       `json:"-"            gorm:"column:content_json;type:jsonb"`
	SnapshotJSON JSON       `json:"-"            gorm:"column:snapshot_json;type:jsonb"`
	Error        string     `json:"error"        gorm:"type:text"`
	ModelID      string     `json:"model_id"     gorm:"column:model_id;type:varchar(64)"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	FinishedAt   *time.Time `json:"finished_at"`
}

// TableName 固定表名。
func (InsightExploreResult) TableName() string { return "insight_explore_results" }

// InsightExploreRef 是方向解读引用的依据（画像维度 / 主题报告 / 自我洞悉）。
type InsightExploreRef struct {
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

// InsightExploreSource 是推荐条目的检索来源。
type InsightExploreSource struct {
	Title  string `json:"title"`
	URL    string `json:"url"`
	Domain string `json:"domain"`
	Date   string `json:"date"`
}

// InsightExploreItem 是一条推荐。成长向条目额外带 gap / level / step。
type InsightExploreItem struct {
	Name   string                `json:"name"`
	Cat    string                `json:"cat"`
	Why    string                `json:"why"`
	Link   string                `json:"link,omitempty"`
	Gap    string                `json:"gap,omitempty"`
	Level  string                `json:"level,omitempty"`
	Step   string                `json:"step,omitempty"`
	Source *InsightExploreSource `json:"source,omitempty"`
}

// InsightExploreGroup 是结果内的一组推荐（兴趣共鸣 / 成长挑战）。
type InsightExploreGroup struct {
	Key   string               `json:"key"`
	Title string               `json:"title"`
	Items []InsightExploreItem `json:"items"`
}

// InsightExploreContent 是探索结果的结构化正文。
type InsightExploreContent struct {
	Interpretation string                `json:"interpretation"`
	Refs           []InsightExploreRef   `json:"refs"`
	Groups         []InsightExploreGroup `json:"groups"`
	Tips           []string              `json:"tips"`
	Warnings       []string              `json:"warnings"`
	Resistance     []string              `json:"resistance"`
	Queries        []string              `json:"queries"`
	Count          int                   `json:"count"`
}

// InsightExploreSnapshot 记录生成时的数据快照，用于判断「依据的数据已更新」。
type InsightExploreSnapshot struct {
	ReportsCompleted   int    `json:"reports_completed"`
	ReportsTotal       int    `json:"reports_total"`
	SelfReady          bool   `json:"self_ready"`
	SelfUpdatedAt      string `json:"self_updated_at"`
	ProfileDims        int    `json:"profile_dims"`
	ReportsFingerprint string `json:"reports_fingerprint"`
	SelfFingerprint    string `json:"self_fingerprint"`
	ProfileFingerprint string `json:"profile_fingerprint"`
	Fingerprint        string `json:"fingerprint"`
}

// InsightExploreCompleteness 是页面顶部「数据完整度」。
type InsightExploreCompleteness struct {
	ReportsCompleted int        `json:"reports_completed"`
	ReportsTotal     int        `json:"reports_total"`
	SelfReady        bool       `json:"self_ready"`
	SelfUpdatedAt    *time.Time `json:"self_updated_at"`
	ProfileDims      int        `json:"profile_dims"`
	CanGenerate      bool       `json:"can_generate"`
}

// InsightExploreResultSummary 是结果列表/方向卡片上的摘要，不含正文。
type InsightExploreResultSummary struct {
	ID          string     `json:"id"`
	DirectionID string     `json:"direction_id"`
	Status      string     `json:"status"`
	Stage       string     `json:"stage"`
	Progress    int        `json:"progress"`
	Web         bool       `json:"web"`
	Error       string     `json:"error"`
	Count       int        `json:"count"`
	Queries     []string   `json:"queries"`
	CreatedAt   time.Time  `json:"created_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	Stale       bool       `json:"stale"`
	StaleReason string     `json:"stale_reason"`
}

// InsightExploreResultView 是结果详情。
type InsightExploreResultView struct {
	InsightExploreResultSummary
	Content  *InsightExploreContent  `json:"content"`
	Snapshot *InsightExploreSnapshot `json:"snapshot"`
}

// InsightExploreDirectionView 是方向列表项：附带历史结果数与最新一份摘要。
type InsightExploreDirectionView struct {
	InsightExploreDirection
	ResultsCount int                          `json:"results_count"`
	Latest       *InsightExploreResultSummary `json:"latest"`
}

// InsightExploreOverview 是 GET /explore/overview 的响应。
type InsightExploreOverview struct {
	Completeness InsightExploreCompleteness     `json:"completeness"`
	Directions   []*InsightExploreDirectionView `json:"directions"`
}

// InsightExploreDirectionRequest 新建/更新方向。
type InsightExploreDirectionRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Intent      string `json:"intent"`
}

// InsightExploreGenerateRequest 生成探索结果。
type InsightExploreGenerateRequest struct {
	Web bool `json:"web"`
}

// InsightExploreSuggestRequest AI 推荐方向的请求：兼顾 / 仅兴趣 / 仅成长。
type InsightExploreSuggestRequest struct {
	Scope string `json:"scope"`
}

// InsightExploreCandidate 是 AI 推荐的候选方向，必须用户采纳才创建。
type InsightExploreCandidate struct {
	Name        string   `json:"name"`
	Intent      string   `json:"intent"`
	Description string   `json:"description"`
	Reason      string   `json:"reason"`
	Refs        []string `json:"refs"`
}

// InsightExploreSuggestResponse 是 AI 推荐方向的响应。
type InsightExploreSuggestResponse struct {
	Candidates []InsightExploreCandidate `json:"candidates"`
}
