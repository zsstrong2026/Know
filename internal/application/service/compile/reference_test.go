package compile

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderCompileQuerySnapshot(t *testing.T) {
	resp := &types.CompileQueryResponse{
		AssetID:   "asset-1",
		AssetName: "产品本体",
		Version:   2,
		Schema: &types.CompileSchema{
			Objects: []types.CompileObjectSchema{{Name: "Product", Label: "产品"}},
		},
		Entities: []*types.CompileEntityRevision{
			{Name: "A 产品", EntityType: "Product", Label: "产品", Properties: types.JSON([]byte(`{"price":"99"}`))},
		},
		Relations: []*types.CompileRelationRevision{
			{SourceEntityKey: "product:a", TargetEntityKey: "team:1", RelationType: "owned_by", Label: "负责团队"},
		},
		TotalEntities:  1,
		TotalRelations: 1,
	}
	var builder strings.Builder
	renderCompileQuerySnapshot(&builder, resp)
	out := builder.String()
	require.Contains(t, out, "产品本体")
	assert.Contains(t, out, "A 产品")
	assert.Contains(t, out, "product:a --[负责团队]--> team:1")
}

func TestNormalizeReferenceAssetIDs(t *testing.T) {
	ids := normalizeReferenceAssetIDs([]string{" a ", "a", "", "b", "c", "d", "e", "f"})
	assert.Equal(t, []string{"a", "b", "c", "d", "e"}, ids)
}

func TestRenderReferenceContextEmpty(t *testing.T) {
	svc := &Service{}
	out, err := svc.RenderReferenceContext(context.Background(), nil, "", 5)
	require.NoError(t, err)
	assert.Empty(t, out)
}
