// profile 包：把记忆 / 洞察 / 行为三类来源投影成结构化画像。
//
// evidence.go 负责证据的收集、稳定指纹与校验。三个要点：
//   - 证据只存指针（id + 摘要），原文永远回查来源表；
//   - 指纹先截窗再排序，窗口外证据变化不触发重算（成本命门）；
//   - 模型输出的 evidence_id 必须全部来自本次输入，任一越界整条丢弃。
package profile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// ProfileEvidenceMax 是单条 facet 保留的证据条数（最新优先）。
const ProfileEvidenceMax = 12

// EvidenceWindow 是一次刷新的证据来源范围。
type EvidenceWindow struct {
	// Since 是来源水位：更早的证据不参与指纹。
	Since time.Time
	Limit int
}

// MemoryRef 是记忆来源的窄摘要。
type MemoryRef struct {
	ID         string
	Kind       string
	Topic      string
	Content    string
	Importance int
	UpdatedAt  time.Time
}

// InsightRef 是洞察报告的窄摘要。
type InsightRef struct {
	ID      string
	ThemeID string
	Title   string
	Summary string
	At      time.Time
}

// ProactiveSources 是画像刷新所需的来源集合（窄接口，便于测试替身）。
type ProactiveSources interface {
	// MemoryItemsSince 取该用户在水位之后的活跃记忆。
	MemoryItemsSince(ctx context.Context, tenantID uint64, ownerID string, since time.Time, limit int) ([]MemoryRef, error)
	// InsightReportsSince 取水位之后生成的洞察报告摘要。
	InsightReportsSince(ctx context.Context, tenantID uint64, ownerID string, since time.Time, limit int) ([]InsightRef, error)
	// BehaviorEventsSince 取水位之后的行为事件（待办完成/拖延、SOP 终态等）。
	// 未接线时返回空即可，画像仍能从记忆与洞察产出核心 facet。
	BehaviorEventsSince(ctx context.Context, tenantID uint64, ownerID string, since time.Time, limit int) ([]types.ProfileEvidence, error)
}

// collectEvidence 按 facet 的域从三源收集证据指针。
//
// 域与来源的对应关系（与 spec §4 的目录保持一致）：
//   - person / work：记忆（profile/preference/interest/fact/task）+ 洞察（trait.* / persona.*）+ 行为
//   - resource：记忆（工具/资源类 fact）+ 行为（doc affinity 已在 MemoryRef 侧体现）
func collectEvidence(
	ctx context.Context, src ProactiveSources,
	tenantID uint64, ownerID string, spec types.ProfileFacetSpec, win EvidenceWindow,
) ([]types.ProfileEvidence, error) {
	if src == nil {
		return nil, nil
	}
	limit := win.Limit
	if limit <= 0 {
		limit = 50
	}

	var out []types.ProfileEvidence

	mems, err := src.MemoryItemsSince(ctx, tenantID, ownerID, win.Since, limit)
	if err != nil {
		return nil, err
	}
	for _, m := range mems {
		// 只收与该 facet 相关的记忆：避免每条 facet 都吃到全量记忆，
		// 否则「证据没变」永远不成立，成本控制失效。
		if !memoryRelevantToFacet(spec, m) {
			continue
		}
		out = append(out, types.ProfileEvidence{
			Type: "memory", ID: m.ID, Topic: m.Topic, At: m.UpdatedAt,
		})
	}

	// 洞察只对「人」与「事」域的稳定特征有贡献，物域不读。
	if insightRelevantToFacet(spec) {
		reports, err := src.InsightReportsSince(ctx, tenantID, ownerID, win.Since, limit)
		if err != nil {
			return nil, err
		}
		for _, r := range reports {
			out = append(out, types.ProfileEvidence{
				Type: "insight", ID: r.ID, Theme: r.ThemeID, At: r.At,
			})
		}
	}

	behav, err := src.BehaviorEventsSince(ctx, tenantID, ownerID, win.Since, limit)
	if err != nil {
		return nil, err
	}
	for _, b := range behav {
		if behaviorRelevantToFacet(spec, b) {
			out = append(out, b)
		}
	}

	return trimEvidence(out), nil
}

