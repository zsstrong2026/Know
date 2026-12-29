package compile

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/agent/skills"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestNormalizeCompileName(t *testing.T) {
	require.Equal(t, "设备 a", NormalizeCompileName("  设备　Ａ  "))
	require.Equal(t, "pump-01", NormalizeCompileName("Pump-01"))
}

func TestCompileStableKeys(t *testing.T) {
	require.Equal(t,
		CompileEntityStableKey("Device", "Pump A"),
		CompileEntityStableKey("Device", "  pump   a "),
	)
	require.Equal(t,
		"located_in|device:pump->workshop:main",
		CompileRelationStableKey("located_in", "device:pump", "workshop:main"),
	)
}

func TestNormalizeCompileAliases(t *testing.T) {
	aliases := NormalizeCompileAliases("Pump", []string{" pump ", "泵", "泵", ""})
	require.Equal(t, []string{"泵"}, aliases)
}

func TestSanitizeCompileSchema(t *testing.T) {
	schema := &types.CompileSchema{
		Objects: []types.CompileObjectSchema{
			{Name: "Device", Attributes: []types.CompileAttributeSchema{
				{Name: "model", Type: "string"},
				{Name: "status", Type: "enum"},
				{Name: "bad", Type: "unknown"},
			}},
			{Name: "Device"},
			{Name: ""},
		},
		Relations: []types.CompileRelationSchema{
			{Name: "located_in", From: "Device", To: "Workshop"},
			{Name: "self", From: "Device", To: "Device"},
		},
	}
	clean := sanitizeCompileSchema(schema)
	require.Len(t, clean.Objects, 1)
	require.Len(t, clean.Objects[0].Attributes, 1)
	require.Len(t, clean.Relations, 1)
	require.Equal(t, "self", clean.Relations[0].Name)
}

func TestExtractJSONObject(t *testing.T) {
	require.Equal(t, `{"a":1}`, extractJSONObject("```json\n{\"a\":1}\n```"))
	require.Equal(t, `{"a":1}`, extractJSONObject("prefix {\"a\":1} suffix"))
}

func TestBuildSkillMarkdownIsValidSkill(t *testing.T) {
	asset := &types.CompileAsset{Name: "设备本体", CurrentVersion: 2}
	md := buildSkillMarkdown("compile-abc12345", asset, 3, 2)
	parsed, err := skills.ParseSkillFile(md)
	require.NoError(t, err)
	require.Equal(t, "compile-abc12345", parsed.Name)
	require.Contains(t, parsed.Description, "设备本体")
}

func TestCompileSkillName(t *testing.T) {
	asset := &types.CompileAsset{ID: "2d5f47a1-9c3e-4b2a-8f10-1e2d3c4b5a6f", Name: "本体 Schema · 国际标准属性"}
	name := compileSkillName(asset)
	require.Equal(t, "compile-本体-schema-国际标准属性-2d5f47", name)
	// 生成的名称需能通过 Skill 校验
	md := buildSkillMarkdown(name, asset, 1, 0)
	parsed, err := skills.ParseSkillFile(md)
	require.NoError(t, err)
	require.Equal(t, name, parsed.Name)

	// 命中保留词或资产名为空时退回短码命名
	require.Equal(t, "compile-2d5f47", compileSkillName(&types.CompileAsset{ID: asset.ID, Name: "Claude 助手"}))
	require.Equal(t, "compile-2d5f47", compileSkillName(&types.CompileAsset{ID: asset.ID}))

	// 超长资产名截断后仍需满足 Skill 名称长度上限
	long := compileSkillName(&types.CompileAsset{ID: asset.ID, Name: strings.Repeat("超长名称", 20)})
	require.LessOrEqual(t, utf8.RuneCountInString(long), skills.MaxNameLength)
	require.True(t, strings.HasPrefix(long, "compile-超长名称"))
	require.True(t, strings.HasSuffix(long, "-2d5f47"))
}

