package compile

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// OrgDirectory 是编译空间组织共享依赖的组织目录窄接口，由容器注入。
type OrgDirectory interface {
	GetOrganization(ctx context.Context, id string) (*types.Organization, error)
	GetTenantMember(ctx context.Context, orgID string, tenantID uint64) (*types.OrganizationTenantMember, error)
}

// pickSharedSpaceAccess 选择一条有效的共享访问（编译空间共享固定只读 viewer）。
func pickSharedSpaceAccess(rows []*types.CompileSpaceShareAccess) *types.CompileSpaceShareAccess {
	for _, row := range rows {
		if row == nil || row.SpaceID == "" || row.TenantID == 0 {
			continue
		}
		effective := types.MinOrgRole(row.Permission, row.MemberRole)
		if effective == "" {
			continue
		}
		// 只读共享：即使历史数据权限更高也按 viewer 收敛。
		if effective.HasPermission(types.OrgRoleEditor) {
			effective = types.OrgRoleViewer
		}
		copied := *row
		copied.Permission = effective
		return &copied
	}
	return nil
}

func applySharedSpaceMeta(space *types.CompileSpace, access *types.CompileSpaceShareAccess) {
	if space == nil || access == nil {
		return
	}
	space.Shared = true
	space.SourceTenantID = access.TenantID
	space.Permission = string(access.Permission)
	space.OrganizationID = access.OrganizationID
	space.OrganizationName = access.OrganizationName
}

// resolveSpaceRead 解析读请求可访问的空间：优先本工作区空间，否则按组织共享只读访问。
func (s *Service) resolveSpaceRead(ctx context.Context, spaceID string) (*types.CompileSpace, bool, error) {
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil, false, compileForbidden("missing tenant context")
	}
	caller := compileCaller(ctx)
	space, err := s.repo.GetSpace(ctx, tenantID, spaceID)
	if err == nil && space != nil {
		if space.Visibility == types.CompileSpaceVisibilityPrivate && space.CreatedBy != caller.UserID {
			return nil, false, compileNotFound("compile space not found")
		}
		return space, false, nil
	}
	if err != nil && !errors.Is(err, repository.ErrCompileNotFound) {
		return nil, false, err
	}
	rows, err := s.repo.ListSharedSpaceAccess(ctx, tenantID, spaceID)
	if err != nil {
		return nil, false, err
	}
	access := pickSharedSpaceAccess(rows)
	if access == nil {
		return nil, false, compileNotFound("compile space not found")
	}
	space, err = s.repo.GetSpace(ctx, access.TenantID, access.SpaceID)
	if err != nil || space == nil {
		if err != nil && !errors.Is(err, repository.ErrCompileNotFound) {
			return nil, false, err
		}
		return nil, false, compileNotFound("compile space not found")
	}
	applySharedSpaceMeta(space, access)
	return space, true, nil
}

// requireAssetRead 解析读请求可访问的资产：本工作区资产按源知识库权限校验；
// 共享空间资产仅暴露所属工作区已发布的版本。
func (s *Service) requireAssetRead(ctx context.Context, assetID string) (*types.CompileAsset, bool, error) {
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil, false, compileForbidden("missing tenant context")
	}
	asset, err := s.repo.GetAsset(ctx, tenantID, assetID)
	if err == nil && asset != nil {
		space, shared, spaceErr := s.resolveSpaceRead(ctx, asset.SpaceID)
		if spaceErr != nil {
			return nil, false, spaceErr
		}
		if shared {
			return nil, false, compileNotFound("compile asset not found")
		}
		if err := s.checkAssetSourceAccess(ctx, asset, space.TenantID, false); err != nil {
			return nil, false, err
		}
		return asset, false, nil
	}
	if err != nil && !errors.Is(err, repository.ErrCompileNotFound) {
		return nil, false, err
	}
	rows, err := s.repo.ListSharedSpaceAccessByAsset(ctx, tenantID, assetID)
	if err != nil {
		return nil, false, err
	}
	access := pickSharedSpaceAccess(rows)
	if access == nil {
		return nil, false, compileNotFound("compile asset not found")
	}
	space, err := s.repo.GetSpace(ctx, access.TenantID, access.SpaceID)
	if err != nil || space == nil {
		return nil, false, compileNotFound("compile asset not found")
	}
	asset, err = s.repo.GetAsset(ctx, access.TenantID, assetID)
	if err != nil || asset == nil || asset.SpaceID != space.ID {
		return nil, false, compileNotFound("compile asset not found")
	}
	// 共享空间只读且只暴露已发布资产，草稿与已下线资产对接收方不可见。
	if asset.Status != types.CompileAssetStatusPublished {
		return nil, false, compileNotFound("compile asset not found")
	}
	if err := s.checkAssetSourceAccess(ctx, asset, space.TenantID, true); err != nil {
		return nil, false, err
	}
	return asset, true, nil
}

