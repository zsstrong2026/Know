package compile

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

//go:embed templates/ontology/plan.md
var ontologyPlanPrompt string

const (
	planSampleMaxChars  = 12000
	planSampleChunks    = 3
	planSampleChunkRune = 1200
)

func (s *Service) runPlan(ctx context.Context, run *types.CompileRun) error {
	space, err := s.requireSpace(ctx, run.SpaceID)
	if err != nil {
		return err
	}
	docs, err := s.resolveSourceDocsForRun(ctx, run)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return compileBadRequest("no document knowledge in the compile space")
	}
	docIDs := make([]string, 0, len(docs))
	for _, doc := range docs {
		docIDs = append(docIDs, doc.Knowledge.ID)
	}
	// 保留创建任务时固化的 @ 引用来源与 Skill 快照，只补充本次解析出的文档范围。
	snapshot := map[string]interface{}{}
	if len(run.SourceSnapshot) > 0 {
		_ = json.Unmarshal(run.SourceSnapshot, &snapshot)
	}
	snapshot["knowledge_ids"] = docIDs
	run.SourceSnapshot = mustJSON(snapshot)
	progress := types.CompileProgress{Stage: "sampling", Total: len(docs)}
	s.updateRunProgress(ctx, run, progress)
	if s.runCancelled(ctx, run) {
		return nil
	}

	userPrompt, err := s.buildPlanUserPrompt(ctx, run, docs)
	if err != nil {
		return err
	}
	modelID, err := s.resolveCompileModelID(ctx, space, run.ModelID)
	if err != nil {
		return err
	}
	chatModel, err := s.modelService.GetChatModel(ctx, modelID)
	if err != nil {
		return fmt.Errorf("load compile model: %w", err)
	}
	progress.Stage = "planning"
	s.updateRunProgress(ctx, run, progress)

	schema, err := s.requestSchema(ctx, chatModel, userPrompt)
	if err != nil {
		return err
	}
	schema = sanitizeCompileSchema(schema)
	if len(schema.Objects) == 0 {
		return fmt.Errorf("model produced no valid objects")
	}
	progress.Stage = "saving"
	progress.Done = 1
	s.updateRunProgress(ctx, run, progress)

	sourceRefs, _, err := s.assetSourceRefs(ctx, run.SpaceID)
	if err != nil {
		return err
	}
	now := time.Now()
	name := compileSchemaAssetName(run.Prompt)
	asset := &types.CompileAsset{
		ID:          uuid.NewString(),
		TenantID:    run.TenantID,
		SpaceID:     run.SpaceID,
		Kind:        types.CompileAssetKindOntologySchema,
		Name:        name,
		Description: "由知识编译 Plan 生成的本体 Schema 提案",
		Status:      types.CompileAssetStatusDraft,
		Content:     mustJSON(schema),
		Stats: mustJSON(map[string]interface{}{
			"objects":   len(schema.Objects),
			"relations": len(schema.Relations),
		}),
		SourceRefs: sourceRefs,
		SourceState: mustJSON(types.CompileSourceState{
			CheckedAt: &now,
		}),
		CreatedBy: run.CreatedBy,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.repo.CreateAsset(ctx, asset); err != nil {
		return err
	}
	logger.Infof(ctx, "compile plan finished: run=%s asset=%s objects=%d relations=%d",
		run.ID, asset.ID, len(schema.Objects), len(schema.Relations))
	return nil
}

func compileSchemaAssetName(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	runes := []rune(prompt)
	if len(runes) > 24 {
		prompt = string(runes[:24])
	}
	if prompt == "" {
		return "本体 Schema"
	}
	return "本体 Schema · " + prompt
}

