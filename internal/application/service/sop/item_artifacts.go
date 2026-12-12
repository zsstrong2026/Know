package sop

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// 定时事项产物总览：按执行轮次分组，每组是该轮每个节点产出的文件。
//
// scope=ok（默认）只看成功的轮次，不区分触发方式——手动跑通的一轮同样是「成功轮次」；
// scope=all 放开到该事项的全部轮次（含失败轮次的半成品）。
// 被跳过的轮次不落 run 记录，所以这里天然看不到它们。

// SopItemArtifact 产物行（附带执行节点信息）。
type SopItemArtifact struct {
	ID          string    `json:"id"`
	NodeID      string    `json:"node_id"`
	NodeNo      int       `json:"node_no"`
	NodeName    string    `json:"node_name"`
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	MediaType   string    `json:"media_type"`
	Ext         string    `json:"ext"`
	Size        int64     `json:"size"`
	CreatedAt   time.Time `json:"created_at"`
	KBID        string    `json:"kb_id"`
	KnowledgeID string    `json:"knowledge_id"`
}

// SopItemArtifactRun 一轮执行的产物分组。
type SopItemArtifactRun struct {
	RunID       string            `json:"run_id"`
	Seq         int64             `json:"seq"`
	Status      string            `json:"status"`
	TriggerKind string            `json:"trigger_kind"`
	StartedAt   *time.Time        `json:"started_at"`
	FinishedAt  *time.Time        `json:"finished_at"`
	DurationMs  int64             `json:"duration_ms"`
	Error       string            `json:"error"`
	Artifacts   []SopItemArtifact `json:"artifacts"`
	// WorkspaceDir 该轮的工作区根目录（打包时用来定位文件），不对外暴露。
	WorkspaceDir string `json:"-"`
}

// SopItemArtifactOverview 产物总览：Runs 是当前页的轮次，其余字段是整份统计。
type SopItemArtifactOverview struct {
	Runs      []SopItemArtifactRun `json:"runs"`
	OkRuns    int64                `json:"ok_runs"`
	AllRuns   int64                `json:"all_runs"`
	FileCount int64                `json:"file_count"`
	TotalSize int64                `json:"total_size"`
	LatestAt  *time.Time           `json:"latest_at"`
	Loaded    int                  `json:"loaded"`
	HasMore   bool                 `json:"has_more"`
}

// ArtifactOverview 汇总某事项的产物（scope=ok 只看成功轮次；all 看全部轮次）。
// nodeID/ext/keyword 是产物行级过滤，过滤后没有产物留存的轮次不再返回。
func (s *ItemService) ArtifactOverview(
	ctx context.Context, tenantID uint64, itemID, scope string,
	limit, offset int, nodeID, ext, keyword string,
) (*SopItemArtifactOverview, error) {
	if _, err := s.items.GetByID(ctx, tenantID, itemID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	onlyOk := scope != "all"

	okRuns, err := s.runs.CountRuns(ctx, tenantID, types.SopRunFilter{
		ItemID: itemID, Status: types.SopRunSucceeded,
	})
	if err != nil {
		return nil, err
	}
	allRuns, err := s.runs.CountRuns(ctx, tenantID, types.SopRunFilter{ItemID: itemID})
	if err != nil {
		return nil, err
	}
	stat, err := s.runs.StatItemArtifacts(ctx, tenantID, itemID, onlyOk)
	if err != nil {
		return nil, err
	}

	filter := types.SopRunFilter{ItemID: itemID}
	if onlyOk {
		filter.Status = types.SopRunSucceeded
	}
	page := offset/limit + 1
	runs, err := s.runs.ListRuns(ctx, tenantID, filter, page, limit)
	if err != nil {
		return nil, err
	}

	out := &SopItemArtifactOverview{
		OkRuns: okRuns, AllRuns: allRuns, Runs: make([]SopItemArtifactRun, 0, len(runs)),
		FileCount: stat.FileCount, TotalSize: stat.TotalSize, LatestAt: stat.LatestAt,
		Loaded: offset + len(runs),
	}
	out.HasMore = int64(out.Loaded) < runTotal(onlyOk, okRuns, allRuns)

	kw := strings.ToLower(strings.TrimSpace(keyword))
	for i := range runs {
		run := &runs[i]
		// 序号按「该事项第几次运行」计：总轮次数 - 当前页之前的轮次数，与列表顺序无关。
		grp := SopItemArtifactRun{
			RunID: run.ID, Seq: allRuns - int64(offset+i),
			Status: run.Status, TriggerKind: run.TriggerKind,
			StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
			DurationMs: run.ExecutionDurationMs, Error: run.Error,
			WorkspaceDir: run.WorkspaceDir,
		}
		arts, err := s.runs.ListArtifacts(ctx, tenantID, run.ID)
		if err != nil {
			return nil, err
		}
		nodes := sopNodeIndex(run.WorkflowSnapshot)
		for j := range arts {
			item := buildSopItemArtifact(&arts[j], nodes)
			if nodeID != "" && item.NodeID != nodeID {
				continue
			}
			if ext != "" && item.Ext != strings.ToLower(strings.TrimPrefix(ext, ".")) {
				continue
			}
			if kw != "" && !strings.Contains(strings.ToLower(item.Name), kw) {
				continue
			}
			grp.Artifacts = append(grp.Artifacts, item)
		}
		if len(grp.Artifacts) == 0 {
			continue
		}
		out.Runs = append(out.Runs, grp)
	}
	return out, nil
}

// runTotal 返回当前 scope 下的轮次总数。
func runTotal(onlyOk bool, okRuns, allRuns int64) int64 {
	if onlyOk {
		return okRuns
	}
	return allRuns
}

// sopNodeIndex 把快照节点映射成 id → {序号, 名称}，产物按节点 id 回填展示信息。
func sopNodeIndex(def types.SopDefinition) map[string]struct {
	No   int
	Name string
} {
	idx := make(map[string]struct {
		No   int
		Name string
	}, len(def.Nodes))
	for i := range def.Nodes {
		n := &def.Nodes[i]
		name := n.Name
		if name == "" {
			name = n.ID
		}
		idx[n.ID] = struct {
			No   int
			Name string
		}{No: i + 1, Name: name}
	}
	return idx
}

// buildSopItemArtifact 把仓储产物转成展示行：补节点序号/名称与扩展名。
func buildSopItemArtifact(a *types.SopArtifact, nodes map[string]struct {
	No   int
	Name string
}) SopItemArtifact {
	item := SopItemArtifact{
		ID: a.ID, NodeID: a.NodeID, Name: a.Name, Path: path.Clean(a.Path),
		MediaType: a.MediaType, Size: a.Size, CreatedAt: a.CreatedAt,
		KBID: a.KBID, KnowledgeID: a.KnowledgeID,
		Ext: strings.TrimPrefix(strings.ToLower(path.Ext(a.Name)), "."),
	}
	if n, ok := nodes[a.NodeID]; ok {
		item.NodeNo, item.NodeName = n.No, n.Name
	} else {
		// 快照里找不到节点（历史版本或子流程节点）：退回节点 id，不隐藏该行。
		item.NodeName = a.NodeID
	}
	return item
}
