package compile

import (
	"testing"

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
