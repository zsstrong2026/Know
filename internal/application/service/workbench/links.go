// 反向链接服务层（P4-2「页内提及」+ 显式双链一期）。
//
// 关键取舍：链接与标题索引都是**派生数据**——解析/校验失败只记日志，绝不让保存失败；
// 它们跟随每次内容保存增量重算，不需要独立的维护入口。
package workbench

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// ListBacklinks 谁引用了某个条目（显式链接在前、提及在后）。
func (s *Service) ListBacklinks(ctx context.Context, itemID string) ([]*types.WorkbenchBacklink, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	// 先校验条目归属：否则拿别人的 item id 也能问出「谁引用了它」
	if _, err := s.repo.GetItemMeta(ctx, tenantID, ownerID, itemID); err != nil {
		return nil, mapItemError(err)
	}
	return s.repo.ListBacklinks(ctx, tenantID, ownerID, itemID, types.WorkbenchBacklinksMaxLimit)
}

// syncItemLinks 保存成功后重算该条目的引用关系。
//
// 两类链接分开覆盖，互不影响：
//   - 显式链接：仅当 linksEnabled 且 req.Links != nil 时重算（nil 表示旧客户端不改、[] 表示清空）；
//     逐条校验、去重、按正文顺序截断，目标校验失败静默丢弃；
//   - 自动提及：沿用「正文出现标题即算引用」，剔除已被显式链接覆盖的目标（去重）。
//
// 任何失败都只记日志——反向链接可以下次保存再补，用户的保存不能因为派生数据失败而失败。
func (s *Service) syncItemLinks(
	ctx context.Context, tenantID uint64, ownerID, itemID string,
	req types.SaveWorkbenchContentRequest, linksEnabled bool,
) {
	explicitIDs := make(map[string]bool)

	// 1) 显式链接（只有客户端显式上报才重写；nil 保留既有行）
	if linksEnabled && req.Links != nil {
		accepted, ok := s.validateExplicitLinks(ctx, tenantID, ownerID, req.Links)
		if ok {
			for _, target := range accepted {
				explicitIDs[target.TargetID] = true
			}
			if err := s.repo.ReplaceLinksByKind(
				ctx, tenantID, ownerID, itemID, types.WorkbenchLinkKindExplicit, accepted,
			); err != nil {
				logger.Warnf(ctx, "workbench explicit links: replace failed for item %s: %v", itemID, err)
			}
		}
	}

	// 2) 自动提及：沿用既有口径，剔除与显式链接重复的目标
	mentionTargets := s.buildMentionTargets(ctx, tenantID, ownerID, itemID, req.TextContent, explicitIDs)
	if mentionTargets == nil {
		// 提及扫描失败：保持既有提及行，不影响保存
		return
	}
	if err := s.repo.ReplaceLinksByKind(
		ctx, tenantID, ownerID, itemID, types.WorkbenchLinkKindMention, mentionTargets,
	); err != nil {
		logger.Warnf(ctx, "workbench backlink: replace mention links failed for item %s: %v", itemID, err)
	}
}

