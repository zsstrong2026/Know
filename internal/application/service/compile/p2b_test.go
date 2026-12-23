package compile

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// p2bFakeRepo 是组织共享与 Skill 安装测试用的内存仓储。
type p2bFakeRepo struct {
	interfaces.CompileRepository
	spaces     map[uint64]map[string]*types.CompileSpace
	assets     map[uint64]map[string]*types.CompileAsset
	entities   map[string][]*types.CompileEntity
	relations  map[string][]*types.CompileRelation
	shares     map[string]*types.CompileSpaceShare
	skills     map[uint64]map[string]*types.CompileSkill
	accessRows []*types.CompileSpaceShareAccess
}

func newP2BFakeRepo() *p2bFakeRepo {
	return &p2bFakeRepo{
		spaces:    map[uint64]map[string]*types.CompileSpace{},
		assets:    map[uint64]map[string]*types.CompileAsset{},
		entities:  map[string][]*types.CompileEntity{},
		relations: map[string][]*types.CompileRelation{},
		shares:    map[string]*types.CompileSpaceShare{},
		skills:    map[uint64]map[string]*types.CompileSkill{},
	}
}

func p2bCtx(tenantID uint64, userID string, role types.TenantRole) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenantID)
	return types.WithCaller(ctx, types.Caller{TenantID: tenantID, UserID: userID, Role: role})
}

func (r *p2bFakeRepo) addSpace(space *types.CompileSpace) {
	if r.spaces[space.TenantID] == nil {
		r.spaces[space.TenantID] = map[string]*types.CompileSpace{}
	}
	r.spaces[space.TenantID][space.ID] = space
}

func (r *p2bFakeRepo) addAsset(asset *types.CompileAsset) {
	if r.assets[asset.TenantID] == nil {
		r.assets[asset.TenantID] = map[string]*types.CompileAsset{}
	}
	r.assets[asset.TenantID][asset.ID] = asset
}

func (r *p2bFakeRepo) GetSpace(_ context.Context, tenantID uint64, id string) (*types.CompileSpace, error) {
	if space, ok := r.spaces[tenantID][id]; ok {
		return space, nil
	}
	return nil, repository.ErrCompileNotFound
}

func (r *p2bFakeRepo) ListSpaces(_ context.Context, tenantID uint64, callerUserID string) ([]*types.CompileSpace, error) {
	out := make([]*types.CompileSpace, 0)
	for _, space := range r.spaces[tenantID] {
		if space.Visibility == types.CompileSpaceVisibilityWorkspace || space.CreatedBy == callerUserID {
			out = append(out, space)
		}
	}
	return out, nil
}

func (r *p2bFakeRepo) CreateSpace(_ context.Context, space *types.CompileSpace) error {
	r.addSpace(space)
	return nil
}

func (r *p2bFakeRepo) GetAsset(_ context.Context, tenantID uint64, id string) (*types.CompileAsset, error) {
	if asset, ok := r.assets[tenantID][id]; ok {
		return asset, nil
	}
	return nil, repository.ErrCompileNotFound
}

func (r *p2bFakeRepo) ListAssets(_ context.Context, tenantID uint64, spaceID string) ([]*types.CompileAsset, error) {
	out := make([]*types.CompileAsset, 0)
	for _, asset := range r.assets[tenantID] {
		if asset.SpaceID == spaceID {
			out = append(out, asset)
		}
	}
	return out, nil
}

func (r *p2bFakeRepo) ListSources(context.Context, uint64, string) ([]*types.CompileSource, error) {
	return nil, nil
}

func (r *p2bFakeRepo) ListAssetRevisions(context.Context, uint64, string) ([]*types.CompileAssetRevision, error) {
	return nil, nil
}

func (r *p2bFakeRepo) ListEntities(
	_ context.Context, _ uint64, assetID string, _ types.CompileInstanceFilter,
) ([]*types.CompileEntity, int64, error) {
	items := r.entities[assetID]
	return items, int64(len(items)), nil
}