// memoryRelevantToFacet 判断一条记忆是否属于该 facet 的取材范围。
// 规则刻意简单（域 + 关键词），宁可漏收也不重复供给：
// 记忆的 kind/topic 与 facet 的语义对不上就不收，避免「全量记忆喂给每个 facet」。
func memoryRelevantToFacet(spec types.ProfileFacetSpec, m MemoryRef) bool {
	// 物域只看工具/资源类记忆。
	if spec.Domain == types.ProfileDomainResource {
		return strings.Contains(spec.Key, "resource.") &&
			(m.Kind == types.MemoryKindFact || m.Kind == types.MemoryKindPreference)
	}
	switch spec.Key {
	case "identity.role", "identity.expertise":
		return m.Kind == types.MemoryKindProfile || m.Kind == types.MemoryKindInterest
	case "trait.communication":
		return m.Kind == types.MemoryKindPreference
	case "trait.decision", "trait.work_style", "task.pattern":
		return m.Kind == types.MemoryKindProfile || m.Kind == types.MemoryKindPreference || m.Kind == types.MemoryKindTask
	case "habit.schedule", "habit.response", "work.recurring", "task.procrastination":
		return m.Kind == types.MemoryKindTask || m.Kind == types.MemoryKindFact
	case "persona.personality":
		return m.Kind == types.MemoryKindProfile
	case "relation.collaborators":
		return m.Kind == types.MemoryKindFact
	case "focus.current", "focus.long_term":
		return m.Kind == types.MemoryKindInterest || m.Kind == types.MemoryKindTask
	case "pref.workflow":
		return m.Kind == types.MemoryKindPreference
	default:
		return false
	}
}

// insightRelevantToFacet 报告洞察是否对该 facet 有价值（仅稳定特征）。
func insightRelevantToFacet(spec types.ProfileFacetSpec) bool {
	if spec.Domain != types.ProfileDomainPerson && spec.Domain != types.ProfileDomainWork {
		return false
	}
	switch spec.Key {
	case "trait.decision", "trait.work_style", "persona.personality", "task.pattern", "pref.workflow":
		return true
	default:
		return false
	}
}

// behaviorRelevantToFacet 报告行为事件是否对该 facet 有价值。
func behaviorRelevantToFacet(spec types.ProfileFacetSpec, b types.ProfileEvidence) bool {
	switch spec.Key {
	case "task.procrastination", "task.pattern", "habit.response":
		return b.Type == "behavior"
	case "work.recurring":
		return b.Type == "behavior" && b.Kind == "sop_finished"
	case "resource.knowledge":
		return b.Type == "behavior" && b.Kind == "doc_affinity"
	default:
		return false
	}
}

// trimEvidence 按时间倒序截取前 ProfileEvidenceMax 条。
func trimEvidence(ev []types.ProfileEvidence) []types.ProfileEvidence {
	if len(ev) <= ProfileEvidenceMax {
		return ev
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].At.After(ev[j].At) })
	return ev[:ProfileEvidenceMax]
}

// evidenceFingerprint 对证据指针集合做稳定哈希：先截窗（最新 N 条），
// 再按 Type+ID 排序后拼接。窗口外证据变化不改变指纹。
func evidenceFingerprint(ev []types.ProfileEvidence) string {
	window := trimEvidence(append([]types.ProfileEvidence(nil), ev...))

	keys := make([]string, 0, len(window))
	for _, e := range window {
		keys = append(keys, e.Type+"\x00"+e.ID)
	}
	sort.Strings(keys)

	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// validateEvidenceIDs 校验模型输出的 evidence_id 全部来自本次输入。
// 返回通过校验的 id（已剔除重复）；任一越界即 valid=false。
func validateEvidenceIDs(output []string, provided []types.ProfileEvidence) (ids []string, valid bool) {
	known := make(map[string]struct{}, len(provided))
	for _, p := range provided {
		known[p.ID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(output))
	for _, id := range output {
		if _, ok := known[id]; !ok {
			return nil, false
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, true
}

// filterEvidenceByIDs 按校验后的 id 重建证据列表（保持原顺序）。
func filterEvidenceByIDs(provided []types.ProfileEvidence, ids []string) []types.ProfileEvidence {
	keep := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		keep[id] = struct{}{}
	}
	out := make([]types.ProfileEvidence, 0, len(ids))
	for _, p := range provided {
		if _, ok := keep[p.ID]; ok {
			out = append(out, p)
		}
	}
	return out
}

// evidenceForFacet 按校验后的 id 组装该 facet 的证据列表：
// 优先取本 facet 的候选证据，本 facet 没有的（来自同批其它来源）用全局池补足。
// 这样既保留「本 facet 相关性」的展示语义，又不因模型跨 facet 引用而丢失证据。
func evidenceForFacet(facetEv, allEv []types.ProfileEvidence, ids []string) []types.ProfileEvidence {
	keep := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		keep[id] = struct{}{}
	}
	out := make([]types.ProfileEvidence, 0, len(ids))
	used := make(map[string]struct{}, len(ids))
	for _, p := range facetEv {
		if _, ok := keep[p.ID]; ok {
			out = append(out, p)
			used[p.ID] = struct{}{}
		}
	}
	for _, p := range allEv {
		if _, ok := keep[p.ID]; !ok {
			continue
		}
		if _, done := used[p.ID]; done {
			continue
		}
		out = append(out, p)
		used[p.ID] = struct{}{}
	}
	return out
}
