package types

import (
	"strings"
	"time"
)

// 画像域：人 / 事 / 物。
const (
	ProfileDomainPerson   = "person"
	ProfileDomainWork     = "work"
	ProfileDomainResource = "resource"
)

// 画像 facet 状态。archived 表示被新值取代（supersede），行仍在但不参与读取。
const (
	ProfileStatusActive   = "active"
	ProfileStatusPending  = "pending"
	ProfileStatusArchived = "archived"
)

// 画像 facet 的最近贡献来源。
const (
	ProfileOriginMemory   = "memory"
	ProfileOriginInsight  = "insight"
	ProfileOriginBehavior = "behavior"
	// ProfileOriginManual 表示用户手改过：刷新不得覆盖其 value。
	ProfileOriginManual = "manual"
)

// 置信度分层：>= active 直接可用；[discard, active) 进待确认；< discard 丢弃。
const (
	ProfileConfidenceActive  = 0.75
	ProfileConfidenceDiscard = 0.40
)

// ProfileFacetStatusFor 把置信度映射到状态；返回空串表示不落库。
func ProfileFacetStatusFor(confidence float64) string {
	switch {
	case confidence >= ProfileConfidenceActive:
		return ProfileStatusActive
	case confidence >= ProfileConfidenceDiscard:
		return ProfileStatusPending
	default:
		return ""
	}
}

// ProfileEvidence 是一条证据指针：只存 id，不存原文。
// 原文永远在 memory_items / insight_reports / 业务表里，画像只做投影。
type ProfileEvidence struct {
	Type  string    `json:"type"`            // memory | insight | behavior
	ID    string    `json:"id"`              // 来源主键
	Topic string    `json:"topic,omitempty"` // memory 的可读主题
	Theme string    `json:"theme,omitempty"` // insight 的主题 id
	Kind  string    `json:"kind,omitempty"`  // behavior: todo_done / sop_finished / ...
	Ref   string    `json:"ref,omitempty"`   // behavior 的业务 id
	At    time.Time `json:"at"`
	// Summary 是刷新时临时填写的证据摘要（记忆正文 / 洞察标题），只用于组装提示词。
	// 不落库（json:"-"），落库的仍然只是指针，展示时按需回查来源表。
	Summary string `json:"-"`
	// Weight 只用于「每 facet 取哪 12 条证据」的排序（记忆重要性），同样不落库。
	Weight int `json:"-"`
}

