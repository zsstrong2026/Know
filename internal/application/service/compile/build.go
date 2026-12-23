package compile

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

const (
	buildBatchSize      = 4
	buildDocMaxChunks   = 10
	buildDocMaxChars    = 4000
	buildChunkMaxRunes  = 800
	buildMapParallelism = 3
)

type extractedEntity struct {
	Type       string                 `json:"type"`
	Name       string                 `json:"name"`
	Label      string                 `json:"label"`
	Aliases    []string               `json:"aliases"`
	Properties map[string]interface{} `json:"properties"`
	Confidence float64                `json:"confidence"`
	SourceRefs []string               `json:"source_refs"`
	ChunkRefs  []string               `json:"chunk_refs"`
}

type extractedRelation struct {
	Type       string                 `json:"type"`
	Label      string                 `json:"label"`
	SourceType string                 `json:"source_type"`
	SourceName string                 `json:"source_name"`
	TargetType string                 `json:"target_type"`
	TargetName string                 `json:"target_name"`
	Properties map[string]interface{} `json:"properties"`
	Confidence float64                `json:"confidence"`
	SourceRefs []string               `json:"source_refs"`
	ChunkRefs  []string               `json:"chunk_refs"`
}

type extractionResult struct {
	Entities  []extractedEntity   `json:"entities"`
	Relations []extractedRelation `json:"relations"`
}

type docExtraction struct {
	doc      *compileSourceDoc
	result   *extractionResult
	docRef   string
	chunkIDs []string
	err      error
}

const ontologyBuildPrompt = `你是企业知识抽取专家。请严格按照给定本体 Schema，从文档内容中抽取对象实例与关系实例。

只输出一个 JSON 对象，不要输出解释文字或 Markdown 代码块。结构：
{
  "entities": [
    {
      "type": "Schema 中的对象 name",
      "name": "实例名称（文档中的原始名称）",
      "label": "展示名，可留空",
      "aliases": ["别名"],
      "properties": {"属性name": "值"},
      "confidence": 0.0,
      "source_refs": ["来源文档引用"],
      "chunk_refs": ["证据 chunk id"]
    }
  ],
  "relations": [
    {
      "type": "Schema 中的关系 name",
      "label": "展示名，可留空",
      "source_type": "起点对象 name",
      "source_name": "起点实例名称",
      "target_type": "终点对象 name",
      "target_name": "终点实例名称",
      "properties": {},
      "confidence": 0.0,
      "source_refs": ["来源文档引用"],
      "chunk_refs": ["证据 chunk id"]
    }
  ]
}

要求：
1. type / source_type / target_type 必须使用 Schema 中定义的对象或关系 name，不得自造。
2. 每个实例都必须给出至少一个 chunk_refs（使用提供的 chunk id）与 source_refs（使用提供的文档引用）。
3. 属性名必须来自对应对象的 attributes；无法确定的属性不要编造。
4. 只抽取文档中有明确依据的实例；没有内容时返回空数组。
5. 输出保持精简：最多抽取 40 个对象实例、60 个关系实例；properties 只填文档中明确出现的属性，避免长篇描述。`

