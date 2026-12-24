package compile

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// skillInstructionMaxRunes 单个 Skill 注入提示词的最大字符数，避免挤占文档样本预算。
	skillInstructionMaxRunes = 6000
	skillInstructionTotalMax = 12000
)

// resolveCompileSourcesForIDs 过滤并校验本次任务引用的来源；未指定时返回全部来源。
func (s *Service) resolveCompileSourcesForIDs(
	ctx context.Context, spaceID string, sourceIDs types.StringArray,
) ([]*types.CompileSource, error) {
	sources, err := s.repo.ListSources(ctx, compileTenantID(ctx), spaceID)
	if err != nil {
		return nil, err
	}
	ids := cleanCompileScopeIDs(sourceIDs)
	if len(ids) == 0 {
		return sources, nil
	}
	byID := make(map[string]*types.CompileSource, len(sources))
	for _, src := range sources {
		if src != nil {
			byID[src.ID] = src
		}
	}
	filtered := make([]*types.CompileSource, 0, len(ids))
	for _, id := range ids {
		src, ok := byID[id]
		if !ok {
			return nil, compileBadRequest("invalid source_id: " + id)
		}
		filtered = append(filtered, src)
	}
	return filtered, nil
}

// resolveSourceDocsForRun 按任务快照中的 source_ids 解析文档；未指定时为空间全部来源文档。
func (s *Service) resolveSourceDocsForRun(ctx context.Context, run *types.CompileRun) ([]*compileSourceDoc, error) {
	if run == nil {
		return nil, compileBadRequest("run is required")
	}
	scope := decodeRunScope(run.SourceSnapshot)
	if len(cleanCompileScopeIDs(scope.SourceIDs)) == 0 {
		return s.resolveSourceDocs(ctx, run.SpaceID)
	}
	sources, err := s.resolveCompileSourcesForIDs(ctx, run.SpaceID, scope.SourceIDs)
	if err != nil {
		return nil, err
	}
	return s.resolveDocsForSources(ctx, sources)
}

// resolveSkillSnapshots 把会话中调用的 Skill ID 解析为指令快照（官方 Skill 或技能目录 SKILL.md）。
func (s *Service) resolveSkillSnapshots(
	ctx context.Context, skillIDs types.StringArray,
) ([]types.CompileRunSkill, error) {
	ids := cleanCompileScopeIDs(skillIDs)
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]types.CompileRunSkill, 0, len(ids))
	for _, id := range ids {
		if official := findOfficialSkill(id); official != nil {
			out = append(out, types.CompileRunSkill{
				ID:           official.ID,
				Name:         official.Name,
				Instructions: truncateRunes(official.Instructions, skillInstructionMaxRunes),
			})
			continue
		}
		reader, ok := s.skillRegistrar.(CatalogSkillReader)
		if s.skillRegistrar == nil || !ok {
			return nil, compileBadRequest("skill catalog reader is not configured")
		}
		name, content, err := reader.ReadCatalogSkillMD(ctx, compileTenantID(ctx), id)
		if err != nil {
			return nil, compileBadRequest("skill not found: " + id)
		}
		content = strings.TrimSpace(content)
		if content == "" {
			return nil, compileBadRequest("skill has no SKILL.md: " + id)
		}
		if strings.TrimSpace(name) == "" {
			name = id
		}
		out = append(out, types.CompileRunSkill{
			ID:           id,
			Name:         name,
			Instructions: truncateRunes(content, skillInstructionMaxRunes),
		})
	}
	return out, nil
}

// formatRunSkillInstructions 把任务快照中的 Skill 指令拼成提示词片段；无 Skill 时返回空串。
func formatRunSkillInstructions(run *types.CompileRun) string {
	if run == nil {
		return ""
	}
	scope := decodeRunScope(run.SourceSnapshot)
	if len(scope.Skills) == 0 {
		return ""
	}
	var b strings.Builder
	total := 0
	for _, skill := range scope.Skills {
		instructions := strings.TrimSpace(skill.Instructions)
		if instructions == "" {
			continue
		}
		if total >= skillInstructionTotalMax {
			break
		}
		remaining := skillInstructionTotalMax - total
		instructions = truncateRunes(instructions, remaining)
		total += len([]rune(instructions))
		b.WriteString("### Skill：")
		b.WriteString(strings.TrimSpace(skill.Name))
		b.WriteString("\n")
		b.WriteString(instructions)
		b.WriteString("\n\n")
	}
	if b.Len() == 0 {
		return ""
	}
	return "调用的 Skill 指令（必须遵循）：\n" + b.String()
}
