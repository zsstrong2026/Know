package compile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/infrastructure/docparser"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// CompileMaxUploadFiles 是单次提示词 / Schema 辅助文件上传数量上限。
	CompileMaxUploadFiles = 5
	// CompileMaxUploadFileBytes 是单个上传文件大小上限（20MB）。
	CompileMaxUploadFileBytes = 20 << 20
	compileEvidenceMaxRunes   = 8000
)

var compileTextFileExts = map[string]struct{}{
	".txt": {}, ".md": {}, ".markdown": {}, ".json": {},
	".yaml": {}, ".yml": {}, ".ttl": {},
}

// SkillStatusProvider 查询技能目录在各沙箱的安装状态，由容器注入。
type SkillStatusProvider interface {
	ListSkillInstallations(ctx context.Context, tenantID uint64, catalogID string) ([]*types.CompileSkillInstallation, error)
}

// ListPublishedAssetInfos 返回全局可见的已发布编译资产（用于 SOP / 会议 / 工作台引用入口）。
func (s *Service) ListPublishedAssetInfos(ctx context.Context, kind string) ([]*types.CompilePublishedAssetInfo, error) {
	assets, err := s.ListPublishedAssets(ctx, kind)
	if err != nil {
		return nil, err
	}
	spaces, err := s.ListSpaces(ctx)
	if err != nil {
		return nil, err
	}
	spaceNames := make(map[string]string, len(spaces))
	for _, space := range spaces {
		if space != nil {
			spaceNames[space.ID] = space.Name
		}
	}
	out := make([]*types.CompilePublishedAssetInfo, 0, len(assets))
	for _, asset := range assets {
		if asset == nil {
			continue
		}
		out = append(out, &types.CompilePublishedAssetInfo{
			Asset:     asset,
			SpaceName: spaceNames[asset.SpaceID],
		})
	}
	return out, nil
}

// ParseCompileFiles 解析上传的提示词 / Schema 辅助文件：文本类直接读取，
// DOCX / PDF 复用本地 anydoc 解析；单文件失败不影响其他文件。
func (s *Service) ParseCompileFiles(
	ctx context.Context, files []*types.CompileUploadFile,
) (*types.CompileFileParseResponse, error) {
	if len(files) == 0 {
		return nil, compileBadRequest("at least one file is required")
	}
	if len(files) > CompileMaxUploadFiles {
		return nil, compileBadRequest(fmt.Sprintf("at most %d files are allowed", CompileMaxUploadFiles))
	}
	resp := &types.CompileFileParseResponse{Files: make([]*types.CompileParsedFile, 0, len(files))}
	reader := docparser.NewAnydocReader(nil, nil)
	for _, file := range files {
		item := &types.CompileParsedFile{}
		if file == nil {
			continue
		}
		item.Name = file.Name
		if len(file.Content) == 0 {
			item.Kind = "text"
			item.Error = "file is empty"
			resp.Files = append(resp.Files, item)
			continue
		}
		if len(file.Content) > CompileMaxUploadFileBytes {
			item.Kind = "text"
			item.Error = "file exceeds 20MB limit"
			resp.Files = append(resp.Files, item)
			continue
		}
		ext := strings.ToLower(filepath.Ext(file.Name))
		switch {
		case ext == ".json" || ext == ".yaml" || ext == ".yml":
			item.Kind = "schema"
			item.Text = cleanUploadedText(string(file.Content))
		case isCompileTextExt(ext):
			item.Kind = "text"
			item.Text = cleanUploadedText(string(file.Content))
		case ext == ".pdf" || ext == ".docx" || ext == ".doc":
			item.Kind = "text"
			result, err := reader.Read(ctx, &types.ReadRequest{
				FileContent: file.Content,
				FileName:    file.Name,
				FileType:    strings.TrimPrefix(ext, "."),
			})
			if err != nil || result == nil {
				if err != nil {
					item.Error = err.Error()
				} else {
					item.Error = "failed to parse document"
				}
			} else {
				item.Text = cleanUploadedText(result.MarkdownContent)
			}
		default:
			item.Kind = "text"
			item.Error = "unsupported file type: " + ext
		}
		resp.Files = append(resp.Files, item)
	}
	return resp, nil
}