func (r *p2bFakeRepo) ListRelations(
	_ context.Context, _ uint64, assetID string, _ types.CompileInstanceFilter,
) ([]*types.CompileRelation, int64, error) {
	items := r.relations[assetID]
	return items, int64(len(items)), nil
}

func (r *p2bFakeRepo) CreateSpaceShare(_ context.Context, share *types.CompileSpaceShare) error {
	r.shares[share.ID] = share
	return nil
}

func (r *p2bFakeRepo) GetSpaceShare(_ context.Context, tenantID uint64, id string) (*types.CompileSpaceShare, error) {
	share, ok := r.shares[id]
	if !ok || share.TenantID != tenantID || !share.DeletedAt.Time.IsZero() {
		return nil, repository.ErrCompileNotFound
	}
	return share, nil
}

func (r *p2bFakeRepo) GetSpaceShareBySpaceOrg(
	_ context.Context, tenantID uint64, spaceID, orgID string,
) (*types.CompileSpaceShare, error) {
	for _, share := range r.shares {
		if share.TenantID == tenantID && share.SpaceID == spaceID && share.OrganizationID == orgID &&
			share.DeletedAt.Time.IsZero() {
			return share, nil
		}
	}
	return nil, repository.ErrCompileNotFound
}

func (r *p2bFakeRepo) ListSpaceSharesBySpace(
	_ context.Context, tenantID uint64, spaceID string,
) ([]*types.CompileSpaceShare, error) {
	out := make([]*types.CompileSpaceShare, 0)
	for _, share := range r.shares {
		if share.TenantID == tenantID && share.SpaceID == spaceID && share.DeletedAt.Time.IsZero() {
			out = append(out, share)
		}
	}
	return out, nil
}

func (r *p2bFakeRepo) UpdateSpaceShare(_ context.Context, share *types.CompileSpaceShare) error {
	r.shares[share.ID] = share
	return nil
}

func (r *p2bFakeRepo) DeleteSpaceShare(_ context.Context, tenantID uint64, id string) error {
	if share, ok := r.shares[id]; ok && share.TenantID == tenantID {
		share.DeletedAt.Time = share.UpdatedAt
		share.DeletedAt.Valid = true
	}
	return nil
}