// validateExplicitLinks 过滤非法链接、去重、校验目标归属并按上限截断。
// 返回可直接落库的 explicit 目标列表（保持正文出现顺序）与是否成功。
// 目标校验查询失败时 ok=false：调用方保留既有显式链接行，不清空。
func (s *Service) validateExplicitLinks(
	ctx context.Context, tenantID uint64, ownerID string, raw []types.WorkbenchExplicitLink,
) ([]types.WorkbenchLinkTarget, bool) {
	type dedupeKey struct {
		sourceBlockID, targetID, anchorType, anchorID string
	}
	filtered := make([]types.WorkbenchExplicitLink, 0, len(raw))
	seenKeys := make(map[dedupeKey]bool, len(raw))
	targetOrder := make([]string, 0, len(raw))
	targetSeen := make(map[string]bool, len(raw))

	for _, link := range raw {
		link.SourceBlockID = strings.TrimSpace(link.SourceBlockID)
		link.TargetItemID = strings.TrimSpace(link.TargetItemID)
		link.AnchorID = strings.TrimSpace(link.AnchorID)
		if !link.Valid() {
			continue
		}
		key := dedupeKey{link.SourceBlockID, link.TargetItemID, link.AnchorType, link.AnchorID}
		if seenKeys[key] {
			continue
		}
		seenKeys[key] = true
		filtered = append(filtered, link)
		if !targetSeen[link.TargetItemID] {
			targetSeen[link.TargetItemID] = true
			targetOrder = append(targetOrder, link.TargetItemID)
		}
		if len(filtered) >= types.WorkbenchExplicitLinksMax {
			break
		}
	}
	if len(filtered) == 0 {
		return []types.WorkbenchLinkTarget{}, true
	}

	// 目标归属/存在性批量校验：查不到的目标静默丢弃（不阻塞保存）
	active, err := s.repo.ListActiveItemIDs(ctx, tenantID, ownerID, targetOrder)
	if err != nil {
		logger.Warnf(ctx, "workbench explicit links: target validation failed: %v", err)
		return nil, false
	}
	activeSet := make(map[string]bool, len(active))
	for _, id := range active {
		activeSet[id] = true
	}

	out := make([]types.WorkbenchLinkTarget, 0, len(filtered))
	for _, link := range filtered {
		if !activeSet[link.TargetItemID] {
			continue
		}
		out = append(out, types.WorkbenchLinkTarget{
			TargetType:     types.WorkbenchLinkTargetItem,
			TargetID:       link.TargetItemID,
			LinkKind:       types.WorkbenchLinkKindExplicit,
			SourceBlockID:  link.SourceBlockID,
			AnchorType:     link.AnchorType,
			AnchorID:       link.AnchorID,
			ContextSnippet: types.TruncateWorkbenchLinkContext(link.Context),
		})
	}
	return out, true
}

// buildMentionTargets 计算自动提及目标；返回 nil 表示扫描失败（调用方应保留既有提及行）。
func (s *Service) buildMentionTargets(
	ctx context.Context, tenantID uint64, ownerID, itemID, text string,
	explicitIDs map[string]bool,
) []types.WorkbenchLinkTarget {
	if text == "" {
		return []types.WorkbenchLinkTarget{}
	}
	mentioned, err := s.repo.ListItemIDsMentioning(
		ctx, tenantID, ownerID, itemID, text, types.WorkbenchItemMentionsLimit,
	)
	if err != nil {
		logger.Warnf(ctx, "workbench backlink: mention scan failed for item %s: %v", itemID, err)
		return nil
	}
	targets := make([]types.WorkbenchLinkTarget, 0, len(mentioned))
	for _, id := range mentioned {
		if explicitIDs[id] {
			continue // 同一目标已在「链接」组出现，不在「提及」组重复
		}
		targets = append(targets, types.WorkbenchLinkTarget{
			TargetType: types.WorkbenchLinkTargetItem,
			TargetID:   id,
			LinkKind:   types.WorkbenchLinkKindMention,
		})
	}
	return targets
}

