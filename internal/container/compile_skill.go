package container

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
)

// compileSkillRegistrar 把 TenantSkillService 适配为编译模块的 SkillRegistrar，
// 使编译模块无需直接依赖技能目录服务的具体实现。
type compileSkillRegistrar struct {
	svc *service.TenantSkillService
}

func (r compileSkillRegistrar) RegisterCatalogFromArchive(
	ctx context.Context, tenantID uint64, archive []byte,
) (string, error) {
	cat, err := r.svc.RegisterCatalogFromArchive(ctx, tenantID, archive)
	if err != nil {
		return "", err
	}
	return cat.ID, nil
}

func (r compileSkillRegistrar) DeleteCatalog(ctx context.Context, tenantID uint64, catalogID string) error {
	return r.svc.DeleteCatalog(ctx, tenantID, catalogID)
}

// InstallCatalogToConfigs 复用现有技能镜像安装链路，把目录 Skill 安装到指定沙箱配置。
func (r compileSkillRegistrar) InstallCatalogToConfigs(
	ctx context.Context, tenantID uint64, catalogID string, configIDs []string,
) (*types.CompileCatalogInstallResult, error) {
	result, err := r.svc.InstallCatalogToConfigs(ctx, tenantID, catalogID, configIDs)
	if result == nil {
		return nil, err
	}
	return &types.CompileCatalogInstallResult{
		Installs: result.Installs,
		Errors:   result.Errors,
	}, err
}