func (r *p2bFakeRepo) ListSharedSpaceAccess(
	_ context.Context, callerTenantID uint64, spaceID string,
) ([]*types.CompileSpaceShareAccess, error) {
	out := make([]*types.CompileSpaceShareAccess, 0)
	for _, row := range r.accessRows {
		if row == nil || row.TenantID == callerTenantID {
			continue
		}
		if spaceID != "" && row.SpaceID != spaceID {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func (r *p2bFakeRepo) ListSharedSpaceAccessByAsset(
	_ context.Context, callerTenantID uint64, assetID string,
) ([]*types.CompileSpaceShareAccess, error) {
	out := make([]*types.CompileSpaceShareAccess, 0)
	for _, row := range r.accessRows {
		if row == nil || row.TenantID == callerTenantID {
			continue
		}
		asset := r.assets[row.TenantID][assetID]
		if asset != nil && asset.SpaceID == row.SpaceID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (r *p2bFakeRepo) GetSkill(_ context.Context, tenantID uint64, id string) (*types.CompileSkill, error) {
	if skill, ok := r.skills[tenantID][id]; ok {
		return skill, nil
	}
	return nil, repository.ErrCompileNotFound
}

// p2bFakeOrgDirectory 提供组织与成员查询。
type p2bFakeOrgDirectory struct {
	orgs    map[string]*types.Organization
	members map[string]map[uint64]*types.OrganizationTenantMember
}

func (d *p2bFakeOrgDirectory) GetOrganization(_ context.Context, id string) (*types.Organization, error) {
	if org, ok := d.orgs[id]; ok {
		return org, nil
	}
	return nil, errors.New("organization not found")
}

func (d *p2bFakeOrgDirectory) GetTenantMember(
	_ context.Context, orgID string, tenantID uint64,
) (*types.OrganizationTenantMember, error) {
	if member, ok := d.members[orgID][tenantID]; ok {
		return member, nil
	}
	return nil, errors.New("member not found")
}

// p2bFakeInstaller 记录安装调用并返回预置结果。
type p2bFakeInstaller struct {
	lastCatalogID string
	lastConfigIDs []string
	result        *types.CompileCatalogInstallResult
	err           error
	calls         int
}

func (f *p2bFakeInstaller) InstallCatalogToConfigs(
	_ context.Context, _ uint64, catalogID string, configIDs []string,
) (*types.CompileCatalogInstallResult, error) {
	f.calls++
	f.lastCatalogID = catalogID
	f.lastConfigIDs = configIDs
	return f.result, f.err
}

func newP2BService(repo *p2bFakeRepo) *Service {
	dir := &p2bFakeOrgDirectory{
		orgs: map[string]*types.Organization{
			"org-1": {ID: "org-1", Name: "合作组织"},
			"org-2": {ID: "org-2", Name: "只读组织"},
		},
		members: map[string]map[uint64]*types.OrganizationTenantMember{
			"org-1": {
				10: {OrganizationID: "org-1", TenantID: 10, Role: types.OrgRoleEditor},
				20: {OrganizationID: "org-1", TenantID: 20, Role: types.OrgRoleViewer},
			},
			"org-2": {
				10: {OrganizationID: "org-2", TenantID: 10, Role: types.OrgRoleViewer},
			},
		},
	}
	return &Service{repo: repo, orgDirectory: dir}
}

func TestShareSpaceLifecycleAndGuards(t *testing.T) {
	repo := newP2BFakeRepo()
	repo.addSpace(&types.CompileSpace{ID: "s1", TenantID: 10, Name: "产品编译空间", Visibility: types.CompileSpaceVisibilityWorkspace})
	repo.addSpace(&types.CompileSpace{ID: "s2", TenantID: 10, Name: "私有空间", Visibility: types.CompileSpaceVisibilityPrivate, CreatedBy: "u1"})
	svc := newP2BService(repo)
	ctx := p2bCtx(10, "u1", types.TenantRoleOwner)

	// 默认 viewer 权限共享成功
	info, err := svc.ShareSpace(ctx, "s1", &types.ShareCompileSpaceRequest{OrganizationID: "org-1"})
	require.NoError(t, err)
	require.Equal(t, types.OrgRoleViewer, info.Permission)
	require.Equal(t, "合作组织", info.OrganizationName)
	require.Equal(t, "产品编译空间", info.SpaceName)

	// 重复共享更新同一条记录
	again, err := svc.ShareSpace(ctx, "s1", &types.ShareCompileSpaceRequest{OrganizationID: "org-1"})
	require.NoError(t, err)
	require.Equal(t, info.ID, again.ID)
	require.Len(t, repo.shares, 1)

	shares, err := svc.ListSpaceShares(ctx, "s1")
	require.NoError(t, err)
	require.Len(t, shares, 1)
	require.Equal(t, "合作组织", shares[0].OrganizationName)

	// 私有空间不可共享
	_, err = svc.ShareSpace(ctx, "s2", &types.ShareCompileSpaceRequest{OrganizationID: "org-1"})
	require.Error(t, err)
	// 只支持只读 viewer 权限
	_, err = svc.ShareSpace(ctx, "s1", &types.ShareCompileSpaceRequest{OrganizationID: "org-1", Permission: types.OrgRoleEditor})
	require.Error(t, err)
	// 组织不存在
	_, err = svc.ShareSpace(ctx, "s1", &types.ShareCompileSpaceRequest{OrganizationID: "missing"})
	require.Error(t, err)
	// 调用方租户在组织中只有 viewer 权限，不能分享
	_, err = svc.ShareSpace(ctx, "s1", &types.ShareCompileSpaceRequest{OrganizationID: "org-2"})
	require.Error(t, err)

	// 取消共享
	require.NoError(t, svc.RemoveSpaceShare(ctx, "s1", info.ID))
	shares, err = svc.ListSpaceShares(ctx, "s1")
	require.NoError(t, err)
	require.Empty(t, shares)
	require.Error(t, svc.RemoveSpaceShare(ctx, "s1", info.ID))
}

func TestSharedSpaceReadOnlyPublishedAccess(t *testing.T) {
	repo := newP2BFakeRepo()
	ownerTenant := uint64(10)
	repo.addSpace(&types.CompileSpace{ID: "s1", TenantID: ownerTenant, Name: "共享空间", Visibility: types.CompileSpaceVisibilityWorkspace})
	repo.addAsset(&types.CompileAsset{
		ID: "a1", TenantID: ownerTenant, SpaceID: "s1", Kind: types.CompileAssetKindOntology,
		Name: "已发布本体", Status: types.CompileAssetStatusPublished,
	})
	repo.addAsset(&types.CompileAsset{
		ID: "a2", TenantID: ownerTenant, SpaceID: "s1", Kind: types.CompileAssetKindOntology,
		Name: "草稿本体", Status: types.CompileAssetStatusDraft,
	})
	repo.entities["a1"] = []*types.CompileEntity{{ID: "e1", AssetID: "a1", EntityType: "产品", Name: "产品A"}}
	repo.accessRows = []*types.CompileSpaceShareAccess{{
		ShareID: "sh1", TenantID: ownerTenant, SpaceID: "s1", OrganizationID: "org-1",
		Permission: types.OrgRoleViewer, OrganizationName: "合作组织", MemberRole: types.OrgRoleViewer,
	}}
	svc := newP2BService(repo)
	readerCtx := p2bCtx(20, "receiver", types.TenantRoleViewer)

	// 共享空间读取并带上只读元信息
	space, err := svc.GetSpace(readerCtx, "s1")
	require.NoError(t, err)
	require.True(t, space.Shared)
	require.Equal(t, ownerTenant, space.SourceTenantID)
	require.Equal(t, string(types.OrgRoleViewer), space.Permission)
	require.Equal(t, "合作组织", space.OrganizationName)

	// 空间列表包含共享空间
	spaces, err := svc.ListSpaces(readerCtx)
	require.NoError(t, err)
	require.Len(t, spaces, 1)
	require.True(t, spaces[0].Shared)

	// 资产列表只暴露已发布资产
	assets, err := svc.ListAssets(readerCtx, "s1")
	require.NoError(t, err)
	require.Len(t, assets, 1)
	require.Equal(t, "a1", assets[0].ID)

	// 草稿资产通过共享不可读取
	_, err = svc.GetAsset(readerCtx, "a2")
	require.Error(t, err)
	// 已发布资产可以读取实例与详情
	detail, err := svc.GetAsset(readerCtx, "a1")
	require.NoError(t, err)
	require.Equal(t, "a1", detail.Asset.ID)
	entities, err := svc.ListEntities(readerCtx, "a1", types.CompileInstanceFilter{})
	require.NoError(t, err)
	require.Equal(t, int64(1), entities.Total)

	// 共享空间不可写：更新空间走所属工作区校验
	_, err = svc.UpdateSpace(readerCtx, "s1", &types.UpdateCompileSpaceRequest{Name: strPtr("改名")})
	require.Error(t, err)
}

func strPtr(s string) *string { return &s }

func TestInstallSkillSuccessPartialAndRollback(t *testing.T) {
	repo := newP2BFakeRepo()
	repo.addSpace(&types.CompileSpace{ID: "s1", TenantID: 10, Name: "空间", Visibility: types.CompileSpaceVisibilityWorkspace})
	repo.skills[10] = map[string]*types.CompileSkill{
		"sk1": {ID: "sk1", TenantID: 10, SpaceID: "s1", CatalogID: "cat-1", Name: "compile-test"},
		"sk2": {ID: "sk2", TenantID: 10, SpaceID: "s1", CatalogID: "", Name: "compile-no-catalog"},
	}
	svc := newP2BService(repo)
	ctx := p2bCtx(10, "admin", types.TenantRoleAdmin)

	// 未注入安装器时拒绝
	_, err := svc.InstallSkill(ctx, "sk1", &types.InstallCompileSkillRequest{SandboxConfigIDs: []string{"cfg-1"}})
	require.Error(t, err)

	// 未注册目录的 Skill 拒绝安装
	installer := &p2bFakeInstaller{result: &types.CompileCatalogInstallResult{Installs: map[string]string{"cfg-1": "skill-1"}}}
	svc.skillInstaller = installer
	_, err = svc.InstallSkill(ctx, "sk2", &types.InstallCompileSkillRequest{SandboxConfigIDs: []string{"cfg-1"}})
	require.Error(t, err)
	require.Equal(t, 0, installer.calls)

	// 空沙箱列表拒绝
	_, err = svc.InstallSkill(ctx, "sk1", &types.InstallCompileSkillRequest{})
	require.Error(t, err)
	require.Equal(t, 0, installer.calls)

	// 成功安装
	resp, err := svc.InstallSkill(ctx, "sk1", &types.InstallCompileSkillRequest{SandboxConfigIDs: []string{" cfg-1 "}})
	require.NoError(t, err)
	require.True(t, resp.Success)
	require.Equal(t, "skill-1", resp.Installs["cfg-1"])
	require.Equal(t, []string{"cfg-1"}, resp.Started)
	require.Empty(t, resp.Failed)
	require.Empty(t, resp.RollbackNote)
	require.Equal(t, "cat-1", installer.lastCatalogID)
	require.Equal(t, []string{"cfg-1"}, installer.lastConfigIDs)

	// 部分失败：保留成功项，失败项给出原因与回退说明
	installer.result = &types.CompileCatalogInstallResult{
		Installs: map[string]string{"cfg-1": "skill-1"},
		Errors:   map[string]string{"cfg-2": "sandbox config not found"},
	}
	installer.err = nil
	partial, err := svc.InstallSkill(ctx, "sk1", &types.InstallCompileSkillRequest{SandboxConfigIDs: []string{"cfg-1", "cfg-2"}})
	require.NoError(t, err)
	require.False(t, partial.Success)
	require.Equal(t, "skill-1", partial.Installs["cfg-1"])
	require.Equal(t, "sandbox config not found", partial.Errors["cfg-2"])
	require.Equal(t, []string{"cfg-2: sandbox config not found"}, partial.Failed)
	require.NotEmpty(t, partial.RollbackNote)

	// 全部失败：安装链路返回首个错误但保留逐配置失败原因
	installer.result = &types.CompileCatalogInstallResult{
		Installs: map[string]string{},
		Errors:   map[string]string{"cfg-9": "installer model missing"},
	}
	installer.err = errors.New("installer model missing")
	allFailed, err := svc.InstallSkill(ctx, "sk1", &types.InstallCompileSkillRequest{SandboxConfigIDs: []string{"cfg-9"}})
	require.NoError(t, err)
	require.False(t, allFailed.Success)
	require.Equal(t, []string{"cfg-9: installer model missing"}, allFailed.Failed)
	require.NotEmpty(t, allFailed.RollbackNote)

	// 目录层错误（无逐配置结果）直接返回错误
	installer.result = nil
	installer.err = errors.New("skill catalog not found")
	_, err = svc.InstallSkill(ctx, "sk1", &types.InstallCompileSkillRequest{SandboxConfigIDs: []string{"cfg-1"}})
	require.Error(t, err)
}
