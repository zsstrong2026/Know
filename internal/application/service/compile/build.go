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
	Type         string                 `json:"type"`
	Name         string                 `json:"name"`
	Label        string                 `json:"label"`
	Aliases      []string               `json:"aliases"`
	Properties   map[string]interface{} `json:"properties"`
	Confidence   float64                `json:"confidence"`
	SourceRefs   []string               `json:"source_refs"`
	ChunkRefs    []string               `json:"chunk_refs"`
	QualityFlags []string               `json:"-"`
}

type extractedRelation struct {
	Type         string                 `json:"type"`
	Label        string                 `json:"label"`
	SourceType   string                 `json:"source_type"`
	SourceName   string                 `json:"source_name"`
	TargetType   string                 `json:"target_type"`
	TargetName   string                 `json:"target_name"`
	Properties   map[string]interface{} `json:"properties"`
	Confidence   float64                `json:"confidence"`
	SourceRefs   []string               `json:"source_refs"`
	ChunkRefs    []string               `json:"chunk_refs"`
	QualityFlags []string               `json:"-"`
}

type extractionResult struct {
	Entities  []extractedEntity   `json:"entities"`
	Relations []extractedRelation `json:"relations"`
}

type docExtraction struct {
	doc          *compileSourceDoc
	result       *extractionResult
	docRef       string
	chunkIDs     []string
	evidenceText string
	err          error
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
5. 输出保持精简：最多抽取 40 个对象实例、60 个关系实例；properties 只填文档中明确出现的属性，避免长篇描述。
6. name 必须是文档中逐字出现的原始名称，不得拼接生成；组合标识（产品 + 形态 + 价格类型等）只能放入 properties 或 label，不能作为 name。产品名称优先使用文档中的完整官方名称，简称放 label 或 aliases。
7. 关系必须来自同一文档 / 同一 chunk 的证据，source_name / target_name 必须与实体 name 完全一致；无法在证据中同时看到两端时不要生成关系。
8. 必填属性必须有文档依据；如果找不到依据，不要编造，也不要把“未注明、待补、未知、／、-”等占位值作为有效属性值输出。
9. 严格区分业务口径：PriceItem 表示具体产品/形态的价格记录（必须有 price_type、status）；不要把“价格档位定义”抽成 PriceItem。RegionalPricing 必须来自区域量价测算行，并尽量包含目标定价与预期销量。product_benchmarks_competitor 仅用于竞品深度对标矩阵，不要把区域“主力竞品”列表当作对标关系。competitor_has_price 仅在确实取得价格时生成，价格为“／/未取得”时不要生成。`

func (s *Service) runBuild(ctx context.Context, run *types.CompileRun) error {
	space, err := s.requireSpace(ctx, run.SpaceID)
	if err != nil {
		return err
	}
	asset, err := s.repo.GetAsset(ctx, run.TenantID, run.TargetAssetID)
	if err != nil || asset == nil {
		return compileNotFound("target compile asset not found")
	}
	if !isCompileInstanceKind(asset.Kind) {
		return compileBadRequest("build target must be an ontology or knowledge graph asset")
	}
	isGraph := asset.Kind == types.CompileAssetKindKnowledgeGraph || run.Template == types.CompileTemplateGraph
	if isGraph && asset.Kind != types.CompileAssetKindKnowledgeGraph {
		return compileBadRequest("graph template requires a knowledge_graph asset")
	}
	var schema *types.CompileSchema
	buildPrompt := ontologyBuildPrompt
	if isGraph {
		// 知识图谱模板不依赖 Schema 资产与 Neo4j，直接按自由实体 / 关系 Prompt 抽取。
		buildPrompt = graphBuildPrompt
	} else {
		schemaAsset, err := s.repo.GetAsset(ctx, run.TenantID, asset.SchemaAssetID)
		if err != nil || schemaAsset == nil {
			return compileNotFound("schema asset not found")
		}
		schema, err = decodeSchema(schemaAsset.Content)
		if err != nil {
			return fmt.Errorf("decode ontology schema: %w", err)
		}
	}
	docs, err := s.resolveSourceDocsForRun(ctx, run)
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return compileBadRequest("no document knowledge in the compile space")
	}
	// 会话中调用的 Skill 指令追加到抽取系统提示词，约束实例抽取口径。
	if skillInstructions := formatRunSkillInstructions(run); skillInstructions != "" {
		buildPrompt = buildPrompt + "\n\n" + skillInstructions
	}
	// 增量构建只处理来源变更的文档，未变更文档不重复编译。
	scope := decodeRunScope(run.SourceSnapshot)
	incrementalDocAt := map[string]time.Time{}
	if scope.Incremental && scope.SourceID != "" {
		docSet := make(map[string]struct{}, len(scope.DocIDs))
		for _, id := range scope.DocIDs {
			docSet[id] = struct{}{}
		}
		filtered := make([]*compileSourceDoc, 0, len(scope.DocIDs))
		for _, doc := range docs {
			if doc == nil || doc.Knowledge == nil {
				continue
			}
			if _, ok := docSet[doc.Knowledge.ID]; !ok {
				continue
			}
			filtered = append(filtered, doc)
			incrementalDocAt[doc.Knowledge.ID] = doc.Knowledge.UpdatedAt
		}
		docs = filtered
		if len(docs) == 0 {
			return fmt.Errorf("no changed documents to build")
		}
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
				results[i] = s.extractDocument(gctx, chatModel, schema, buildPrompt, doc)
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
	entityCount, relationCount, err := s.reduceBuild(ctx, run, asset, space, schema, allResults)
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
	// 增量构建完成后仅按成功处理的文档推进来源水位，失败文档留待下次同步重试。
	if scope.Incremental && scope.SourceID != "" {
		if err := s.updateSourceWatermark(ctx, run.TenantID, scope.SourceID, progress.CompletedDocs, incrementalDocAt); err != nil {
			logger.Warnf(ctx, "compile build: update source watermark failed: %v", err)
		}
	}
	progress.Stage = "done"
	progress.CurrentStep = "completed"
	s.updateRunProgress(ctx, run, progress)
	logger.Infof(ctx, "compile build finished: run=%s asset=%s entities=%d relations=%d failed=%d",
		run.ID, asset.ID, entityCount, relationCount, progress.Failed)
	return nil
}

func (s *Service) extractDocument(
	ctx context.Context, chatModel chat.Chat, schema *types.CompileSchema, buildPrompt string, doc *compileSourceDoc,
) *docExtraction {
	docRef := compileSourceDocRefFor(doc)
	out := &docExtraction{doc: doc, docRef: docRef}
	chunks, err := s.loadSourceDocChunks(ctx, doc)
	if err != nil {
		out.err = err
		return out
	}
	if len(chunks) == 0 {
		out.err = fmt.Errorf("no parsed chunks")
		return out
	}
	var b strings.Builder
	var evidenceBuilder strings.Builder
	chunkNorm := make(map[string]string, len(chunks))
	for _, chunk := range chunks {
		chunkNorm[chunk.ID] = NormalizeEvidenceText(chunk.Content)
	}
	if schema != nil {
		schemaJSON, _ := json.Marshal(schema)
		b.WriteString("本体 Schema：\n")
		b.Write(schemaJSON)
		b.WriteString("\n\n")
	}
	b.WriteString("文档引用：")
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
		evidenceBuilder.WriteString(content)
		evidenceBuilder.WriteString("\n")
		out.chunkIDs = append(out.chunkIDs, chunk.ID)
		total += len([]rune(content))
	}
	if total == 0 {
		out.err = fmt.Errorf("no text content in chunks")
		return out
	}
	messages := []chat.Message{
		{Role: "system", Content: buildPrompt},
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
	out.evidenceText = NormalizeEvidenceText(evidenceBuilder.String())
	docContext := out.evidenceText
	for _, chunk := range chunks {
		docContext += NormalizeEvidenceText(chunk.Content)
	}
	docContext += NormalizeEvidenceText(doc.Knowledge.Title)
	docContext += NormalizeEvidenceText(doc.Knowledge.FileName)
	normalizeExtractionEndpoints(result)
	enrichRelationEvidence(result, chunkNorm)
	validateExtractionResult(schema, result, docContext)
	out.result = result
	return out
}

// resolveRelationEntityKey 把关系端点名称解析到已有实体的稳定键，支持别名与唯一包含匹配。
func resolveRelationEntityKey(
	entityType, name string, entityByKey map[string]*types.CompileEntity,
) (string, bool) {
	exact := CompileEntityStableKey(entityType, name)
	if _, ok := entityByKey[exact]; ok {
		return exact, true
	}
	n := NormalizeCompileName(name)
	if n == "" {
		return "", false
	}
	var matches []string
	for key, entity := range entityByKey {
		if entity.EntityType != entityType {
			continue
		}
		candidates := []string{entity.Name, entity.Label}
		candidates = append(candidates, entity.Aliases...)
		for _, raw := range candidates {
			cn := NormalizeCompileName(raw)
			if cn == "" {
				continue
			}
			if cn == n || strings.Contains(cn, n) || strings.Contains(n, cn) {
				matches = appendUniqueFlag(matches, key)
				break
			}
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return "", false
}

// normalizeExtractionEndpoints 把关系端点名称归一到抽取出的实体规范名称（别名/唯一包含匹配）。
func normalizeExtractionEndpoints(result *extractionResult) {
	if result == nil {
		return
	}
	canonical := map[string]string{}
	entities := make([]struct {
		key   string
		name  string
		label string
	}, 0, len(result.Entities))
	for _, e := range result.Entities {
		key := CompileEntityStableKey(e.Type, e.Name)
		entries := []string{e.Name, e.Label}
		entries = append(entries, e.Aliases...)
		for _, raw := range entries {
			n := NormalizeCompileName(raw)
			if n != "" {
				if _, exists := canonical[n]; !exists {
					canonical[n] = key
				}
			}
		}
		entities = append(entities, struct {
			key   string
			name  string
			label string
		}{key: key, name: NormalizeCompileName(e.Name), label: NormalizeCompileName(e.Label)})
	}
	resolve := func(entityType, name string) (string, bool) {
		n := NormalizeCompileName(name)
		if n == "" {
			return name, false
		}
		if _, ok := canonical[n]; ok {
			// 用稳定键对应的实体规范名回填
			for _, e := range result.Entities {
				if CompileEntityStableKey(e.Type, e.Name) == canonical[n] && e.Type == entityType {
					return e.Name, true
				}
			}
		}
		var matches []string
		for _, e := range entities {
			if !strings.HasPrefix(e.key, entityType+":") {
				continue
			}
			if e.name != "" && (strings.Contains(e.name, n) || strings.Contains(n, e.name)) {
				matches = appendUniqueFlag(matches, e.key)
			}
		}
		if len(matches) == 1 {
			for _, e := range result.Entities {
				if CompileEntityStableKey(e.Type, e.Name) == matches[0] {
					return e.Name, true
				}
			}
		}
		return name, false
	}
	for i := range result.Relations {
		rel := &result.Relations[i]
		if resolved, ok := resolve(rel.SourceType, rel.SourceName); ok {
			rel.SourceName = resolved
		}
		if resolved, ok := resolve(rel.TargetType, rel.TargetName); ok {
			rel.TargetName = resolved
		}
	}
}

// enrichRelationEvidence 为关系补充包含端点名称的同文档切片，保证两端都有切片证据。
func enrichRelationEvidence(result *extractionResult, chunkNorm map[string]string) {
	if result == nil {
		return
	}
	findChunk := func(name string, existing []string) string {
		n := NormalizeEvidenceText(name)
		if n == "" {
			return ""
		}
		seen := map[string]struct{}{}
		for _, id := range existing {
			seen[id] = struct{}{}
		}
		for id, content := range chunkNorm {
			if _, ok := seen[id]; ok {
				continue
			}
			if strings.Contains(content, n) {
				return id
			}
		}
		return ""
	}
	for i := range result.Relations {
		rel := &result.Relations[i]
		if cid := findChunk(rel.SourceName, rel.ChunkRefs); cid != "" {
			rel.ChunkRefs = append(rel.ChunkRefs, cid)
		}
		if cid := findChunk(rel.TargetName, rel.ChunkRefs); cid != "" {
			rel.ChunkRefs = append(rel.ChunkRefs, cid)
		}
	}
}

var compilePlaceholderValues = map[string]struct{}{
	"": {}, "未注明": {}, "待补": {}, "未知": {}, "无": {}, "n/a": {}, "-": {}, "／": {}, "/": {},
}

func isCompilePlaceholder(v interface{}) bool {
	if v == nil {
		return true
	}
	s := strings.TrimSpace(strings.ToLower(fmt.Sprint(v)))
	_, ok := compilePlaceholderValues[s]
	return ok
}

func appendUniqueFlag(flags []string, flag string) []string {
	for _, f := range flags {
		if f == flag {
			return flags
		}
	}
	return append(flags, flag)
}

func uniqueFlagSlice(flags []string) []string {
	out := make([]string, 0, len(flags))
	for _, f := range flags {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		out = appendUniqueFlag(out, f)
	}
	return out
}

// relationBusinessFlags 在 Reduce 阶段结合目标实体检查价格类关系的业务口径。
func relationBusinessFlags(relType string, target *types.CompileEntity) []string {
	if target == nil || !strings.Contains(relType, "price") {
		return nil
	}
	props := decodeStringMap(target.Properties)
	status := strings.TrimSpace(fmt.Sprint(props["status"]))
	if isCompilePlaceholder(status) || status == "未取得" {
		return []string{"关联价格条目未取得或待补"}
	}
	if _, ok := props["amount"]; !ok {
		return []string{"关联价格条目缺少金额"}
	}
	return nil
}

// validateExtractionResult 在 Map 阶段校验名称/端点证据、必填字段、占位值与业务口径。
func validateExtractionResult(schema *types.CompileSchema, result *extractionResult, evidenceText string) {
	if result == nil {
		return
	}
	objSchemas := map[string]types.CompileObjectSchema{}
	if schema != nil {
		for _, obj := range schema.Objects {
			objSchemas[obj.Name] = obj
		}
	}
	for i := range result.Entities {
		e := &result.Entities[i]
		for k, v := range e.Properties {
			if isCompilePlaceholder(v) {
				delete(e.Properties, k)
				e.QualityFlags = appendUniqueFlag(e.QualityFlags, "已忽略占位属性: "+k)
			}
		}
		name := NormalizeEvidenceText(e.Name)
		label := NormalizeEvidenceText(e.Label)
		nameFound := name != "" && strings.Contains(evidenceText, name)
		labelFound := label != "" && strings.Contains(evidenceText, label)
		aliasFound := false
		if !nameFound && !labelFound {
			for _, alias := range e.Aliases {
				n := NormalizeEvidenceText(alias)
				if n != "" && strings.Contains(evidenceText, n) {
					aliasFound = true
					break
				}
			}
		}
		if !nameFound && !labelFound && !aliasFound {
			e.QualityFlags = appendUniqueFlag(e.QualityFlags, "名称未在证据中出现")
		}
		if obj, ok := objSchemas[e.Type]; ok {
			var missing []string
			for _, attr := range obj.Attributes {
				if !attr.Required {
					continue
				}
				if _, exists := e.Properties[attr.Name]; !exists {
					missing = append(missing, attr.Name)
				}
			}
			if len(missing) > 0 {
				e.QualityFlags = appendUniqueFlag(e.QualityFlags, "缺少必填属性: "+strings.Join(missing, ","))
			}
		}
		switch e.Type {
		case "PriceItem":
			if _, ok := e.Properties["amount"]; !ok {
				e.QualityFlags = appendUniqueFlag(e.QualityFlags, "价格记录缺少金额")
			}
		case "RegionalPricing":
			_, hasTarget := e.Properties["target_price"]
			_, hasVolume := e.Properties["expected_volume"]
			if !hasTarget || !hasVolume {
				e.QualityFlags = appendUniqueFlag(e.QualityFlags, "缺少目标定价或预期销量")
			}
		}
	}
	for i := range result.Relations {
		r := &result.Relations[i]
		src := NormalizeEvidenceText(r.SourceName)
		tgt := NormalizeEvidenceText(r.TargetName)
		if src == "" || !strings.Contains(evidenceText, src) ||
			tgt == "" || !strings.Contains(evidenceText, tgt) {
			r.QualityFlags = appendUniqueFlag(r.QualityFlags, "关系端点未在证据中出现")
		}
		if r.Type == "competitor_has_price" {
			// 具体价格是否取得需在 Reduce 阶段结合目标价格条目判断。
		}
	}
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
	ctx context.Context, run *types.CompileRun, asset *types.CompileAsset,
	space *types.CompileSpace, schema *types.CompileSchema, results []*docExtraction,
) (int, int, error) {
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
			if len(allowedObjects) > 0 {
				if _, ok := allowedObjects[e.Type]; !ok {
					continue
				}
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
						QualityFlags: types.StringArray(uniqueFlagSlice(e.QualityFlags)),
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
			cand.entity.QualityFlags = mergeStringArray(cand.entity.QualityFlags, e.QualityFlags)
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
	// 读取资产全部工作区实体：既用于按稳定键合并，也用于把候选名称按已有别名解析到目标实体
	// （人工合并后的来源名称记录在目标别名中，再次构建应归并到目标而不是重建被合并实体）。
	existingAll, err := s.listAllEntities(ctx, run.TenantID, asset.ID, types.CompileInstanceFilter{})
	if err != nil {
		return 0, 0, err
	}
	existingEntityMap := map[string]*types.CompileEntity{}
	aliasIndex := map[string]*types.CompileEntity{}
	for _, e := range existingAll {
		if e == nil {
			continue
		}
		existingEntityMap[e.StableKey] = e
		names := append([]string{e.Name, e.Label}, []string(e.Aliases)...)
		for _, raw := range names {
			norm := NormalizeCompileName(raw)
			if norm == "" {
				continue
			}
			aliasKey := e.EntityType + "\x00" + norm
			if _, exists := aliasIndex[aliasKey]; !exists {
				aliasIndex[aliasKey] = e
			}
		}
	}
	resolved := make(map[string]*entityCandidate, len(candidates))
	for _, key := range keys {
		cand := candidates[key]
		if _, ok := existingEntityMap[key]; ok {
			resolved[key] = cand
			continue
		}
		norm := NormalizeCompileName(cand.entity.Name)
		if norm != "" {
			if targetEntity := aliasIndex[cand.entity.EntityType+"\x00"+norm]; targetEntity != nil {
				targetKey := targetEntity.StableKey
				if prev, exists := resolved[targetKey]; exists {
					mergeEntityCandidateInto(prev, cand)
				} else {
					resolved[targetKey] = cand
				}
				continue
			}
		}
		resolved[key] = cand
	}
	candidates = resolved
	keys = make([]string, 0, len(candidates))
	for k := range candidates {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	mergedEntities := make([]*types.CompileEntity, 0, len(candidates)+len(existingAll))
	entityIDByKey := map[string]string{}
	entityByKey := map[string]*types.CompileEntity{}
	for _, key := range keys {
		cand := candidates[key]
		existing := existingEntityMap[key]
		if existing == nil {
			cand.entity.Properties = mapToJSON(cand.properties)
			cand.entity.Conflicts = mustJSON(cand.conflicts)
			cand.entity.UpdatedAt = time.Now()
			// 高置信度自动通过：仅开关开启且无质量提示、无属性冲突时生效。
			if shouldAutoApprove(space, cand.entity.Confidence, cand.entity.QualityFlags, cand.entity.Conflicts) {
				cand.entity.ReviewStatus = types.CompileReviewStatusApproved
				cand.entity.ReviewNote = types.CompileAutoApproveNote
			}
			mergedEntities = append(mergedEntities, cand.entity)
			entityIDByKey[key] = cand.entity.ID
			entityByKey[key] = cand.entity
			continue
		}
		merged := mergeEntityWithExisting(existing, cand)
		// 已有待审实例合并后若达到条件也自动通过；已通过、已驳回或有人工草稿的保持原状态。
		if existing.ReviewStatus == types.CompileReviewStatusPending && len(existing.DraftProperties) == 0 &&
			shouldAutoApprove(space, merged.Confidence, merged.QualityFlags, merged.Conflicts) {
			merged.ReviewStatus = types.CompileReviewStatusApproved
			merged.ReviewNote = types.CompileAutoApproveNote
		}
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
			if len(allowedRelations) > 0 {
				if _, ok := allowedRelations[rel.Type]; !ok {
					continue
				}
			}
			sourceKey, ok := resolveRelationEntityKey(rel.SourceType, rel.SourceName, entityByKey)
			if !ok {
				continue
			}
			targetKey, ok := resolveRelationEntityKey(rel.TargetType, rel.TargetName, entityByKey)
			if !ok {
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
						QualityFlags:   types.StringArray(uniqueFlagSlice(append(rel.QualityFlags, relationBusinessFlags(rel.Type, entityByKey[targetKey])...))),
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
			cand.relation.QualityFlags = mergeStringArray(cand.relation.QualityFlags, append(rel.QualityFlags, relationBusinessFlags(rel.Type, entityByKey[targetKey])...))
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
			if shouldAutoApprove(space, cand.relation.Confidence, cand.relation.QualityFlags, cand.relation.Conflicts) {
				cand.relation.ReviewStatus = types.CompileReviewStatusApproved
				cand.relation.ReviewNote = types.CompileAutoApproveNote
			}
			mergedRelations = append(mergedRelations, cand.relation)
			continue
		}
		merged := mergeRelationWithExisting(existing, cand.relation, cand.properties, cand.conflicts)
		if existing.ReviewStatus == types.CompileReviewStatusPending && len(existing.DraftProperties) == 0 &&
			shouldAutoApprove(space, merged.Confidence, merged.QualityFlags, merged.Conflicts) {
			merged.ReviewStatus = types.CompileReviewStatusApproved
			merged.ReviewNote = types.CompileAutoApproveNote
		}
		mergedRelations = append(mergedRelations, merged)
	}
	if len(mergedRelations) > 0 {
		if err := s.repo.UpsertRelations(ctx, run.TenantID, mergedRelations); err != nil {
			return 0, 0, err
		}
	}
	return len(mergedEntities), len(mergedRelations), nil
}

// mergeEntityCandidateInto 把同一目标键下的多个候选实体合并为一个候选。
func mergeEntityCandidateInto(dst, src *entityCandidate) {
	if dst == nil || src == nil {
		return
	}
	mergeProperties(dst.properties, &dst.conflicts, src.properties, src.entity.Confidence,
		[]string(src.entity.SourceRefs), []string(src.entity.ChunkRefs))
	for _, c := range src.conflicts {
		dst.conflicts = appendConflict(dst.conflicts, c)
	}
	dst.entity.QualityFlags = mergeStringArray(dst.entity.QualityFlags, src.entity.QualityFlags)
	dst.entity.SourceRefs = mergeStringArray(dst.entity.SourceRefs, src.entity.SourceRefs)
	dst.entity.ChunkRefs = mergeStringArray(dst.entity.ChunkRefs, src.entity.ChunkRefs)
	aliasExtra := append([]string{src.entity.Name}, []string(src.entity.Aliases)...)
	dst.entity.Aliases = mergeAliases(dst.entity.Name, dst.entity.Aliases, aliasExtra)
	if src.entity.Confidence > dst.entity.Confidence {
		dst.entity.Confidence = src.entity.Confidence
	}
}

func mergeEntityWithExisting(existing *types.CompileEntity, cand *entityCandidate) *types.CompileEntity {
	merged := *existing
	merged.Aliases = mergeAliases(merged.Name, merged.Aliases, cand.entity.Aliases)
	merged.QualityFlags = mergeStringArray(merged.QualityFlags, cand.entity.QualityFlags)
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
	merged.QualityFlags = mergeStringArray(merged.QualityFlags, cand.QualityFlags)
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

// shouldAutoApprove 判断实例是否满足高置信度自动通过条件：
// 空间开关开启、置信度达到阈值、无质量提示、无属性冲突。
func shouldAutoApprove(
	space *types.CompileSpace, confidence float64, flags types.StringArray, conflicts types.JSON,
) bool {
	if space == nil || !space.AutoApproveEnabled {
		return false
	}
	threshold := space.AutoApproveThreshold
	if threshold <= 0 || threshold > 1 {
		threshold = types.CompileDefaultAutoApproveThreshold
	}
	if confidence < threshold {
		return false
	}
	if len(flags) > 0 || len(decodeConflicts(conflicts)) > 0 {
		return false
	}
	return true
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
