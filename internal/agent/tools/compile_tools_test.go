package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// fakeCompileService 只实现编译工具用到的两个查询方法，其余方法由内嵌接口兜底。
type fakeCompileService struct {
	interfaces.CompileService
	assets    []*types.CompileAsset
	queryResp *types.CompileQueryResponse
	lastReq   *types.CompileQueryRequest
}

func (f *fakeCompileService) ListPublishedAssets(_ context.Context, _ string) ([]*types.CompileAsset, error) {
	return f.assets, nil
}

func (f *fakeCompileService) QueryAsset(
	_ context.Context, _ string, req *types.CompileQueryRequest,
) (*types.CompileQueryResponse, error) {
	f.lastReq = req
	return f.queryResp, nil
}

func TestCompileListAssetsTool(t *testing.T) {
	svc := &fakeCompileService{assets: []*types.CompileAsset{{
		ID: "asset-1", SpaceID: "space-1", Name: "产品定价本体", Kind: types.CompileAssetKindOntology,
		Status: types.CompileAssetStatusPublished, CurrentVersion: 4,
		SourceRefs: types.StringArray{"kb:kb-1", "doc:doc-1|产品定价", "doc:doc-2|竞品"},
	}}}
	tool := NewCompileListAssetsTool(svc)
	res, err := tool.Execute(context.Background(), json.RawMessage(`{"kind":"ontology"}`))
	require.NoError(t, err)
	require.True(t, res.Success)
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(res.Output), &payload))
	require.Equal(t, float64(1), payload["total"])
	assets, _ := payload["assets"].([]any)
	require.Len(t, assets, 1)
	row := assets[0].(map[string]any)
	require.Equal(t, "asset-1", row["asset_id"])
	require.Equal(t, float64(2), row["source_doc_count"])
}

func TestCompileGetSchemaToolRequestsSchema(t *testing.T) {
	svc := &fakeCompileService{queryResp: &types.CompileQueryResponse{
		AssetID: "asset-1", AssetName: "产品定价本体", Version: 4,
		Schema: &types.CompileSchema{Objects: []types.CompileObjectSchema{{Name: "Product"}}},
	}}
	tool := NewCompileGetSchemaTool(svc)
	res, err := tool.Execute(context.Background(), json.RawMessage(`{"asset_id":"asset-1"}`))
	require.NoError(t, err)
	require.True(t, res.Success)
	require.NotNil(t, svc.lastReq)
	require.True(t, svc.lastReq.IncludeSchema)
	require.Contains(t, res.Output, `"Product"`)
}

func TestCompileQueryToolsPassFilters(t *testing.T) {
	svc := &fakeCompileService{queryResp: &types.CompileQueryResponse{
		AssetID: "asset-1", Version: 4, TotalEntities: 1, TotalRelations: 1,
		Entities:  []*types.CompileEntityRevision{{StableKey: "product:信息平台", Name: "信息平台"}},
		Relations: []*types.CompileRelationRevision{{StableKey: "product_has_form|x->y", RelationType: "product_has_form"}},
	}}
	entitiesTool := NewCompileQueryEntitiesTool(svc)
	res, err := entitiesTool.Execute(context.Background(),
		json.RawMessage(`{"asset_id":"asset-1","entity_type":"Product","query":"信息","limit":500}`))
	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, "Product", svc.lastReq.EntityType)
	require.Equal(t, "信息", svc.lastReq.Query)
	require.Equal(t, compileToolMaxLimit, svc.lastReq.Limit)
	require.Contains(t, res.Output, "信息平台")

	relationsTool := NewCompileQueryRelationsTool(svc)
	res, err = relationsTool.Execute(context.Background(),
		json.RawMessage(`{"asset_id":"asset-1","relation_type":"product_has_form","entity_keys":["product:信息平台"]}`))
	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, "product_has_form", svc.lastReq.RelationType)
	require.Equal(t, []string{"product:信息平台"}, svc.lastReq.EntityKeys)
	require.Contains(t, res.Output, "product_has_form")
}

func TestCompileToolsFailWithoutServiceOrAssetID(t *testing.T) {
	res, err := NewCompileListAssetsTool(nil).Execute(context.Background(), json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, res.Success)

	res, err = NewCompileQueryEntitiesTool(&fakeCompileService{}).Execute(context.Background(), json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, res.Success)
	require.Contains(t, res.Error, "asset_id")
}
