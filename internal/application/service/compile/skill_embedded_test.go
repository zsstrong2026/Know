package compile

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/skills"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestNormalizeCompileSkillMode(t *testing.T) {
	mode, err := normalizeCompileSkillMode("")
	require.NoError(t, err)
	require.Equal(t, types.CompileSkillModeEmbedded, mode)

	mode, err = normalizeCompileSkillMode(" QUERY_ONLY ")
	require.NoError(t, err)
	require.Equal(t, types.CompileSkillModeQueryOnly, mode)

	mode, err = normalizeCompileSkillMode("embedded")
	require.NoError(t, err)
	require.Equal(t, types.CompileSkillModeEmbedded, mode)

	_, err = normalizeCompileSkillMode("unknown")
	require.Error(t, err)
}

func TestBuildEmbeddedSkillArchive(t *testing.T) {
	asset := &types.CompileAsset{
		ID:             "c6e58a39-3e50-4108-8672-ccf18b43f168",
		Name:           "产品定价本体",
		CurrentVersion: 4,
	}
	revision := &types.CompileAssetRevision{ID: "rev-1", Version: 4}
	schema := &types.CompileSchema{
		Objects: []types.CompileObjectSchema{{Name: "产品", Label: "产品"}},
		Relations: []types.CompileRelationSchema{{
			Name: "has_package", From: "产品", To: "套餐", Cardinality: "one_to_many",
		}},
	}
	entities := []*types.CompileEntityRevision{{
		ID: "e1", StableKey: "产品:产品A", EntityType: "产品", Name: "产品A",
		Properties: types.JSON(`{"price":"100元/月"}`), SourceRefs: types.StringArray{"doc:d1|文档1"},
		ChunkRefs: types.StringArray{"c1"}, Confidence: 0.95,
	}}
	relations := []*types.CompileRelationRevision{{
		ID: "r1", StableKey: "has_package|a", RelationType: "has_package",
		SourceEntityKey: "产品:产品A", TargetEntityKey: "套餐:基础版",
	}}

	archive, err := buildEmbeddedSkillArchive(
		"compile-c6e58a39", "1.4.0", "自包含数据包", asset, revision, schema, entities, relations,
	)
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	require.NoError(t, err)
	names := map[string]*zip.File{}
	for _, f := range zr.File {
		names[f.Name] = f
	}
	for _, want := range []string{
		"compile-c6e58a39/SKILL.md",
		"compile-c6e58a39/manifest.json",
		"compile-c6e58a39/schema.json",
		"compile-c6e58a39/schema.yaml",
		"compile-c6e58a39/entities.jsonl",
		"compile-c6e58a39/relations.jsonl",
	} {
		require.Contains(t, names, want)
	}

	read := func(name string) string {
		rc, openErr := names[name].Open()
		require.NoError(t, openErr)
		defer rc.Close()
		data, readErr := io.ReadAll(rc)
		require.NoError(t, readErr)
		return string(data)
	}

	md := read("compile-c6e58a39/SKILL.md")
	parsed, err := skills.ParseSkillFile(md)
	require.NoError(t, err)
	require.Equal(t, "compile-c6e58a39", parsed.Name)
	require.Contains(t, md, "本地查询方式")
	require.Contains(t, md, "标准查询入口")
	require.Contains(t, md, "entities.jsonl")
	require.Contains(t, md, "compile_query_asset")
	require.Contains(t, md, "v4")

	var manifest map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(read("compile-c6e58a39/manifest.json")), &manifest))
	require.Equal(t, types.CompileSkillModeEmbedded, manifest["mode"])
	require.Equal(t, "rev-1", manifest["revision_id"])
	counts, ok := manifest["counts"].(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, float64(1), counts["entities"])
	require.Equal(t, float64(1), counts["relations_instances"])

	require.Contains(t, read("compile-c6e58a39/entities.jsonl"), `"stable_key":"产品:产品A"`)
	require.Contains(t, read("compile-c6e58a39/relations.jsonl"), `"relation_type":"has_package"`)
	require.Contains(t, read("compile-c6e58a39/schema.json"), `"name": "产品"`)
}