func (s *Service) buildPlanUserPrompt(ctx context.Context, run *types.CompileRun, docs []*compileSourceDoc) (string, error) {
	var b strings.Builder
	b.WriteString("业务目标：\n")
	b.WriteString(strings.TrimSpace(run.Prompt))
	b.WriteString("\n\n")
	if len(run.InputSchema) > 0 {
		b.WriteString("已有 Schema / 约束：\n")
		b.WriteString(string(run.InputSchema))
		b.WriteString("\n\n")
	}
	if skillInstructions := formatRunSkillInstructions(run); skillInstructions != "" {
		b.WriteString(skillInstructions)
		b.WriteString("\n")
	}
	b.WriteString("文档样本：\n")
	total := 0
	for _, doc := range docs {
		if total >= planSampleMaxChars {
			break
		}
		chunks, err := s.loadSourceDocChunks(ctx, doc)
		if err != nil {
			return "", err
		}
		if len(chunks) == 0 {
			continue
		}
		title := doc.Knowledge.Title
		if title == "" {
			title = doc.Knowledge.FileName
		}
		fmt.Fprintf(&b, "\n### 文档：%s（id=%s）\n", title, doc.Knowledge.ID)
		for i, chunk := range chunks {
			if i >= planSampleChunks || total >= planSampleMaxChars {
				break
			}
			content := truncateRunes(strings.TrimSpace(chunk.Content), planSampleChunkRune)
			if content == "" {
				continue
			}
			fmt.Fprintf(&b, "[chunk %s]\n%s\n", chunk.ID, content)
			total += len([]rune(content))
		}
	}
	if total == 0 {
		return "", compileBadRequest("referenced documents have no parsed text chunks")
	}
	return b.String(), nil
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func (s *Service) resolveCompileModelID(ctx context.Context, space *types.CompileSpace, explicit string) (string, error) {
	if id := strings.TrimSpace(explicit); id != "" {
		return id, nil
	}
	if space != nil && strings.TrimSpace(space.DefaultModelID) != "" {
		return strings.TrimSpace(space.DefaultModelID), nil
	}
	models, err := s.modelService.ListModels(ctx)
	if err != nil {
		return "", err
	}
	if model := types.PickUtilityModel(models); model != nil {
		return model.ID, nil
	}
	return "", compileBadRequest("no available chat model for knowledge compilation")
}

func compileChatOptions() *chat.ChatOptions {
	thinking := false
	return &chat.ChatOptions{Temperature: 0.1, Thinking: &thinking, MaxTokens: 16384}
}

func compileBuildChatOptions() *chat.ChatOptions {
	thinking := false
	return &chat.ChatOptions{Temperature: 0.1, Thinking: &thinking, MaxTokens: 32768}
}

func (s *Service) requestSchema(ctx context.Context, chatModel chat.Chat, userPrompt string) (*types.CompileSchema, error) {
	messages := []chat.Message{
		{Role: "system", Content: ontologyPlanPrompt},
		{Role: "user", Content: userPrompt},
	}
	resp, err := chatModel.Chat(ctx, messages, compileChatOptions())
	if err != nil {
		return nil, fmt.Errorf("call compile model: %w", err)
	}
	content := extractJSONObject(resp.Content)
	var schema types.CompileSchema
	if err := json.Unmarshal([]byte(content), &schema); err == nil && len(schema.Objects) > 0 {
		return &schema, nil
	}
	// 解析失败时做一次修复重试。
	messages = append(messages,
		chat.Message{Role: "assistant", Content: resp.Content},
		chat.Message{Role: "user", Content: "上一条输出不是合法 JSON。请只输出符合约定结构的 JSON 对象，不要输出任何解释或代码块标记。"},
	)
	resp, err = chatModel.Chat(ctx, messages, compileChatOptions())
	if err != nil {
		return nil, fmt.Errorf("repair compile schema: %w", err)
	}
	if err := json.Unmarshal([]byte(extractJSONObject(resp.Content)), &schema); err != nil {
		return nil, fmt.Errorf("parse compile schema: %w", err)
	}
	return &schema, nil
}

func extractJSONObject(content string) string {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```JSON")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start >= 0 && end > start {
		return content[start : end+1]
	}
	return content
}

// sanitizeCompileSchema 剔除不合法对象、属性与关系。
func sanitizeCompileSchema(schema *types.CompileSchema) *types.CompileSchema {
	out := &types.CompileSchema{}
	if schema == nil {
		return out
	}
	objectNames := map[string]struct{}{}
	for _, obj := range schema.Objects {
		obj.Name = strings.TrimSpace(obj.Name)
		if obj.Name == "" {
			continue
		}
		if _, ok := objectNames[obj.Name]; ok {
			continue
		}
		objectNames[obj.Name] = struct{}{}
		attrs := make([]types.CompileAttributeSchema, 0, len(obj.Attributes))
		attrNames := map[string]struct{}{}
		for _, attr := range obj.Attributes {
			attr.Name = strings.TrimSpace(attr.Name)
			if attr.Name == "" {
				continue
			}
			if _, ok := attrNames[attr.Name]; ok {
				continue
			}
			if !IsValidCompileAttributeType(attr.Type) {
				continue
			}
			if strings.EqualFold(attr.Type, "enum") && len(attr.Enum) == 0 {
				continue
			}
			attrNames[attr.Name] = struct{}{}
			attrs = append(attrs, attr)
		}
		obj.Attributes = attrs
		out.Objects = append(out.Objects, obj)
	}
	relationNames := map[string]struct{}{}
	for _, rel := range schema.Relations {
		rel.Name = strings.TrimSpace(rel.Name)
		if rel.Name == "" {
			continue
		}
		if _, ok := relationNames[rel.Name]; ok {
			continue
		}
		if _, ok := objectNames[rel.From]; !ok {
			continue
		}
		if _, ok := objectNames[rel.To]; !ok {
			continue
		}
		relationNames[rel.Name] = struct{}{}
		out.Relations = append(out.Relations, rel)
	}
	return out
}