func isCompileTextExt(ext string) bool {
	_, ok := compileTextFileExts[ext]
	return ok
}

func cleanUploadedText(text string) string {
	text = strings.TrimPrefix(text, "\ufeff")
	return strings.TrimSpace(strings.ToValidUTF8(text, ""))
}

// GetInstanceEvidence 返回实例的来源文档 / 切片原文与冲突候选（支持真实切片与 Wiki 虚拟切片）。
func (s *Service) GetInstanceEvidence(
	ctx context.Context, assetID, kind, instanceID string,
) (*types.CompileInstanceEvidenceResponse, error) {
	asset, shared, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	kind = strings.TrimSpace(kind)
	var (
		name         string
		instType     string
		confidence   float64
		reviewStatus string
		sourceRefs   types.StringArray
		chunkRefs    types.StringArray
		rawConflicts types.JSON
	)
	switch kind {
	case "entity":
		entity, getErr := s.repo.GetEntity(ctx, asset.TenantID, strings.TrimSpace(instanceID))
		if getErr != nil || entity == nil || entity.AssetID != asset.ID {
			return nil, compileNotFound("compile entity not found")
		}
		name, instType = entity.Name, entity.EntityType
		confidence, reviewStatus = entity.Confidence, entity.ReviewStatus
		sourceRefs, chunkRefs, rawConflicts = entity.SourceRefs, entity.ChunkRefs, entity.Conflicts
	case "relation":
		rel, getErr := s.repo.GetRelation(ctx, asset.TenantID, strings.TrimSpace(instanceID))
		if getErr != nil || rel == nil || rel.AssetID != asset.ID {
			return nil, compileNotFound("compile relation not found")
		}
		name, instType = rel.Name, rel.RelationType
		confidence, reviewStatus = rel.Confidence, rel.ReviewStatus
		sourceRefs, chunkRefs, rawConflicts = rel.SourceRefs, rel.ChunkRefs, rel.Conflicts
	default:
		return nil, compileBadRequest("kind must be entity or relation")
	}

	resp := &types.CompileInstanceEvidenceResponse{
		AssetID: asset.ID, Kind: kind, InstanceID: instanceID,
		Name: name, Type: instType, Confidence: confidence, ReviewStatus: reviewStatus,
		SourceRefs: sourceRefs, ChunkRefs: chunkRefs,
		Chunks: make([]*types.CompileEvidenceChunk, 0, len(chunkRefs)),
	}
	if len(rawConflicts) > 0 {
		var conflicts []types.CompileConflict
		if json.Unmarshal(rawConflicts, &conflicts) == nil && len(conflicts) > 0 {
			resp.Conflicts = conflicts
		}
	}

	// 真实切片：仅返回属于资产来源知识库 / 文档的切片，避免跨库越权读取。
	allowedKBs := map[string]struct{}{}
	for _, id := range compileAssetKBIDs(asset.SourceRefs) {
		allowedKBs[id] = struct{}{}
	}
	allowedDocs := map[string]struct{}{}
	for _, id := range compileAssetDocRefs(asset.SourceRefs) {
		if !strings.HasPrefix(id, "wiki:") {
			allowedDocs[id] = struct{}{}
		}
	}
	realChunks := map[string]*types.Chunk{}
	if s.chunkRepo != nil && len(chunkRefs) > 0 {
		chunks, chunkErr := s.chunkRepo.ListChunksByIDOnly(ctx, chunkRefs)
		if chunkErr == nil {
			for _, chunk := range chunks {
				if chunk == nil || chunk.ID == "" {
					continue
				}
				_, kbOK := allowedKBs[chunk.KnowledgeBaseID]
				_, docOK := allowedDocs[chunk.KnowledgeID]
				if !kbOK && !docOK {
					continue
				}
				realChunks[chunk.ID] = chunk
			}
		}
	}
	// Wiki 虚拟切片：按实例来源中的 wiki 引用还原页面段落。
	wikiChunks := map[string]*types.CompileEvidenceChunk{}
	if s.wikiRepo != nil {
		for _, ref := range sourceRefs {
			if !strings.HasPrefix(ref, "wiki:") {
				continue
			}
			kbID, slug, version, ok := parseCompileWikiRef(ref)
			if !ok {
				continue
			}
			page, pageErr := s.wikiRepo.GetPageBySlug(ctx, kbID, slug)
			if pageErr != nil || page == nil {
				continue
			}
			for _, chunk := range buildWikiCompileChunks(page) {
				wikiChunks[chunk.ID] = &types.CompileEvidenceChunk{
					ChunkID:     chunk.ID,
					Content:     truncateRunes(chunk.Content, compileEvidenceMaxRunes),
					Source:      "wiki",
					WikiSlug:    slug,
					WikiVersion: version,
				}
			}
		}
	}
	titleCache := map[string]string{}
	for _, chunkID := range chunkRefs {
		if chunk, ok := realChunks[chunkID]; ok {
			title := titleCache[chunk.KnowledgeID]
			if title == "" && !shared && s.knowledgeService != nil {
				if knowledge, kErr := s.knowledgeService.GetKnowledgeByID(ctx, chunk.KnowledgeID); kErr == nil && knowledge != nil {
					title = firstNonEmpty(knowledge.Title, knowledge.FileName)
				}
				titleCache[chunk.KnowledgeID] = title
			}
			resp.Chunks = append(resp.Chunks, &types.CompileEvidenceChunk{
				ChunkID:        chunk.ID,
				KnowledgeID:    chunk.KnowledgeID,
				KnowledgeTitle: title,
				Content:        truncateRunes(chunk.Content, compileEvidenceMaxRunes),
				StartAt:        chunk.StartAt,
				EndAt:          chunk.EndAt,
				Source:         "chunk",
			})
			continue
		}
		if wikiChunk, ok := wikiChunks[chunkID]; ok {
			resp.Chunks = append(resp.Chunks, wikiChunk)
			continue
		}
		resp.MissingChunks = append(resp.MissingChunks, chunkID)
	}
	return resp, nil
}

