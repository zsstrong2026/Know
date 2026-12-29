package compile

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// compileSkillEmbeddedMaxBytes 自包含数据包大小上限，避免技能目录与数据库存储过大。
const compileSkillEmbeddedMaxBytes = 16 << 20

// compileSkillSlugMaxRunes 资产名在 Skill 名称中的最大长度，避免名称过长超出 Skill 名称上限。
const compileSkillSlugMaxRunes = 32

// compileSkillName 生成可读且唯一的 Skill 名称：compile-<资产名 slug>-<资产 ID 短码>。
// 资产名保留中英文与数字，其余字符归一为连字符；短码保证同名资产在技能目录中不互相覆盖。
func compileSkillName(asset *types.CompileAsset) string {
	shortID := compileSkillShortID(asset.ID)
	slug := compileSkillSlug(asset.Name)
	// 资产名为空或命中 Skill 校验的保留词时，退回短码命名
	if slug == "" || strings.Contains(slug, "anthropic") || strings.Contains(slug, "claude") {
		return "compile-" + shortID
	}
	return "compile-" + slug + "-" + shortID
}

// compileSkillSlug 把资产名清洗为 Skill 名称片段，仅保留字母（含中文）、数字与连字符。
func compileSkillSlug(name string) string {
	var b strings.Builder
	lastHyphen := true // 开头不写连字符
	count := 0
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if count >= compileSkillSlugMaxRunes {
			break
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastHyphen = false
			count++
			continue
		}
		// 连续的非字母数字字符只归一为一个连字符
		if !lastHyphen {
			b.WriteByte('-')
			lastHyphen = true
			count++
		}
	}
	return strings.Trim(b.String(), "-")
}

// compileSkillShortID 取资产 ID 的字母数字前缀作为短码。
func compileSkillShortID(assetID string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(assetID) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() == 6 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "asset"
	}
	return b.String()
}

// normalizeCompileSkillMode 规范化 Skill 数据模式；缺省为自包含数据包。
func normalizeCompileSkillMode(mode string) (string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		return types.CompileSkillModeEmbedded, nil
	}
	switch mode {
	case types.CompileSkillModeEmbedded, types.CompileSkillModeQueryOnly:
		return mode, nil
	default:
		return "", compileBadRequest("unsupported skill mode")
	}
}

// SkillRegistrar 是轻量 Skill 注册到工作区技能目录的窄接口，由容器注入。
type SkillRegistrar interface {
	RegisterCatalogFromArchive(ctx context.Context, tenantID uint64, archive []byte) (catalogID string, err error)
	DeleteCatalog(ctx context.Context, tenantID uint64, catalogID string) error
}

// CatalogSkillReader 读取工作区技能目录中 Skill 的 SKILL.md 正文，供编译会话调用自定义 Skill。
// 作为可选能力由容器适配器实现，未实现时会话只能调用官方 Skill。
type CatalogSkillReader interface {
	ReadCatalogSkillMD(ctx context.Context, tenantID uint64, catalogID string) (name, content string, err error)
}

// SkillInstaller 是把目录 Skill 安装到沙箱配置的窄接口，由容器复用现有安装链路注入。
type SkillInstaller interface {
	InstallCatalogToConfigs(
		ctx context.Context, tenantID uint64, catalogID string, configIDs []string,
	) (*types.CompileCatalogInstallResult, error)
}

// ListSkills 列出空间已生成的轻量 Skill 指令包（不含二进制内容）。
func (s *Service) ListSkills(ctx context.Context, spaceID string) ([]*types.CompileSkill, error) {
	if _, err := s.requireSpace(ctx, spaceID); err != nil {
		return nil, err
	}
	return s.repo.ListSkillsBySpace(ctx, compileTenantID(ctx), spaceID)
}

