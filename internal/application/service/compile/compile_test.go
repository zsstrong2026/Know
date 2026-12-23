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