// GetSkillStatus 返回编译 Skill 在各沙箱配置的安装状态。
func (s *Service) GetSkillStatus(ctx context.Context, skillID string) (*types.CompileSkillStatusResponse, error) {
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil, compileForbidden("missing tenant context")
	}
	skill, err := s.repo.GetSkill(ctx, tenantID, strings.TrimSpace(skillID))
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile skill not found")
		}
		return nil, err
	}
	if _, err := s.requireSpace(ctx, skill.SpaceID); err != nil {
		return nil, err
	}
	if skill.AssetID != "" {
		if _, err := s.requireAsset(ctx, skill.AssetID); err != nil {
			return nil, err
		}
	}
	resp := &types.CompileSkillStatusResponse{
		SkillID:       skill.ID,
		CatalogID:     skill.CatalogID,
		Installations: []*types.CompileSkillInstallation{},
	}
	if strings.TrimSpace(skill.CatalogID) == "" || s.skillStatus == nil {
		return resp, nil
	}
	installations, err := s.skillStatus.ListSkillInstallations(ctx, tenantID, skill.CatalogID)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(installations, func(i, j int) bool {
		if installations[i] == nil || installations[j] == nil {
			return false
		}
		return installations[i].SandboxConfigID < installations[j].SandboxConfigID
	})
	for _, item := range installations {
		if item != nil {
			resp.Installations = append(resp.Installations, item)
		}
	}
	return resp, nil
}