// ResolveLinks 批量解析链接目标与标题锚点（编辑器渲染 reference 节点、[[ 选择器共用）。
//
// 约束：
//   - 只解析当前用户自己的条目，越权与不存在同样返回 exists=false（不泄露标题）；
//   - item_ids / anchors[].item_id / include_headings_for 合并去重后最多解析 100 个；
//   - include_headings_for 最多 10 个条目，命中时附带其 heading_index 的全部标题；
//   - 目标 heading_index 缺失或 JSON 损坏按空索引处理，不报错。
func (s *Service) ResolveLinks(
	ctx context.Context, req types.ResolveWorkbenchLinksRequest,
) (*types.ResolveWorkbenchLinksResult, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}

	// 收集去重后的待解析 ID（保持首次出现顺序：item_ids → anchors → include_headings_for）
	order := make([]string, 0, len(req.ItemIDs)+len(req.Anchors))
	seen := make(map[string]bool)
	addID := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] || len(order) >= types.WorkbenchLinkResolveMax {
			return
		}
		seen[id] = true
		order = append(order, id)
	}
	for _, id := range req.ItemIDs {
		addID(id)
	}
	for _, anchor := range req.Anchors {
		addID(anchor.ItemID)
	}
	for _, id := range req.IncludeHeadingsFor {
		addID(id)
	}

	includeHeadings := make(map[string]bool)
	for _, id := range req.IncludeHeadingsFor {
		id = strings.TrimSpace(id)
		if id == "" || includeHeadings[id] {
			continue
		}
		if len(includeHeadings) >= types.WorkbenchResolveIncludeHeadingsMax {
			break
		}
		includeHeadings[id] = true
	}

	result := &types.ResolveWorkbenchLinksResult{
		Items:   make([]types.ResolvedWorkbenchLinkItem, 0, len(order)),
		Anchors: make([]types.ResolvedWorkbenchAnchor, 0, len(req.Anchors)),
	}
	if len(order) == 0 {
		return result, nil
	}

	summaries, err := s.repo.ListActiveItemSummaries(ctx, tenantID, ownerID, order)
	if err != nil {
		return nil, err
	}
	active := make(map[string]*types.WorkbenchItem, len(summaries))
	activeIDs := make([]string, 0, len(summaries))
	for _, item := range summaries {
		active[item.ID] = item
		activeIDs = append(activeIDs, item.ID)
	}

	// 只有存在锚点或标题列表需求时才需要读 heading_index
	indexes := map[string]string{}
	if len(req.Anchors) > 0 || len(includeHeadings) > 0 {
		indexes, err = s.repo.ListItemHeadingIndexes(ctx, tenantID, ownerID, activeIDs)
		if err != nil {
			logger.Warnf(ctx, "workbench link resolve: load heading index failed: %v", err)
			indexes = map[string]string{} // 解析失败降级为无标题索引，不阻断目标解析
		}
	}
	headingsByItem := make(map[string][]types.WorkbenchHeadingRef, len(indexes))
	for id, raw := range indexes {
		headingsByItem[id] = parseWorkbenchHeadingIndex(raw)
	}

	for _, id := range order {
		item, ok := active[id]
		if !ok {
			result.Items = append(result.Items, types.ResolvedWorkbenchLinkItem{ID: id, Exists: false})
			continue
		}
		resolved := types.ResolvedWorkbenchLinkItem{
			ID: id, Title: item.Title, Kind: item.Kind, Exists: true,
		}
		if includeHeadings[id] {
			headings := headingsByItem[id]
			if headings == nil {
				headings = []types.WorkbenchHeadingRef{}
			}
			resolved.Headings = headings
		}
		result.Items = append(result.Items, resolved)
	}

	for _, anchor := range req.Anchors {
		itemID := strings.TrimSpace(anchor.ItemID)
		anchorID := strings.TrimSpace(anchor.AnchorID)
		resolved := types.ResolvedWorkbenchAnchor{ItemID: itemID, AnchorID: anchorID}
		if _, ok := active[itemID]; ok && anchorID != "" {
			for _, heading := range headingsByItem[itemID] {
				if heading.ID == anchorID {
					resolved.Exists = true
					resolved.Title = heading.Text
					break
				}
			}
		}
		result.Anchors = append(result.Anchors, resolved)
	}
	return result, nil
}

// parseWorkbenchHeadingIndex 容错解析 heading_index JSON；损坏/空值返回空切片。
func parseWorkbenchHeadingIndex(raw string) []types.WorkbenchHeadingRef {
	if strings.TrimSpace(raw) == "" {
		return []types.WorkbenchHeadingRef{}
	}
	out := make([]types.WorkbenchHeadingRef, 0)
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []types.WorkbenchHeadingRef{}
	}
	return out
}

// syncHeadingIndex 写入本文档标题索引（派生数据）。
// req.Headings 为 nil 时调用方不会调用；空数组覆盖为空索引。
func (s *Service) syncHeadingIndex(
	ctx context.Context, tenantID uint64, ownerID, itemID string, headings []types.WorkbenchHeadingRef,
) {
	normalized := make([]types.WorkbenchHeadingRef, 0, len(headings))
	for _, h := range headings {
		id := strings.TrimSpace(h.ID)
		if id == "" {
			continue
		}
		text := strings.TrimSpace(h.Text)
		if runes := []rune(text); len(runes) > types.WorkbenchHeadingTitleMaxRunes {
			text = string(runes[:types.WorkbenchHeadingTitleMaxRunes])
		}
		normalized = append(normalized, types.WorkbenchHeadingRef{ID: id, Text: text})
		if len(normalized) >= types.WorkbenchHeadingIndexMax {
			break
		}
	}
	payload, err := json.Marshal(normalized)
	if err != nil {
		logger.Warnf(ctx, "workbench heading index: marshal failed for item %s: %v", itemID, err)
		return
	}
	if err := s.repo.UpdateItemHeadingIndex(ctx, tenantID, ownerID, itemID, string(payload)); err != nil {
		logger.Warnf(ctx, "workbench heading index: update failed for item %s: %v", itemID, err)
	}
}