// GenerateSkill 为已发布的本体实例资产生成轻量 Skill 指令包并注册到工作区技能目录。
func (s *Service) GenerateSkill(
	ctx context.Context, spaceID string, req *types.GenerateCompileSkillRequest,
) (*types.CompileSkill, error) {
	if _, err := s.requireSpace(ctx, spaceID); err != nil {
		return nil, err
	}
	if req == nil || strings.TrimSpace(req.AssetID) == "" {
		return nil, compileBadRequest("asset_id is required")
	}
	asset, err := s.requireAsset(ctx, strings.TrimSpace(req.AssetID))
	if err != nil {
		return nil, err
	}
	if asset.SpaceID != spaceID {
		return nil, compileNotFound("compile asset not found")
	}
	if !isCompileInstanceKind(asset.Kind) {
		return nil, compileBadRequest("lightweight skill requires an instance asset")
	}
	if s.skillRegistrar == nil {
		return nil, compileBadRequest("skill catalog is not configured")
	}
	revision, entities, relations, err := s.loadPublishedSnapshots(ctx, asset)
	if err != nil {
		return nil, err
	}
	mode, err := normalizeCompileSkillMode(req.Mode)
	if err != nil {
		return nil, err
	}
	name := compileSkillName(asset)
	version := fmt.Sprintf("1.%d.0", revision.Version)
	var description string
	var archive []byte
	if mode == types.CompileSkillModeEmbedded {
		schema, schemaErr := s.loadAssetSchemaOptional(ctx, asset)
		if schemaErr != nil {
			return nil, schemaErr
		}
		description = fmt.Sprintf("本体语义编译资产「%s」的自包含 Skill 数据包：内含 Schema 与已发布实例快照，可离线检索，也可通过 MCP / REST 在线查询。", asset.Name)
		archive, err = buildEmbeddedSkillArchive(name, version, description, asset, revision, schema, entities, relations)
	} else {
		description = fmt.Sprintf("本体语义编译资产「%s」的轻量指令包：通过 MCP / REST 工具在线查询已发布资产。", asset.Name)
		archive, err = buildLightSkillArchive(name, version, description, asset, spaceID, len(entities), len(relations))
	}
	if err != nil {
		return nil, err
	}
	catalogID, err := s.skillRegistrar.RegisterCatalogFromArchive(ctx, compileTenantID(ctx), archive)
	if err != nil {
		return nil, fmt.Errorf("register compile skill to catalog: %w", err)
	}
	now := time.Now()
	caller := compileCaller(ctx)
	existing, err := s.repo.FindSkillByAsset(ctx, compileTenantID(ctx), spaceID, asset.ID)
	if err != nil {
		return nil, err
	}
	var skill *types.CompileSkill
	if existing == nil {
		skill = &types.CompileSkill{
			ID:          uuid.NewString(),
			TenantID:    compileTenantID(ctx),
			SpaceID:     spaceID,
			AssetID:     asset.ID,
			CatalogID:   catalogID,
			Name:        name,
			Description: description,
			Archive:     archive,
			CreatedBy:   caller.UserID,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.CreateSkill(ctx, skill); err != nil {
			return nil, err
		}
	} else {
		oldCatalogID, oldName := existing.CatalogID, existing.Name
		existing.CatalogID = catalogID
		existing.Name = name
		existing.Description = description
		existing.Archive = archive
		existing.UpdatedAt = now
		if err := s.repo.UpdateSkill(ctx, existing); err != nil {
			return nil, err
		}
		// 名称变化后清理旧目录条目，避免技能目录残留旧名称（旧条目已有安装记录时删除会被拒绝，忽略即可）
		if oldCatalogID != "" && oldCatalogID != catalogID && oldName != name {
			if delErr := s.skillRegistrar.DeleteCatalog(ctx, compileTenantID(ctx), oldCatalogID); delErr != nil {
				logger.Warnf(ctx, "compile skill %s: delete stale catalog %s failed: %v", existing.ID, oldCatalogID, delErr)
			}
		}
		skill = existing
	}
	s.logAudit(ctx, types.AuditActionCompileSkillGenerated, spaceID, skill.ID,
		map[string]interface{}{"asset_id": asset.ID, "catalog_id": catalogID, "name": name})
	return skill, nil
}

// InstallSkill 把编译轻量 Skill 安装到指定沙箱配置（复用现有快照安装链路）。
// 安装是异步的：installs 中的配置已启动安装，errors 中的配置未启动；
// 未启动配置保持原有镜像快照，不会切换到未完成安装的版本。
func (s *Service) InstallSkill(
	ctx context.Context, skillID string, req *types.InstallCompileSkillRequest,
) (*types.CompileSkillInstallResponse, error) {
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
	space, err := s.requireSpace(ctx, skill.SpaceID)
	if err != nil {
		return nil, err
	}
	if skill.AssetID != "" {
		if _, err := s.requireAsset(ctx, skill.AssetID); err != nil {
			return nil, err
		}
	}
	if req == nil {
		return nil, compileBadRequest("sandbox_config_ids is required")
	}
	configIDs := cleanCompileScopeIDs(req.SandboxConfigIDs)
	if len(configIDs) == 0 {
		return nil, compileBadRequest("at least one sandbox config is required")
	}
	if strings.TrimSpace(skill.CatalogID) == "" {
		return nil, compileBadRequest("compile skill has not been registered to the skill catalog")
	}
	if s.skillInstaller == nil {
		return nil, compileBadRequest("skill installer is not configured")
	}
	result, installErr := s.skillInstaller.InstallCatalogToConfigs(ctx, tenantID, skill.CatalogID, configIDs)
	if result == nil {
		if installErr != nil {
			return nil, installErr
		}
		result = &types.CompileCatalogInstallResult{}
	}
	resp := &types.CompileSkillInstallResponse{
		SkillID:   skill.ID,
		CatalogID: skill.CatalogID,
		Installs:  map[string]string{},
		Errors:    map[string]string{},
		Started:   []string{},
	}
	for cfgID, installedID := range result.Installs {
		if cfgID != "" {
			resp.Installs[cfgID] = installedID
			resp.Started = append(resp.Started, cfgID)
		}
	}
	sort.Strings(resp.Started)
	failedIDs := make([]string, 0, len(result.Errors))
	for cfgID, msg := range result.Errors {
		if cfgID == "" {
			continue
		}
		resp.Errors[cfgID] = msg
		failedIDs = append(failedIDs, cfgID)
	}
	sort.Strings(failedIDs)
	for _, cfgID := range failedIDs {
		resp.Failed = append(resp.Failed, cfgID+": "+resp.Errors[cfgID])
	}
	if len(resp.Errors) == 0 {
		resp.Errors = nil
	}
	resp.Success = len(resp.Failed) == 0
	if !resp.Success {
		resp.RollbackNote = "未启动的沙箱保持原有镜像快照，不会切换到未完成安装的版本，可修复后重试。"
	} else if installErr != nil {
		return nil, installErr
	}
	s.logAudit(ctx, types.AuditActionCompileSkillInstalled, space.ID, skill.ID,
		map[string]interface{}{"catalog_id": skill.CatalogID, "installs": len(resp.Installs), "errors": len(resp.Failed)})
	return resp, nil
}

// DownloadSkill 下载已生成的轻量 Skill ZIP 指令包。
func (s *Service) DownloadSkill(ctx context.Context, skillID string) (*types.CompileExportResult, error) {
	skill, err := s.repo.GetSkill(ctx, compileTenantID(ctx), strings.TrimSpace(skillID))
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
	return &types.CompileExportResult{
		Filename:    skill.Name + ".zip",
		ContentType: "application/zip",
		Data:        skill.Archive,
	}, nil
}

// buildLightSkillArchive 生成只含 SKILL.md 的轻量指令包（与 P0 ZIP 相同的单层目录结构）。
func buildLightSkillArchive(
	name, version, description string,
	asset *types.CompileAsset,
	spaceID string,
	entityCount, relationCount int,
) ([]byte, error) {
	md := buildLightSkillMarkdown(name, version, description, asset, spaceID, entityCount, relationCount)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name + "/SKILL.md")
	if err != nil {
		return nil, err
	}
	if _, err := w.Write([]byte(md)); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildLightSkillMarkdown(
	name, version, description string,
	asset *types.CompileAsset,
	spaceID string,
	entityCount, relationCount int,
) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	fmt.Fprintf(&b, "slug: %s\n", name)
	fmt.Fprintf(&b, "version: %s\n", version)
	fmt.Fprintf(&b, "description: %s\n", strings.ReplaceAll(description, "\n", " "))
	b.WriteString("---\n\n")
	b.WriteString("# 本体语义编译资产（轻量指令包）\n\n")
	b.WriteString("本指令包只包含 `SKILL.md`，不携带离线数据；需要离线/自包含数据时，请改为生成「自包含数据包」或在编译空间导出 ZIP。\n\n")
	b.WriteString("## 资产信息\n\n")
	fmt.Fprintf(&b, "- 资产名称：%s\n", asset.Name)
	fmt.Fprintf(&b, "- 资产 ID：`%s`\n", asset.ID)
	fmt.Fprintf(&b, "- 编译空间 ID：`%s`\n", spaceID)
	fmt.Fprintf(&b, "- 资产版本：v%d\n", asset.CurrentVersion)
	fmt.Fprintf(&b, "- 对象实例：%d\n", entityCount)
	fmt.Fprintf(&b, "- 关系实例：%d\n\n", relationCount)
	b.WriteString("## 标准查询入口（在线）\n\n")
	b.WriteString("### MCP 工具（推荐）\n\n")
	b.WriteString("- `compile_list_assets`：列出当前工作区已发布的编译资产。\n")
	b.WriteString("- `compile_query_asset`：按 `asset_id` 查询已发布版本快照；支持 `entity_type` / `relation_type` / `query` / `entity_keys` / `limit` / `include_schema`。\n\n")
	b.WriteString("### REST API\n\n")
	fmt.Fprintf(&b, "- `GET /api/v1/compile/spaces/%s/assets`：列出空间资产。\n", spaceID)
	fmt.Fprintf(&b, "- `POST /api/v1/compile/assets/%s/query`：查询已发布快照。\n", asset.ID)
	fmt.Fprintf(&b, "- `GET /api/v1/compile/assets/%s/export?format=zip|json|yaml|ttl`：导出资产。\n\n", asset.ID)
	b.WriteString("### 查询参数示例\n\n")
	fmt.Fprintf(&b, "```json\n{\"asset_id\":\"%s\",\"entity_type\":\"\",\"query\":\"关键词\",\"limit\":20,\"include_schema\":true}\n```\n\n", asset.ID)
	b.WriteString("## 使用要求\n\n")
	b.WriteString("1. 先调用 `compile_query_asset`（`include_schema=true`）了解对象与关系定义，再按类型检索实例。\n")
	b.WriteString("2. 回答中引用实例时，保留 `source_refs` 与 `chunk_refs` 作为来源证据。\n")
	b.WriteString("3. 不要编造数据中不存在的对象、属性或关系；草稿与已下线资产不可查询。\n")
	return b.String()
}