func TestValidateExtractionResultQualityFlags(t *testing.T) {
	schema := &types.CompileSchema{
		Objects: []types.CompileObjectSchema{{
			Name: "Product",
			Attributes: []types.CompileAttributeSchema{
				{Name: "product_code", Required: true},
				{Name: "product_name", Required: true},
				{Name: "pricing_status", Required: true},
			},
		}},
	}
	result := &extractionResult{
		Entities: []extractedEntity{{
			Type: "Product",
			Name: "信息平台",
			Properties: map[string]interface{}{
				"product_name":   "信息平台",
				"pricing_status": "待补",
				"extra":          "未注明",
			},
		}},
		Relations: []extractedRelation{{
			Type: "product_has_price_item", SourceName: "信息平台", TargetName: "不存在价格",
		}},
	}
	validateExtractionResult(schema, result, NormalizeEvidenceText("信息平台 纯软五模块 待成本确认"))
	entity := result.Entities[0]
	require.NotContains(t, entity.Properties, "pricing_status")
	require.NotContains(t, entity.Properties, "extra")
	require.Contains(t, entity.QualityFlags, "缺少必填属性: product_code,pricing_status")
	require.Contains(t, entity.QualityFlags, "已忽略占位属性: pricing_status")
	require.Contains(t, result.Relations[0].QualityFlags, "关系端点未在证据中出现")
}

func TestRelationBusinessFlags(t *testing.T) {
	target := &types.CompileEntity{Properties: mapToJSON(map[string]interface{}{"status": "未取得"})}
	require.Contains(t, relationBusinessFlags("competitor_has_price", target), "关联价格条目未取得或待补")
	target2 := &types.CompileEntity{Properties: mapToJSON(map[string]interface{}{"status": "已取得"})}
	require.Contains(t, relationBusinessFlags("competitor_has_price", target2), "关联价格条目缺少金额")
}

func TestNormalizeExtractionEndpointsAliasAndContainment(t *testing.T) {
	result := &extractionResult{
		Entities: []extractedEntity{
			{Type: "Product", Name: "智慧安检集中判图系统", Aliases: []string{"集中判图系统"}},
			{Type: "ProductForm", Name: "纯软（客户自备手机）"},
		},
		Relations: []extractedRelation{
			{Type: "product_has_form", SourceType: "Product", SourceName: "集中判图系统", TargetType: "ProductForm", TargetName: "纯软(客户自备手机)"},
		},
	}
	normalizeExtractionEndpoints(result)
	require.Equal(t, "智慧安检集中判图系统", result.Relations[0].SourceName)
	require.Equal(t, "纯软（客户自备手机）", result.Relations[0].TargetName)
}

func TestEnrichRelationEvidenceAddsEndpointChunks(t *testing.T) {
	result := &extractionResult{Relations: []extractedRelation{{
		SourceName: "智能安防集成平台", TargetName: "既有线平台升级", ChunkRefs: []string{"c1"},
	}}}
	chunkNorm := map[string]string{
		"c1": NormalizeEvidenceText("既有线平台升级 替换老旧BIS"),
		"c2": NormalizeEvidenceText("智能安防集成平台 产品定价资料包"),
	}
	enrichRelationEvidence(result, chunkNorm)
	require.Contains(t, result.Relations[0].ChunkRefs, "c2")
}

