package compile

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// compileReferenceMaxAssets 单次上下文最多注入的编译资产数，避免提示词被资产淹没。
	compileReferenceMaxAssets = 5
	// compileReferenceDefaultLimit 每个资产默认取回的实体 / 关系条数。
	compileReferenceDefaultLimit = 6
	// compileReferenceMaxRunes 整段引用上下文的字符硬顶。
	compileReferenceMaxRunes = 5000
)

// RenderReferenceContext 把引用的已发布编译资产渲染成可直接拼进提示词的文本。
//
// 口径：
//   - 只读已发布快照（复用 QueryAsset，权限与来源校验走同一条链路）；
//   - query 非空时按查询词过滤实体 / 关系，为空时取快照前 N 条 + Schema 概览；
//   - 单个资产不可用（未发布 / 无权限 / 已删除）静默跳过，全部落空返回空串。
func (s *Service) RenderReferenceContext(
	ctx context.Context, assetIDs []string, query string, limit int,
) (string, error) {
	ids := normalizeReferenceAssetIDs(assetIDs)
	if len(ids) == 0 {
		return "", nil
	}
	if limit <= 0 {
		limit = compileReferenceDefaultLimit
	}
	if limit > 20 {
		limit = 20
	}
	q := strings.TrimSpace(query)

	var b strings.Builder
	wrote := 0
	for _, id := range ids {
		resp, err := s.QueryAsset(ctx, id, &types.CompileQueryRequest{
			Query: q, Limit: limit, IncludeSchema: true,
		})
		if err != nil || resp == nil {
			continue
		}
		renderCompileQuerySnapshot(&b, resp)
		wrote++
	}
	if wrote == 0 {
		return "", nil
	}
	body := clipReferenceRunes(b.String(), compileReferenceMaxRunes)
	return "【引用的编译知识】以下内容来自工作区已发布的编译资产快照，请作为事实依据参考；" +
		"与会议文件 / 对话冲突时以更新的来源为准。\n" + body, nil
}

// normalizeReferenceAssetIDs 去空白、去重并截断到上限。
func normalizeReferenceAssetIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= compileReferenceMaxAssets {
			break
		}
	}
	return out
}

// renderCompileQuerySnapshot 把单个资产的查询结果渲染成紧凑文本。
func renderCompileQuerySnapshot(b *strings.Builder, resp *types.CompileQueryResponse) {
	kindLabel := "编译资产"
	if resp.Schema != nil {
		kindLabel = "本体 / 知识图谱"
	}
	fmt.Fprintf(b, "\n### 资产：%s（%s，v%d，asset_id=%s）\n", resp.AssetName, kindLabel, resp.Version, resp.AssetID)
	if resp.Schema != nil {
		renderCompileSchemaSummary(b, resp.Schema)
	}
	if len(resp.Entities) > 0 {
		fmt.Fprintf(b, "- 实体（命中 %d / 共 %d）：\n", len(resp.Entities), resp.TotalEntities)
		for _, e := range resp.Entities {
			if e == nil {
				continue
			}
			label := strings.TrimSpace(e.Label)
			if label == "" {
				label = e.EntityType
			}
			fmt.Fprintf(b, "  - %s（%s）", e.Name, label)
			if props := renderCompileProps(e.Properties, 4); props != "" {
				b.WriteString("：" + props)
			}
			b.WriteString("\n")
		}
	}
	if len(resp.Relations) > 0 {
		fmt.Fprintf(b, "- 关系（命中 %d / 共 %d）：\n", len(resp.Relations), resp.TotalRelations)
		for _, rel := range resp.Relations {
			if rel == nil {
				continue
			}
			name := strings.TrimSpace(rel.Label)
			if name == "" {
				name = rel.RelationType
			}
			fmt.Fprintf(b, "  - %s --[%s]--> %s\n", rel.SourceEntityKey, name, rel.TargetEntityKey)
		}
	}
	if len(resp.Entities) == 0 && len(resp.Relations) == 0 {
		b.WriteString("- 未命中与当前问题直接相关的实例，仅提供 Schema 概览。\n")
	}
}

// renderCompileSchemaSummary 渲染对象类型与关系类型概览（最多各 8 个）。
func renderCompileSchemaSummary(b *strings.Builder, schema *types.CompileSchema) {
	if len(schema.Objects) > 0 {
		names := make([]string, 0, 8)
		for _, obj := range schema.Objects {
			if obj.Name == "" {
				continue
			}
			name := obj.Name
			if obj.Label != "" && obj.Label != obj.Name {
				name += "(" + obj.Label + ")"
			}
			names = append(names, name)
			if len(names) >= 8 {
				break
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(b, "- 对象类型：%s\n", strings.Join(names, "、"))
		}
	}
	if len(schema.Relations) > 0 {
		names := make([]string, 0, 8)
		for _, rel := range schema.Relations {
			if rel.Name == "" {
				continue
			}
			names = append(names, fmt.Sprintf("%s(%s→%s)", rel.Name, rel.From, rel.To))
			if len(names) >= 8 {
				break
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(b, "- 关系类型：%s\n", strings.Join(names, "、"))
		}
	}
}

// renderCompileProps 取实体属性里前 max 个标量字段拼成一行，避免嵌套结构灌满上下文。
func renderCompileProps(raw types.JSON, max int) string {
	props := decodeStringMap(raw)
	if len(props) == 0 {
		return ""
	}
	parts := make([]string, 0, max)
	for k, v := range props {
		if len(parts) >= max {
			break
		}
		switch val := v.(type) {
		case string:
			if strings.TrimSpace(val) == "" {
				continue
			}
			parts = append(parts, fmt.Sprintf("%s=%s", k, clipReferenceRunes(val, 40)))
		case float64, bool:
			parts = append(parts, fmt.Sprintf("%s=%v", k, val))
		}
	}
	return strings.Join(parts, "，")
}

// clipReferenceRunes 按字符截断，超长追加省略号。
func clipReferenceRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}