// buildEmbeddedSkillArchive 生成自包含数据包：SKILL.md + Schema + 已发布实例快照 + 清单。
func buildEmbeddedSkillArchive(
	name, version, description string,
	asset *types.CompileAsset,
	revision *types.CompileAssetRevision,
	schema *types.CompileSchema,
	entities []*types.CompileEntityRevision,
	relations []*types.CompileRelationRevision,
) ([]byte, error) {
	if schema == nil {
		schema = &types.CompileSchema{}
	}
	schemaJSON, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return nil, err
	}
	schemaYAML, err := yaml.Marshal(schema)
	if err != nil {
		return nil, err
	}
	entBuf, relBuf, err := marshalSnapshotJSONL(entities, relations)
	if err != nil {
		return nil, err
	}
	files := []string{
		"SKILL.md", "manifest.json", "schema.json", "schema.yaml",
		"entities.jsonl", "relations.jsonl",
	}
	manifest := map[string]interface{}{
		"asset_id":     asset.ID,
		"asset_name":   asset.Name,
		"version":      asset.CurrentVersion,
		"revision_id":  revision.ID,
		"mode":         types.CompileSkillModeEmbedded,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"files":        files,
		"counts": map[string]interface{}{
			"objects":             len(schema.Objects),
			"relations":           len(schema.Relations),
			"entities":            len(entities),
			"relations_instances": len(relations),
		},
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	md := buildEmbeddedSkillMarkdown(name, version, description, asset, len(entities), len(relations))
	contents := map[string][]byte{
		"SKILL.md":        []byte(md),
		"manifest.json":   manifestJSON,
		"schema.json":     schemaJSON,
		"schema.yaml":     schemaYAML,
		"entities.jsonl":  entBuf.Bytes(),
		"relations.jsonl": relBuf.Bytes(),
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, fileName := range files {
		w, err := zw.Create(name + "/" + fileName)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(contents[fileName]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > compileSkillEmbeddedMaxBytes {
		return nil, compileBadRequest(fmt.Sprintf(
			"embedded skill data exceeds %d MiB; choose query_only mode or export ZIP instead",
			compileSkillEmbeddedMaxBytes>>20,
		))
	}
	return buf.Bytes(), nil
}

func buildEmbeddedSkillMarkdown(
	name, version, description string,
	asset *types.CompileAsset,
	entityCount, relationCount int,
) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	fmt.Fprintf(&b, "slug: %s\n", name)
	fmt.Fprintf(&b, "version: %s\n", version)
	fmt.Fprintf(&b, "description: %s\n", strings.ReplaceAll(description, "\n", " "))
	b.WriteString("---\n\n")
	b.WriteString("# 本体语义编译资产（自包含数据包）\n\n")
	b.WriteString("本数据包内含本体 Schema 与已发布实例快照，可离线检索；也可通过标准查询入口在线查询最新已发布版本。\n\n")
	b.WriteString("## 资产信息\n\n")
	fmt.Fprintf(&b, "- 资产名称：%s\n", asset.Name)
	fmt.Fprintf(&b, "- 资产 ID：`%s`\n", asset.ID)
	fmt.Fprintf(&b, "- 资产版本：v%d\n", asset.CurrentVersion)
	fmt.Fprintf(&b, "- 对象实例：%d\n", entityCount)
	fmt.Fprintf(&b, "- 关系实例：%d\n\n", relationCount)
	b.WriteString("## 数据文件\n\n")
	b.WriteString("- `schema.json` / `schema.yaml`：本体 Schema，定义对象类型、属性与关系类型。\n")
	b.WriteString("- `entities.jsonl`：已发布对象实例，每行一条 JSON，包含 stable_key / entity_type / name / properties / source_refs / chunk_refs / confidence。\n")
	b.WriteString("- `relations.jsonl`：已发布关系实例，每行一条 JSON，通过 source_entity_key / target_entity_key 关联对象实例。\n")
	b.WriteString("- `manifest.json`：资产清单、版本与计数。\n\n")
	b.WriteString("## 本地查询方式（离线）\n\n")
	b.WriteString("1. 先读取 `schema.json` 了解对象类型、属性与关系定义。\n")
	b.WriteString("2. 在 `entities.jsonl` 中按 `entity_type` / `name` / `stable_key` 检索对象实例，例如：`jq -c 'select(.entity_type==\"产品\")' entities.jsonl`。\n")
	b.WriteString("3. 在 `relations.jsonl` 中按 `source_entity_key` / `target_entity_key` 关联对象实例。\n\n")
	b.WriteString("## 标准查询入口（在线，获取最新已发布版本）\n\n")
	b.WriteString("### MCP 工具（推荐）\n\n")
	b.WriteString("- `compile_list_assets`：列出当前工作区已发布的编译资产。\n")
	b.WriteString("- `compile_query_asset`：按 `asset_id` 查询已发布版本快照；支持 `entity_type` / `relation_type` / `query` / `entity_keys` / `limit` / `include_schema`。\n\n")
	b.WriteString("### REST API\n\n")
	fmt.Fprintf(&b, "- `POST /api/v1/compile/assets/%s/query`：查询已发布快照。\n", asset.ID)
	fmt.Fprintf(&b, "- `GET /api/v1/compile/assets/%s/export?format=zip|json|yaml|ttl`：导出资产。\n\n", asset.ID)
	b.WriteString("## 使用要求\n\n")
	b.WriteString("1. 本地数据优先读取随包文件；需要最新发布内容时使用在线标准查询入口。\n")
	b.WriteString("2. 回答中引用实例时，保留 `source_refs` 与 `chunk_refs` 作为来源证据。\n")
	b.WriteString("3. 不要编造数据文件中不存在的对象、属性或关系。\n")
	return b.String()
}