// ListSpaceShares 列出空间的组织共享配置（仅空间所属工作区可管理）。
func (s *Service) ListSpaceShares(ctx context.Context, spaceID string) ([]*types.CompileSpaceShareInfo, error) {
	space, err := s.requireSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	shares, err := s.repo.ListSpaceSharesBySpace(ctx, space.TenantID, space.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*types.CompileSpaceShareInfo, 0, len(shares))
	for _, share := range shares {
		if share == nil {
			continue
		}
		info := &types.CompileSpaceShareInfo{CompileSpaceShare: share, SpaceName: space.Name}
		if s.orgDirectory != nil {
			if org, orgErr := s.orgDirectory.GetOrganization(ctx, share.OrganizationID); orgErr == nil && org != nil {
				info.OrganizationName = org.Name
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// ShareSpace 把空间共享到组织：调用方需是空间所属租户，且在目标组织中为 editor+。
func (s *Service) ShareSpace(
	ctx context.Context, spaceID string, req *types.ShareCompileSpaceRequest,
) (*types.CompileSpaceShareInfo, error) {
	space, err := s.requireSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	if space.Visibility == types.CompileSpaceVisibilityPrivate {
		return nil, compileBadRequest("private compile space cannot be shared to an organization")
	}
	if req == nil || strings.TrimSpace(req.OrganizationID) == "" {
		return nil, compileBadRequest("organization_id is required")
	}
	permission := req.Permission
	if permission == "" {
		permission = types.OrgRoleViewer
	}
	if permission != types.OrgRoleViewer {
		return nil, compileBadRequest("compile space sharing only supports viewer permission")
	}
	if s.orgDirectory == nil {
		return nil, compileBadRequest("organization directory is not configured")
	}
	org, err := s.orgDirectory.GetOrganization(ctx, strings.TrimSpace(req.OrganizationID))
	if err != nil || org == nil {
		return nil, compileNotFound("organization not found")
	}
	member, err := s.orgDirectory.GetTenantMember(ctx, org.ID, space.TenantID)
	if err != nil || member == nil {
		return nil, compileForbidden("your workspace is not a member of this organization")
	}
	if !member.Role.HasPermission(types.OrgRoleEditor) {
		return nil, compileForbidden("only editors and admins can share compile spaces to this organization")
	}
	now := time.Now()
	share, err := s.repo.GetSpaceShareBySpaceOrg(ctx, space.TenantID, space.ID, org.ID)
	if err != nil && !errors.Is(err, repository.ErrCompileNotFound) {
		return nil, err
	}
	if share != nil {
		share.Permission = permission
		share.UpdatedAt = now
		if err := s.repo.UpdateSpaceShare(ctx, share); err != nil {
			return nil, err
		}
	} else {
		share = &types.CompileSpaceShare{
			ID:             uuid.NewString(),
			TenantID:       space.TenantID,
			SpaceID:        space.ID,
			OrganizationID: org.ID,
			SharedByUserID: compileCaller(ctx).UserID,
			Permission:     permission,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := s.repo.CreateSpaceShare(ctx, share); err != nil {
			return nil, err
		}
	}
	s.logAudit(ctx, types.AuditActionCompileSpaceShared, space.ID, share.ID,
		map[string]interface{}{"organization_id": org.ID, "permission": permission})
	return &types.CompileSpaceShareInfo{
		CompileSpaceShare: share,
		SpaceName:         space.Name,
		OrganizationName:  org.Name,
	}, nil
}

// RemoveSpaceShare 取消空间到组织的共享。
func (s *Service) RemoveSpaceShare(ctx context.Context, spaceID, shareID string) error {
	space, err := s.requireSpace(ctx, spaceID)
	if err != nil {
		return err
	}
	share, err := s.repo.GetSpaceShare(ctx, space.TenantID, strings.TrimSpace(shareID))
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return compileNotFound("compile space share not found")
		}
		return err
	}
	if share.SpaceID != space.ID {
		return compileNotFound("compile space share not found")
	}
	if err := s.repo.DeleteSpaceShare(ctx, space.TenantID, share.ID); err != nil {
		return err
	}
	s.logAudit(ctx, types.AuditActionCompileSpaceUnshare, space.ID, share.ID,
		map[string]interface{}{"organization_id": share.OrganizationID})
	return nil
}