func TestBuildCompileTurtle(t *testing.T) {
	asset := &types.CompileAsset{ID: "asset-1", Name: "设备\"本体\"\n"}
	schema := &types.CompileSchema{
		Objects: []types.CompileObjectSchema{{
			Name:  "Product",
			Label: "产品",
			Attributes: []types.CompileAttributeSchema{
				{Name: "product_code", Type: "string", Required: true},
			},
		}},
		Relations: []types.CompileRelationSchema{
			{Name: "product_has_form", From: "Product", To: "ProductForm", Label: "有形态"},
		},
	}
	entities := []*types.CompileEntityRevision{{
		StableKey:  "product:信息平台",
		EntityType: "Product",
		Name:       "信息平台",
		Label:      "信息平台",
		Properties: mapToJSON(map[string]interface{}{
			"product_code": "P-01",
			"amount":       12.5,
			"active":       true,
		}),
		SourceRefs: types.StringArray{"doc:1|产品定价"},
	}}
	relations := []*types.CompileRelationRevision{{
		StableKey:       "product_has_form|product:信息平台->form:纯软",
		RelationType:    "product_has_form",
		Name:            "product_has_form",
		Label:           "有形态",
		SourceEntityKey: "product:信息平台",
		TargetEntityKey: "form:纯软",
	}}
	out := buildCompileTurtle(asset, 2, schema, entities, relations)
	require.Contains(t, out, "@prefix compile: <https://weknora.local/compile/> .")
	require.Contains(t, out, "compile:class/Product a rdfs:Class")
	require.Contains(t, out, "compile:attr/Product/product_code a rdf:Property")
	require.Contains(t, out, "compile:required true")
	require.Contains(t, out, "compile:rel/product_has_form a rdf:Property")
	require.Contains(t, out, `rdfs:label "设备\"本体\"\n"`)
	require.Contains(t, out, `compile:prop/product_code "P-01"`)
	require.Contains(t, out, `"12.5"^^xsd:double`)
	require.Contains(t, out, `"true"^^xsd:boolean`)
	require.Contains(t, out, "compile:source compile:entity/")
	require.Contains(t, out, "compile:target compile:entity/")
}

func TestShouldAutoApprove(t *testing.T) {
	space := &types.CompileSpace{AutoApproveEnabled: true, AutoApproveThreshold: 0.85}
	require.True(t, shouldAutoApprove(space, 0.9, nil, nil))
	require.False(t, shouldAutoApprove(space, 0.8, nil, nil))
	require.False(t, shouldAutoApprove(space, 0.95, types.StringArray{"缺少必填属性: product_code"}, nil))
	require.False(t, shouldAutoApprove(space, 0.95, nil, mustJSON([]types.CompileConflict{{Attribute: "amount"}})))
	require.True(t, shouldAutoApprove(space, 0.9, nil, mustJSON([]types.CompileConflict{})))
	require.False(t, shouldAutoApprove(&types.CompileSpace{}, 0.99, nil, nil), "开关默认关闭")
	require.False(t, shouldAutoApprove(nil, 0.99, nil, nil))
}

func TestBuildLightSkillArchive(t *testing.T) {
	asset := &types.CompileAsset{
		ID:             "c6e58a39-3e50-4108-8672-ccf18b43f168",
		Name:           "产品定价本体",
		CurrentVersion: 4,
	}
	archive, err := buildLightSkillArchive("compile-c6e58a39", "1.4.0", "轻量指令包", asset, "space-1", 147, 271)
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	require.NoError(t, err)
	require.Len(t, zr.File, 1, "轻量指令包只包含 SKILL.md")
	require.Equal(t, "compile-c6e58a39/SKILL.md", zr.File[0].Name)
	rc, err := zr.File[0].Open()
	require.NoError(t, err)
	defer rc.Close()
	data, err := io.ReadAll(rc)
	require.NoError(t, err)
	parsed, err := skills.ParseSkillFile(string(data))
	require.NoError(t, err)
	require.Equal(t, "compile-c6e58a39", parsed.Name)
	require.Contains(t, string(data), "compile_query_asset")
	require.Contains(t, string(data), "v4")
}

func TestRevisionFiltersAndTruncate(t *testing.T) {
	entity := &types.CompileEntityRevision{
		StableKey:  "product:信息平台",
		Name:       "信息平台",
		Label:      "信息平台",
		Properties: mapToJSON(map[string]interface{}{"product_code": "P-01"}),
	}
	require.True(t, revisionEntityMatches(entity, "p-01"))
	require.False(t, revisionEntityMatches(entity, "不存在"))
	rel := &types.CompileRelationRevision{
		RelationType:    "product_has_form",
		SourceEntityKey: "product:a",
		TargetEntityKey: "form:b",
	}
	require.True(t, revisionRelationMatches(rel, "product_has_form"))
	require.True(t, relationTouchesKeys(rel, map[string]struct{}{"form:b": {}}))
	require.False(t, relationTouchesKeys(rel, map[string]struct{}{"form:c": {}}))
	require.Len(t, truncateRevisions([]int{1, 2, 3}, 2), 2)
}
