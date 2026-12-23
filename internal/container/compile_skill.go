package container

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/service"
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