func (s *Service) runBuild(ctx context.Context, run *types.CompileRun) error {
	space, err := s.requireSpace(ctx, run.SpaceID)
	if err != nil {
		return err
	}
	asset, err := s.repo.GetAsset(ctx, run.TenantID, run.TargetAssetID)
	if err != nil || asset == nil {
		return compileNotFound("target compile asset not found")
	}
	if asset.Kind != types.CompileAssetKindOntology {
		return compileBadRequest("build target must be an ontology instance asset")
	}
	schemaAsset, err := s.repo.GetAsset(ctx, run.TenantID, asset.SchemaAssetID)
	if err != nil || schemaAsset == nil {
		return compileNotFound("schema asset not found")
	}
	schema, err := decodeSchema(schemaAsset.Content)
	if err != nil {
		return fmt.Errorf("decode ontology schema: %w", err)
	}
	docs, err := s.resolveSourceDocs(ctx, run.SpaceID)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return compileBadRequest("no document knowledge in the compile space")
	}
	modelID, err := s.resolveCompileModelID(ctx, space, run.ModelID)
	if err != nil {
		return err
	}
	chatModel, err := s.modelService.GetChatModel(ctx, modelID)
	if err != nil {
		return fmt.Errorf("load compile model: %w", err)
	}

	progress := types.CompileProgress{Stage: "mapping", Total: len(docs)}
	s.updateRunProgress(ctx, run, progress)

	var allResults []*docExtraction
	for start := 0; start < len(docs); start += buildBatchSize {
		if s.runCancelled(ctx, run) {
			return nil
		}
		end := start + buildBatchSize
		if end > len(docs) {
			end = len(docs)
		}
		batch := docs[start:end]
		results := make([]*docExtraction, len(batch))
		g, gctx := errgroup.WithContext(ctx)
		g.SetLimit(buildMapParallelism)
		for i, doc := range batch {
			i, doc := i, doc
			g.Go(func() error {
				results[i] = s.extractDocument(gctx, chatModel, schema, doc)
				return nil
			})
		}
		_ = g.Wait()
		for _, res := range results {
			if res == nil {
				progress.Failed++
				continue
			}
			if res.err != nil {
				logger.Warnf(ctx, "compile build: doc %s failed: %v", res.doc.Knowledge.ID, res.err)
				progress.Failed++
				continue
			}
			progress.Done++
			progress.CompletedDocs = append(progress.CompletedDocs, res.doc.Knowledge.ID)
			allResults = append(allResults, res)
		}
		progress.CurrentStep = fmt.Sprintf("%d/%d", progress.Done+progress.Failed, len(docs))
		s.updateRunProgress(ctx, run, progress)
	}
	if len(allResults) == 0 {
		return fmt.Errorf("all documents failed to extract instances")
	}

	progress.Stage = "reducing"
	s.updateRunProgress(ctx, run, progress)
	if s.runCancelled(ctx, run) {
		return nil
	}
	entityCount, relationCount, err := s.reduceBuild(ctx, run, asset, allResults)
	if err != nil {
		return err
	}
	now := time.Now()
	stats := mustJSON(map[string]interface{}{
		"entities":  entityCount,
		"relations": relationCount,
		"docs":      len(docs),
		"failed":    progress.Failed,
	})
	sourceState := mustJSON(types.CompileSourceState{CheckedAt: &now})
	if err := s.repo.UpdateAssetStats(ctx, run.TenantID, asset.ID, stats, sourceState, now); err != nil {
		return err
	}
	progress.Stage = "done"
	progress.CurrentStep = "completed"
	s.updateRunProgress(ctx, run, progress)
	logger.Infof(ctx, "compile build finished: run=%s asset=%s entities=%d relations=%d failed=%d",
		run.ID, asset.ID, entityCount, relationCount, progress.Failed)
	return nil
}

func (s *Service) extractDocument(
	ctx context.Context, chatModel chat.Chat, schema *types.CompileSchema, doc *compileSourceDoc,
) *docExtraction {
	docRef := compileSourceDocRef(doc.Knowledge)
	out := &docExtraction{doc: doc, docRef: docRef}
	chunks, err := s.loadDocChunks(ctx, doc.Knowledge.ID)
	if err != nil {
		out.err = err
		return out
	}
	if len(chunks) == 0 {
		out.err = fmt.Errorf("no parsed chunks")
		return out
	}
	var b strings.Builder
	schemaJSON, _ := json.Marshal(schema)
	b.WriteString("本体 Schema：\n")
	b.Write(schemaJSON)
	b.WriteString("\n\n文档引用：")
	b.WriteString(docRef)
	b.WriteString("\n\n文档内容：\n")
	total := 0
	for i, chunk := range chunks {
		if i >= buildDocMaxChunks || total >= buildDocMaxChars {
			break
		}
		content := truncateRunes(strings.TrimSpace(chunk.Content), buildChunkMaxRunes)
		if content == "" {
			continue
		}
		fmt.Fprintf(&b, "[chunk %s]\n%s\n", chunk.ID, content)
		out.chunkIDs = append(out.chunkIDs, chunk.ID)
		total += len([]rune(content))
	}
	if total == 0 {
		out.err = fmt.Errorf("no text content in chunks")
		return out
	}
	messages := []chat.Message{
		{Role: "system", Content: ontologyBuildPrompt},
		{Role: "user", Content: b.String()},
	}
	resp, err := chatModel.Chat(ctx, messages, compileBuildChatOptions())
	if err != nil {
		out.err = err
		return out
	}
	result, err := parseExtraction(resp.Content)
	if err != nil {
		messages = append(messages,
			chat.Message{Role: "assistant", Content: resp.Content},
			chat.Message{Role: "user", Content: "上一条输出不是合法 JSON。请只输出符合约定结构的 JSON 对象，不要输出解释或代码块标记。"},
		)
		resp, err = chatModel.Chat(ctx, messages, compileBuildChatOptions())
		if err != nil {
			out.err = err
			return out
		}
		result, err = parseExtraction(resp.Content)
		if err != nil {
			out.err = err
			return out
		}
	}
	out.result = result
	return out
}

