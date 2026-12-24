package container

import (
	"context"
	"fmt"
	"path"
	"strings"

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

// ReadCatalogSkillMD 读取技能目录条目的 SKILL.md 正文，供编译会话调用自定义 Skill。
// 目录压缩包可能是顶层 SKILL.md，也可能包在单层目录下，这里按文件名后缀定位。
func (r compileSkillRegistrar) ReadCatalogSkillMD(
	ctx context.Context, tenantID uint64, catalogID string,
) (string, string, error) {
	files, err := r.svc.ListCatalogFiles(ctx, tenantID, catalogID)
	if err != nil {
		return "", "", err
	}
	skillPath := ""
	for _, f := range files {
		if path.Base(f.Path) == "SKILL.md" {
			skillPath = f.Path
			break
		}
	}
	if skillPath == "" {
		return "", "", fmt.Errorf("SKILL.md not found in catalog bundle")
	}
	content, err := r.svc.ReadCatalogFile(ctx, tenantID, catalogID, skillPath)
	if err != nil {
		return "", "", err
	}
	name := strings.TrimSpace(path.Base(path.Dir(skillPath)))
	if name == "." || name == "/" {
		name = ""
	}
	return name, content.Content, nil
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

// ListSkillInstallations 复用技能目录列表视图，返回某目录 Skill 在各沙箱的安装状态。
func (r compileSkillRegistrar) ListSkillInstallations(
	ctx context.Context, tenantID uint64, catalogID string,
) ([]*types.CompileSkillInstallation, error) {
	views, err := r.svc.ListCatalog(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]*types.CompileSkillInstallation, 0)
	for _, view := range views {
		if view.ID != catalogID {
			continue
		}
		for _, inst := range view.Installations {
			item := &types.CompileSkillInstallation{
				SkillID:           inst.SkillID,
				SandboxConfigID:   inst.SandboxConfigID,
				SandboxConfigName: inst.SandboxConfigName,
				SandboxType:       inst.SandboxType,
				Status:            inst.Status,
				Enabled:           inst.Enabled,
				Error:             inst.Error,
				Version:           inst.Version,
				UpdatedAt:         inst.UpdatedAt,
			}
			if inst.Served != nil {
				item.ServedVersion = inst.Served.Version
			}
			out = append(out, item)
		}
		break
	}
	return out, nil
}
