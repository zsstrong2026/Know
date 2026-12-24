package compile

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Tencent/WeKnora/internal/types"
)

func (s *Service) ExportAsset(ctx context.Context, assetID, format string) (*types.CompileExportResult, error) {
	asset, shared, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if !shared {
		_ = s.refreshSourceState(ctx, asset)
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "zip"
	}
	var result *types.CompileExportResult
	switch format {
	case "zip":
		result, err = s.exportZIP(ctx, asset)
	case "json":
		result, err = s.exportJSON(ctx, asset)
	case "yaml":
		result, err = s.exportYAML(ctx, asset)
	case "ttl":
		result, err = s.exportTTL(ctx, asset)
	default:
		return nil, compileBadRequest("unsupported export format")
	}
	if err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileAssetExported, asset.SpaceID, asset.ID,
		map[string]interface{}{"format": format})
	return result, nil
}

func (s *Service) loadPublishedSnapshots(
	ctx context.Context, asset *types.CompileAsset,
) (*types.CompileAssetRevision, []*types.CompileEntityRevision, []*types.CompileRelationRevision, error) {
	if !isCompileInstanceKind(asset.Kind) {
		return nil, nil, nil, compileBadRequest("export requires an instance asset")
	}
	if asset.Status != types.CompileAssetStatusPublished || asset.CurrentVersion <= 0 {
		return nil, nil, nil, compileConflict("publish the asset before exporting")
	}
	revision, err := s.repo.GetAssetRevision(ctx, asset.TenantID, asset.ID, asset.CurrentVersion)
	if err != nil {
		return nil, nil, nil, err
	}
	entities, err := s.repo.ListEntitySnapshots(ctx, asset.TenantID, asset.ID, revision.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	relations, err := s.repo.ListRelationSnapshots(ctx, asset.TenantID, asset.ID, revision.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	return revision, entities, relations, nil
}

// loadAssetSchemaOptional 读取资产 Schema；知识图谱资产没有独立 Schema，返回空 Schema。
func (s *Service) loadAssetSchemaOptional(ctx context.Context, asset *types.CompileAsset) (*types.CompileSchema, error) {
	if asset.Kind == types.CompileAssetKindKnowledgeGraph {
		return &types.CompileSchema{}, nil
	}
	return s.loadAssetSchema(ctx, asset)
}

func (s *Service) loadAssetSchema(ctx context.Context, asset *types.CompileAsset) (*types.CompileSchema, error) {
	schemaAssetID := asset.ID
	if asset.Kind == types.CompileAssetKindOntology {
		schemaAssetID = asset.SchemaAssetID
	}
	if schemaAssetID == "" {
		return nil, compileBadRequest("schema asset not found")
	}
	schemaAsset, err := s.repo.GetAsset(ctx, asset.TenantID, schemaAssetID)
	if err != nil || schemaAsset == nil {
		return nil, compileBadRequest("schema asset not found")
	}
	schema, err := decodeSchema(schemaAsset.Content)
	if err != nil {
		return nil, fmt.Errorf("decode ontology schema: %w", err)
	}
	return schema, nil
}

func (s *Service) exportZIP(ctx context.Context, asset *types.CompileAsset) (*types.CompileExportResult, error) {
	revision, entities, relations, err := s.loadPublishedSnapshots(ctx, asset)
	if err != nil {
		return nil, err
	}
	schema, err := s.loadAssetSchemaOptional(ctx, asset)
	if err != nil {
		return nil, err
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
	manifest := map[string]interface{}{
		"asset_id":    asset.ID,
		"asset_name":  asset.Name,
		"version":     revision.Version,
		"revision_id": revision.ID,
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"files": []string{
			"SKILL.md", "manifest.json", "schema.json", "schema.yaml",
			"entities.jsonl", "relations.jsonl",
		},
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
	skillName := "compile-" + strings.ToLower(strings.ReplaceAll(asset.ID[:8], "-", ""))
	skillMD := buildSkillMarkdown(skillName, asset, len(entities), len(relations))
	folder := skillName + "/"

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	files := []struct {
		name string
		data []byte
	}{
		{"SKILL.md", []byte(skillMD)},
		{"manifest.json", manifestJSON},
		{"schema.json", schemaJSON},
		{"schema.yaml", schemaYAML},
		{"entities.jsonl", entBuf.Bytes()},
		{"relations.jsonl", relBuf.Bytes()},
	}
	for _, f := range files {
		w, err := zw.Create(folder + f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return &types.CompileExportResult{
		Filename:    skillName + ".zip",
		ContentType: "application/zip",
		Data:        buf.Bytes(),
	}, nil
}

// marshalSnapshotJSONL 把已发布对象 / 关系快照序列化为 JSONL 字节块，供导出包与自包含 Skill 共用。
func marshalSnapshotJSONL(
	entities []*types.CompileEntityRevision, relations []*types.CompileRelationRevision,
) (bytes.Buffer, bytes.Buffer, error) {
	var entBuf, relBuf bytes.Buffer
	for _, e := range entities {
		line, err := json.Marshal(map[string]interface{}{
			"stable_key":  e.StableKey,
			"entity_type": e.EntityType,
			"name":        e.Name,
			"label":       e.Label,
			"properties":  decodeStringMap(e.Properties),
			"source_refs": e.SourceRefs,
			"chunk_refs":  e.ChunkRefs,
			"confidence":  e.Confidence,
		})
		if err != nil {
			return entBuf, relBuf, err
		}
		entBuf.Write(line)
		entBuf.WriteByte('\n')
	}
	for _, rel := range relations {
		line, err := json.Marshal(map[string]interface{}{
			"stable_key":        rel.StableKey,
			"relation_type":     rel.RelationType,
			"name":              rel.Name,
			"label":             rel.Label,
			"source_entity_key": rel.SourceEntityKey,
			"target_entity_key": rel.TargetEntityKey,
			"properties":        decodeStringMap(rel.Properties),
			"source_refs":       rel.SourceRefs,
			"chunk_refs":        rel.ChunkRefs,
			"confidence":        rel.Confidence,
		})
		if err != nil {
			return entBuf, relBuf, err
		}
		relBuf.Write(line)
		relBuf.WriteByte('\n')
	}
	return entBuf, relBuf, nil
}

func buildSkillMarkdown(name string, asset *types.CompileAsset, entityCount, relationCount int) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	fmt.Fprintf(&b, "slug: %s\n", name)
	fmt.Fprintf(&b, "description: 本体语义编译资产「%s」的离线知识包，包含本体 Schema、已发布对象实例与关系实例。\n", strings.ReplaceAll(asset.Name, "\n", " "))
	b.WriteString("---\n\n")
	b.WriteString("# 本体语义编译资产\n\n")
	fmt.Fprintf(&b, "- 资产名称：%s\n", asset.Name)
	fmt.Fprintf(&b, "- 资产版本：v%d\n", asset.CurrentVersion)
	fmt.Fprintf(&b, "- 对象实例：%d\n", entityCount)
	fmt.Fprintf(&b, "- 关系实例：%d\n\n", relationCount)
	b.WriteString("## 文件说明\n\n")
	b.WriteString("- `schema.json` / `schema.yaml`：本体 Schema，定义对象类型、属性与关系类型。\n")
	b.WriteString("- `entities.jsonl`：已发布对象实例，每行一条 JSON，包含 stable_key / entity_type / name / properties / source_refs / chunk_refs / confidence。\n")
	b.WriteString("- `relations.jsonl`：已发布关系实例，每行一条 JSON，通过 source_entity_key / target_entity_key 关联对象实例。\n")
	b.WriteString("- `manifest.json`：资产清单、版本与计数。\n\n")
	b.WriteString("## 使用要求\n\n")
	b.WriteString("1. 先读取 schema 了解对象与关系定义，再按类型检索 entities.jsonl 与 relations.jsonl。\n")
	b.WriteString("2. 回答中引用实例时，保留 source_refs 与 chunk_refs 作为来源证据。\n")
	b.WriteString("3. 不要编造数据文件中不存在的对象、属性或关系。\n")
	return b.String()
}

func (s *Service) exportJSON(ctx context.Context, asset *types.CompileAsset) (*types.CompileExportResult, error) {
	if asset.Kind == types.CompileAssetKindOntologySchema {
		schema, err := decodeSchema(asset.Content)
		if err != nil {
			return nil, compileBadRequest("invalid ontology schema")
		}
		data, err := json.MarshalIndent(schema, "", "  ")
		if err != nil {
			return nil, err
		}
		return &types.CompileExportResult{
			Filename:    "ontology-schema.json",
			ContentType: "application/json",
			Data:        data,
		}, nil
	}
	revision, entities, relations, err := s.loadPublishedSnapshots(ctx, asset)
	if err != nil {
		return nil, err
	}
	schema, err := s.loadAssetSchemaOptional(ctx, asset)
	if err != nil {
		return nil, err
	}
	payload := map[string]interface{}{
		"asset_id":    asset.ID,
		"asset_name":  asset.Name,
		"version":     revision.Version,
		"revision_id": revision.ID,
		"schema":      schema,
		"entities":    entities,
		"relations":   relations,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, err
	}
	return &types.CompileExportResult{
		Filename:    "compile-asset-v" + fmt.Sprintf("%d", revision.Version) + ".json",
		ContentType: "application/json",
		Data:        data,
	}, nil
}

func (s *Service) exportYAML(ctx context.Context, asset *types.CompileAsset) (*types.CompileExportResult, error) {
	schema, err := s.loadAssetSchemaOptional(ctx, asset)
	if err != nil {
		return nil, err
	}
	data, err := yaml.Marshal(schema)
	if err != nil {
		return nil, err
	}
	return &types.CompileExportResult{
		Filename:    "ontology-schema.yaml",
		ContentType: "application/yaml",
		Data:        data,
	}, nil
}
