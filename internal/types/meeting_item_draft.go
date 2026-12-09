package types

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---- 会议室 → SOP 事项草稿 ----

// 草稿状态：draft 待确认 / synced 已同步为事项 / discarded 已作废。
const (
	MeetingItemDraftStatusDraft     = "draft"
	MeetingItemDraftStatusSynced    = "synced"
	MeetingItemDraftStatusDiscarded = "discarded"
)

// 会议来源锚点类型：目前只支持从 SOP 事项发起会议。
const (
	MeetingSourceKindSopItem = "sop_item"
)

// 同步模式：create 只建事项 / backfill 只回填来源事项 / both 两者都做。
const (
	MeetingItemSyncModeCreate   = "create"
	MeetingItemSyncModeBackfill = "backfill"
	MeetingItemSyncModeBoth     = "both"
)

// MeetingItemDraft 会议产出的事项草稿（结构化产物）。
//
// 同一房间可多次「整理为事项」，每次是一个 batch；展示与同步都以最新 batch 为准。
// 已同步的行不删除，保留 item_id 作为回链与重复同步的幂等依据。
type MeetingItemDraft struct {
	ID            string `gorm:"type:varchar(36);primaryKey" json:"id"`
	TenantID      uint64 `gorm:"index" json:"-"`
	MeetingRoomID string `gorm:"type:varchar(36);index" json:"meeting_room_id"`
	// BatchNo 整理批次（房间内递增），同一批次内 seq 唯一。
	BatchNo int `gorm:"default:1" json:"batch_no"`
	// Seq 批次内序号（从 1 开始），ParentSeq 指向同一批次内的父项序号，0 表示顶层。
	Seq         int    `gorm:"default:0" json:"seq"`
	Title       string `gorm:"type:varchar(500)" json:"title"`
	Description string `gorm:"type:text" json:"description"`
	Kind        string `gorm:"type:varchar(16);default:requirement" json:"kind"`
	Priority    string `gorm:"type:varchar(4);default:P2" json:"priority"`
	Owner       string `gorm:"type:varchar(200)" json:"owner"`
	// Acceptance 验收标准 / 完成定义（落库时拼进事项描述），便于直接流转。
	Acceptance string `gorm:"type:text" json:"acceptance"`
	ParentSeq  int    `gorm:"default:0" json:"parent_seq"`
	Status     string `gorm:"type:varchar(16);default:draft" json:"status"`
	// ProjectID/ItemID 同步后回填：目标项目与建成的事项 ID。
	ProjectID string     `gorm:"type:varchar(36)" json:"project_id"`
	ItemID    string     `gorm:"type:varchar(36)" json:"item_id"`
	SyncedBy  string     `gorm:"type:varchar(36)" json:"synced_by"`
	SyncedAt  *time.Time `json:"synced_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (MeetingItemDraft) TableName() string { return "meeting_item_drafts" }

func (d *MeetingItemDraft) BeforeCreate(_ *gorm.DB) error {
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	now := time.Now()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	if d.UpdatedAt.IsZero() {
		d.UpdatedAt = now
	}
	if d.Kind == "" {
		d.Kind = "requirement"
	}
	if d.Priority == "" {
		d.Priority = "P2"
	}
	if d.Status == "" {
		d.Status = MeetingItemDraftStatusDraft
	}
	return nil
}

// MeetingItemDraftSpec 是主持人输出的单条草稿（不落库，落库前由服务端归一与校验）。
type MeetingItemDraftSpec struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
	Priority    string `json:"priority"`
	Owner       string `json:"owner"`
	Acceptance  string `json:"acceptance"`
	ParentSeq   int    `json:"parent_seq"`
}

// NormalizeMeetingItemDraftSpecs 归一模型输出：去空标题、裁剪字段、限制条数与层级。
//
// 层级规则与 SOP 事项一致（只允许两级）：ParentSeq 必须指向本批更早的顶层项，
// 否则按顶层处理，避免出现孤儿或三级结构。
func NormalizeMeetingItemDraftSpecs(specs []MeetingItemDraftSpec) []MeetingItemDraftSpec {
	const maxDrafts = 20
	out := make([]MeetingItemDraftSpec, 0, len(specs))
	topSeqs := map[int]bool{}
	for _, s := range specs {
		title := strings.TrimSpace(s.Title)
		if title == "" {
			continue
		}
		if len([]rune(title)) > 200 {
			title = string([]rune(title)[:200])
		}
		spec := MeetingItemDraftSpec{
			Title:       title,
			Description: strings.TrimSpace(s.Description),
			Kind:        strings.TrimSpace(s.Kind),
			Priority:    strings.TrimSpace(s.Priority),
			Owner:       strings.TrimSpace(s.Owner),
			Acceptance:  strings.TrimSpace(s.Acceptance),
		}
		if spec.Kind == "" {
			spec.Kind = "requirement"
		}
		switch spec.Priority {
		case "P0", "P1", "P2", "P3":
		default:
			spec.Priority = "P2"
		}
		seq := len(out) + 1
		if s.ParentSeq > 0 && s.ParentSeq < seq && topSeqs[s.ParentSeq] {
			spec.ParentSeq = s.ParentSeq
		} else {
			spec.ParentSeq = 0
			topSeqs[seq] = true
		}
		out = append(out, spec)
		if len(out) >= maxDrafts {
			break
		}
	}
	return out
}

// MeetingItemDraftUpdate 草稿可编辑字段（指针区分「未传」与「置空」）。
type MeetingItemDraftUpdate struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Kind        *string `json:"kind"`
	Priority    *string `json:"priority"`
	Owner       *string `json:"owner"`
	Acceptance  *string `json:"acceptance"`
	ParentSeq   *int    `json:"parent_seq"`
}

// MeetingItemSyncInput 草稿同步入参：单批次单项目（同一会议可多次同步到不同项目）。
type MeetingItemSyncInput struct {
	ProjectID string `json:"project_id"`
	// DraftIDs 为空表示同步最新批次内全部未同步草稿。
	DraftIDs []string `json:"draft_ids"`
	// ParentItemID 可选：把顶层草稿挂到该事项下（A 场景「回填原事项 + 拆子事项」）。
	// 必须与目标项目同项目，且自身是顶层事项（保持两级结构）。
	ParentItemID string `json:"parent_item_id"`
	// Mode create / backfill / both；空值按 create。
	Mode string `json:"mode"`
}

// MeetingItemSyncResult 同步结果：新建事项、回填的事项、因已同步而跳过的草稿。
type MeetingItemSyncResult struct {
	Items            []*SopItem `json:"items"`
	BackfilledItemID string     `json:"backfilled_item_id"`
	SkippedDraftIDs  []string   `json:"skipped_draft_ids"`
}