func parseExtraction(content string) (*extractionResult, error) {
	content = extractJSONObject(content)
	var result extractionResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

type entityCandidate struct {
	entity     *types.CompileEntity
	properties map[string]interface{}
	conflicts  []types.CompileConflict
	evidence   map[string]int
}

func (s *Service) reduceBuild(
	ctx context.Context, run *types.CompileRun, asset *types.CompileAsset, results []*docExtraction,
) (int, int, error) {
	schemaAsset, err := s.repo.GetAsset(ctx, run.TenantID, asset.SchemaAssetID)
	if err != nil {
		return 0, 0, err
	}
	schema, _ := decodeSchema(schemaAsset.Content)
	allowedObjects := map[string]types.CompileObjectSchema{}
	allowedRelations := map[string]types.CompileRelationSchema{}
	if schema != nil {
		for _, obj := range schema.Objects {
			allowedObjects[obj.Name] = obj
		}
		for _, rel := range schema.Relations {
			allowedRelations[rel.Name] = rel
		}
	}

	// 1. 先按文档结果归并候选实体。
	candidates := map[string]*entityCandidate{}
	for _, res := range results {
		if res == nil || res.result == nil {
			continue
		}
		for _, e := range res.result.Entities {
			e.Type = strings.TrimSpace(e.Type)
			e.Name = strings.TrimSpace(e.Name)
			if e.Type == "" || e.Name == "" {
				continue
			}
			if _, ok := allowedObjects[e.Type]; !ok {
				continue
			}
			key := CompileEntityStableKey(e.Type, e.Name)
			sourceRefs, chunkRefs := normalizeEvidence(e.SourceRefs, e.ChunkRefs, res.docRef, res.chunkIDs)
			if len(chunkRefs) == 0 {
				continue
			}
			conf := normalizeConfidence(e.Confidence)
			cand, ok := candidates[key]
			if !ok {
				cand = &entityCandidate{
					entity: &types.CompileEntity{
						ID:           uuid.NewString(),
						TenantID:     run.TenantID,
						AssetID:      asset.ID,
						StableKey:    key,
						EntityType:   e.Type,
						Name:         e.Name,
						Label:        firstNonEmpty(e.Label, e.Name),
						Aliases:      types.StringArray(NormalizeCompileAliases(e.Name, e.Aliases)),
						SourceRefs:   types.StringArray{},
						ChunkRefs:    types.StringArray{},
						ReviewStatus: types.CompileReviewStatusPending,
						CreatedAt:    time.Now(),
					},
					properties: map[string]interface{}{},
					evidence:   map[string]int{},
				}
				candidates[key] = cand
			}
			cand.entity.Aliases = mergeAliases(cand.entity.Name, cand.entity.Aliases, e.Aliases)
			cand.entity.SourceRefs = mergeStringArray(cand.entity.SourceRefs, sourceRefs)
			cand.entity.ChunkRefs = mergeStringArray(cand.entity.ChunkRefs, chunkRefs)
			if conf > cand.entity.Confidence {
				cand.entity.Confidence = conf
			}
			mergeProperties(cand.properties, &cand.conflicts, e.Properties, conf, sourceRefs, chunkRefs)
		}
	}

	// 2. 与工作区已有实例合并（保留人工编辑与审阅状态）。
	keys := make([]string, 0, len(candidates))
	for k := range candidates {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	existingEntities, err := s.repo.ListEntitiesByStableKeys(ctx, run.TenantID, asset.ID, keys)
	if err != nil {
		return 0, 0, err
	}
	existingEntityMap := map[string]*types.CompileEntity{}
	for _, e := range existingEntities {
		existingEntityMap[e.StableKey] = e
	}

	mergedEntities := make([]*types.CompileEntity, 0, len(candidates)+len(existingEntities))
	entityIDByKey := map[string]string{}
	entityByKey := map[string]*types.CompileEntity{}
	for _, key := range keys {
		cand := candidates[key]
		existing := existingEntityMap[key]
		if existing == nil {
			cand.entity.Properties = mapToJSON(cand.properties)
			cand.entity.Conflicts = mustJSON(cand.conflicts)
			cand.entity.UpdatedAt = time.Now()
			mergedEntities = append(mergedEntities, cand.entity)
			entityIDByKey[key] = cand.entity.ID
			entityByKey[key] = cand.entity
			continue
		}
		merged := mergeEntityWithExisting(existing, cand)
		mergedEntities = append(mergedEntities, merged)
		entityIDByKey[key] = merged.ID
		entityByKey[key] = merged
	}
	if len(mergedEntities) > 0 {
		if err := s.repo.UpsertEntities(ctx, run.TenantID, mergedEntities); err != nil {
			return 0, 0, err
		}
	}

	// 3. 归并关系候选。
	type relationCandidate struct {
		relation   *types.CompileRelation
		properties map[string]interface{}
		conflicts  []types.CompileConflict
	}
	relCandidates := map[string]*relationCandidate{}
	var relOrder []string
	for _, res := range results {
		if res == nil || res.result == nil {
			continue
		}
		for _, rel := range res.result.Relations {
			rel.Type = strings.TrimSpace(rel.Type)
			rel.SourceName = strings.TrimSpace(rel.SourceName)
			rel.TargetName = strings.TrimSpace(rel.TargetName)
			if rel.Type == "" || rel.SourceName == "" || rel.TargetName == "" {
				continue
			}
			if _, ok := allowedRelations[rel.Type]; !ok {
				continue
			}
			sourceKey := CompileEntityStableKey(rel.SourceType, rel.SourceName)
			targetKey := CompileEntityStableKey(rel.TargetType, rel.TargetName)
			if _, ok := entityByKey[sourceKey]; !ok {
				continue
			}
			if _, ok := entityByKey[targetKey]; !ok {
				continue
			}
			key := CompileRelationStableKey(rel.Type, sourceKey, targetKey)
			sourceRefs, chunkRefs := normalizeEvidence(rel.SourceRefs, rel.ChunkRefs, res.docRef, res.chunkIDs)
			if len(chunkRefs) == 0 {
				continue
			}
			conf := normalizeConfidence(rel.Confidence)
			cand, ok := relCandidates[key]
			if !ok {
				cand = &relationCandidate{
					relation: &types.CompileRelation{
						ID:             uuid.NewString(),
						TenantID:       run.TenantID,
						AssetID:        asset.ID,
						StableKey:      key,
						RelationType:   rel.Type,
						Name:           rel.Type,
						Label:          firstNonEmpty(rel.Label, rel.Type),
						SourceEntityID: entityIDByKey[sourceKey],
						TargetEntityID: entityIDByKey[targetKey],
						SourceRefs:     types.StringArray{},
						ChunkRefs:      types.StringArray{},
						ReviewStatus:   types.CompileReviewStatusPending,
						CreatedAt:      time.Now(),
					},
					properties: map[string]interface{}{},
				}
				relCandidates[key] = cand
				relOrder = append(relOrder, key)
			}
			cand.relation.SourceRefs = mergeStringArray(cand.relation.SourceRefs, sourceRefs)
			cand.relation.ChunkRefs = mergeStringArray(cand.relation.ChunkRefs, chunkRefs)
			if conf > cand.relation.Confidence {
				cand.relation.Confidence = conf
			}
			mergeProperties(cand.properties, &cand.conflicts, rel.Properties, conf, sourceRefs, chunkRefs)
		}
	}
	sort.Strings(relOrder)
	existingRelations, err := s.repo.ListRelationsByStableKeys(ctx, run.TenantID, asset.ID, relOrder)
	if err != nil {
		return 0, 0, err
	}
	existingRelMap := map[string]*types.CompileRelation{}
	for _, rel := range existingRelations {
		existingRelMap[rel.StableKey] = rel
	}
	mergedRelations := make([]*types.CompileRelation, 0, len(relOrder)+len(existingRelations))
	for _, key := range relOrder {
		cand := relCandidates[key]
		existing := existingRelMap[key]
		if existing == nil {
			cand.relation.Properties = mapToJSON(cand.properties)
			cand.relation.Conflicts = mustJSON(cand.conflicts)
			cand.relation.UpdatedAt = time.Now()
			mergedRelations = append(mergedRelations, cand.relation)
			continue
		}
		merged := mergeRelationWithExisting(existing, cand.relation, cand.properties, cand.conflicts)
		mergedRelations = append(mergedRelations, merged)
	}
	if len(mergedRelations) > 0 {
		if err := s.repo.UpsertRelations(ctx, run.TenantID, mergedRelations); err != nil {
			return 0, 0, err
		}
	}
	return len(mergedEntities), len(mergedRelations), nil
}

func mergeEntityWithExisting(existing *types.CompileEntity, cand *entityCandidate) *types.CompileEntity {
	merged := *existing
	merged.Aliases = mergeAliases(merged.Name, merged.Aliases, cand.entity.Aliases)
	merged.SourceRefs = mergeStringArray(merged.SourceRefs, cand.entity.SourceRefs)
	merged.ChunkRefs = mergeStringArray(merged.ChunkRefs, cand.entity.ChunkRefs)
	if cand.entity.Confidence > merged.Confidence {
		merged.Confidence = cand.entity.Confidence
	}
	humanEdited := merged.ReviewStatus == types.CompileReviewStatusApproved || len(merged.DraftProperties) > 0
	if humanEdited {
		merged.UpdatedAt = time.Now()
		return &merged
	}
	props := decodeStringMap(merged.Properties)
	conflicts := decodeConflicts(merged.Conflicts)
	mergeProperties(props, &conflicts, cand.properties, cand.entity.Confidence, []string(cand.entity.SourceRefs), []string(cand.entity.ChunkRefs))
	for _, c := range cand.conflicts {
		conflicts = appendConflict(conflicts, c)
	}
	merged.Properties = mapToJSON(props)
	merged.Conflicts = mustJSON(conflicts)
	merged.UpdatedAt = time.Now()
	return &merged
}

func mergeRelationWithExisting(
	existing *types.CompileRelation, cand *types.CompileRelation,
	candProps map[string]interface{}, candConflicts []types.CompileConflict,
) *types.CompileRelation {
	merged := *existing
	merged.SourceRefs = mergeStringArray(merged.SourceRefs, cand.SourceRefs)
	merged.ChunkRefs = mergeStringArray(merged.ChunkRefs, cand.ChunkRefs)
	if cand.Confidence > merged.Confidence {
		merged.Confidence = cand.Confidence
	}
	humanEdited := merged.ReviewStatus == types.CompileReviewStatusApproved || len(merged.DraftProperties) > 0
	if humanEdited {
		merged.UpdatedAt = time.Now()
		return &merged
	}
	props := decodeStringMap(merged.Properties)
	conflicts := decodeConflicts(merged.Conflicts)
	mergeProperties(props, &conflicts, candProps, cand.Confidence, []string(cand.SourceRefs), []string(cand.ChunkRefs))
	for _, c := range candConflicts {
		conflicts = appendConflict(conflicts, c)
	}
	merged.Properties = mapToJSON(props)
	merged.Conflicts = mustJSON(conflicts)
	merged.UpdatedAt = time.Now()
	return &merged
}

func mergeProperties(
	dst map[string]interface{}, conflicts *[]types.CompileConflict,
	incoming map[string]interface{}, confidence float64, sourceRefs, chunkRefs []string,
) {
	for attr, value := range incoming {
		if attr == "" {
			continue
		}
		existing, ok := dst[attr]
		if !ok {
			dst[attr] = value
			continue
		}
		if jsonValuesEqual(existing, value) {
			continue
		}
		chosen := existing
		conflict := types.CompileConflict{
			Attribute: attr,
			Chosen:    chosen,
			Candidates: []types.CompileConflictCandidate{
				{Value: existing, EvidenceCount: 1, SourceRefs: types.StringArray(sourceRefs), ChunkRefs: types.StringArray(chunkRefs)},
				{Value: value, EvidenceCount: 1, Confidence: confidence, SourceRefs: types.StringArray(sourceRefs), ChunkRefs: types.StringArray(chunkRefs)},
			},
		}
		*conflicts = appendConflict(*conflicts, conflict)
	}
}

func appendConflict(conflicts []types.CompileConflict, incoming types.CompileConflict) []types.CompileConflict {
	for i := range conflicts {
		if conflicts[i].Attribute != incoming.Attribute {
			continue
		}
		// 合并候选值：相同值只增加证据计数。
		for _, cand := range incoming.Candidates {
			merged := false
			for j := range conflicts[i].Candidates {
				if jsonValuesEqual(conflicts[i].Candidates[j].Value, cand.Value) {
					conflicts[i].Candidates[j].EvidenceCount += cand.EvidenceCount
					conflicts[i].Candidates[j].SourceRefs = mergeStringArray(
						conflicts[i].Candidates[j].SourceRefs, cand.SourceRefs)
					conflicts[i].Candidates[j].ChunkRefs = mergeStringArray(
						conflicts[i].Candidates[j].ChunkRefs, cand.ChunkRefs)
					if cand.Confidence > conflicts[i].Candidates[j].Confidence {
						conflicts[i].Candidates[j].Confidence = cand.Confidence
					}
					merged = true
					break
				}
			}
			if !merged {
				conflicts[i].Candidates = append(conflicts[i].Candidates, cand)
			}
		}
		return conflicts
	}
	return append(conflicts, incoming)
}

func decodeConflicts(raw types.JSON) []types.CompileConflict {
	if len(raw) == 0 {
		return nil
	}
	var out []types.CompileConflict
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func jsonValuesEqual(a, b interface{}) bool {
	ba, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return bytes.Equal(ba, bb)
}

func mapToJSON(m map[string]interface{}) types.JSON {
	if m == nil {
		m = map[string]interface{}{}
	}
	return mustJSON(m)
}

func normalizeEvidence(
	sourceRefs, chunkRefs []string, docRef string, validChunkIDs []string,
) ([]string, []string) {
	valid := map[string]struct{}{}
	for _, id := range validChunkIDs {
		valid[id] = struct{}{}
	}
	src := make([]string, 0, len(sourceRefs)+1)
	for _, ref := range sourceRefs {
		ref = strings.TrimSpace(ref)
		if ref != "" {
			src = append(src, ref)
		}
	}
	if len(src) == 0 {
		src = append(src, docRef)
	}
	chunks := make([]string, 0, len(chunkRefs))
	for _, id := range chunkRefs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := valid[id]; ok {
			chunks = append(chunks, id)
		}
	}
	if len(chunks) == 0 {
		chunks = append(chunks, validChunkIDs...)
	}
	return src, chunks
}

func normalizeConfidence(c float64) float64 {
	if c < 0 {
		return 0
	}
	if c > 1 {
		return 1
	}
	return c
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func mergeStringArray(base types.StringArray, extra interface{}) types.StringArray {
	seen := map[string]struct{}{}
	out := types.StringArray{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, s := range base {
		add(s)
	}
	switch v := extra.(type) {
	case types.StringArray:
		for _, s := range v {
			add(s)
		}
	case []string:
		for _, s := range v {
			add(s)
		}
	}
	return out
}

func mergeAliases(name string, base types.StringArray, extra []string) types.StringArray {
	merged := append([]string{}, base...)
	merged = append(merged, extra...)
	return types.StringArray(NormalizeCompileAliases(name, merged))
}