// ProfileFacet 是一份结构化画像条目。
type ProfileFacet struct {
	ID       string `json:"id"          gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id"   gorm:"column:tenant_id;not null;index:idx_profile_owner,priority:1"`
	OwnerID  string `json:"owner_id"    gorm:"column:owner_id;type:varchar(36);not null;index:idx_profile_owner,priority:2"`
	Domain   string `json:"domain"      gorm:"column:domain;type:varchar(16);not null;index:idx_profile_owner,priority:3"`
	Key      string `json:"key"         gorm:"column:facet_key;type:varchar(64);not null"`
	// Label 是自定义条目的名称（仅 custom.* 有值）；AI 采集条目留空，名称取自目录。
	Label      string            `json:"label"       gorm:"column:label;type:varchar(32);not null;default:''"`
	Value      JSON              `json:"value"       gorm:"column:value_text;type:text;not null"`
	Confidence float64           `json:"confidence" gorm:"not null;default:0"`
	Status     string            `json:"status"      gorm:"type:varchar(16);not null;default:'pending';index:idx_profile_owner,priority:4"`
	Evidence   []ProfileEvidence `json:"evidence" gorm:"column:evidence_json;type:jsonb;not null;serializer:json"`
	// EvidenceFingerprint 是证据指针集合的稳定哈希；刷新时用来判断是否需要重算。
	EvidenceFingerprint string     `json:"evidence_fingerprint" gorm:"column:evidence_fingerprint;type:varchar(64);not null;default:''"`
	UpdatedFrom         string     `json:"updated_from"         gorm:"column:updated_from;type:varchar(16);not null;default:''"`
	ValidFrom           time.Time  `json:"valid_from"           gorm:"column:valid_from;not null"`
	InvalidAt           *time.Time `json:"invalid_at"           gorm:"column:invalid_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func (ProfileFacet) TableName() string { return "user_profile_facets" }

// ProfileRefreshState 是增量刷新状态：dirty 合并多源变化，inflight 防并发。
type ProfileRefreshState struct {
	ID               string     `json:"id"                gorm:"type:varchar(36);primaryKey"`
	TenantID         uint64     `json:"tenant_id"         gorm:"column:tenant_id;not null;index:idx_profile_refresh_dirty,priority:2"`
	OwnerID          string     `json:"owner_id"          gorm:"column:owner_id;type:varchar(36);not null"`
	Source           string     `json:"source"            gorm:"type:varchar(16);not null"`
	Dirty            bool       `json:"dirty"             gorm:"not null;default:false;index:idx_profile_refresh_dirty,priority:1"`
	LastRefreshAt    *time.Time `json:"last_refresh_at"   gorm:"column:last_refresh_at"`
	LastSourceCursor string     `json:"last_source_cursor" gorm:"column:last_source_cursor;type:varchar(64);not null;default:''"`
	InflightAt       *time.Time `json:"inflight_at"       gorm:"column:inflight_at;index:idx_profile_refresh_dirty,priority:3"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (ProfileRefreshState) TableName() string { return "user_profile_refresh_state" }

// ProfileFacetSpec 描述目录里的一条可采集维度。
type ProfileFacetSpec struct {
	Key        string
	Name       string
	Domain     string
	ValueShape string // text | list | struct
}

// ProfileFacetCatalog 是唯一允许产出的维度白名单。
// 「不收录」的维度在机制上写不进来：不在本表 → 提取输出整条丢弃。
var ProfileFacetCatalog = []ProfileFacetSpec{
	// 人
	{Key: "identity.role", Name: "角色与职责", Domain: ProfileDomainPerson, ValueShape: "text"},
	{Key: "identity.expertise", Name: "专业领域", Domain: ProfileDomainPerson, ValueShape: "list"},
	{Key: "trait.communication", Name: "沟通偏好", Domain: ProfileDomainPerson, ValueShape: "text"},
	{Key: "trait.decision", Name: "决策风格", Domain: ProfileDomainPerson, ValueShape: "text"},
	{Key: "trait.work_style", Name: "工作方式", Domain: ProfileDomainPerson, ValueShape: "text"},
	{Key: "habit.schedule", Name: "作息与节奏", Domain: ProfileDomainPerson, ValueShape: "struct"},
	{Key: "habit.response", Name: "响应习惯", Domain: ProfileDomainPerson, ValueShape: "struct"},
	{Key: "persona.personality", Name: "性格倾向", Domain: ProfileDomainPerson, ValueShape: "text"},
	// 兴趣与生活：收录爱好、宠物、生日、居住环境、饮食偏好等生活类信息（语音对话里常聊到）。
	{Key: "persona.interests", Name: "兴趣与生活", Domain: ProfileDomainPerson, ValueShape: "list"},
	{Key: "relation.collaborators", Name: "协作关系", Domain: ProfileDomainPerson, ValueShape: "list"},
	// 事
	{Key: "focus.current", Name: "当前主线", Domain: ProfileDomainWork, ValueShape: "list"},
	{Key: "focus.long_term", Name: "长期方向", Domain: ProfileDomainWork, ValueShape: "list"},
	{Key: "task.pattern", Name: "做事模式", Domain: ProfileDomainWork, ValueShape: "text"},
	{Key: "task.procrastination", Name: "拖延倾向", Domain: ProfileDomainWork, ValueShape: "struct"},
	{Key: "work.recurring", Name: "周期性事务", Domain: ProfileDomainWork, ValueShape: "list"},
	{Key: "pref.workflow", Name: "流程偏好", Domain: ProfileDomainWork, ValueShape: "text"},
	// 物
	{Key: "resource.tools", Name: "在用工具与系统", Domain: ProfileDomainResource, ValueShape: "list"},
	{Key: "resource.assets", Name: "可支配资源", Domain: ProfileDomainResource, ValueShape: "list"},
	{Key: "resource.knowledge", Name: "常用资料", Domain: ProfileDomainResource, ValueShape: "list"},
	{Key: "resource.constraints", Name: "资源约束", Domain: ProfileDomainResource, ValueShape: "list"},
}

var profileFacetIndex = func() map[string]ProfileFacetSpec {
	m := make(map[string]ProfileFacetSpec, len(ProfileFacetCatalog))
	for _, s := range ProfileFacetCatalog {
		m[s.Key] = s
	}
	return m
}()

// LookupFacetSpec 按 key 取白名单定义；不存在的 key 返回 false。
func LookupFacetSpec(key string) (ProfileFacetSpec, bool) {
	s, ok := profileFacetIndex[key]
	return s, ok
}

// ProfileFacetsByDomain 返回某域的全部 spec，顺序与目录一致。
func ProfileFacetsByDomain(domain string) []ProfileFacetSpec {
	out := make([]ProfileFacetSpec, 0, len(ProfileFacetCatalog))
	for _, s := range ProfileFacetCatalog {
		if s.Domain == domain {
			out = append(out, s)
		}
	}
	return out
}

// ProfileDomainValid 报告域是否合法。
func ProfileDomainValid(domain string) bool {
	switch domain {
	case ProfileDomainPerson, ProfileDomainWork, ProfileDomainResource:
		return true
	default:
		return false
	}
}

// 自定义画像：用户手填的条目，key 固定 custom.<uuid>，名称存 label 列。
// 刷新只写目录内 key，因此自定义条目不会被覆盖或归档。
const (
	ProfileCustomKeyPrefix     = "custom."
	ProfileCustomNameMaxRunes  = 20  // 名称字数上限
	ProfileCustomValueMaxRunes = 200 // 内容字数上限
)

// IsCustomFacetKey 报告 facet key 是否属于用户自定义条目。
func IsCustomFacetKey(key string) bool {
	return strings.HasPrefix(key, ProfileCustomKeyPrefix)
}
