// skill_stage.go 把节点启用的技能物化到本次运行工作区，供本地 CLI 直接读取。
//
// 平台智能体通过 skills.Manager 渐进披露技能正文与资源；CLI 进程没有这套工具，
// 只能在执行前把技能目录放到工作区，并在系统提示里给出可读路径。
package sop

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tencent/WeKnora/internal/agent/skills"
	"github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	// cliSkillDir 是技能目录在工作区内的相对位置（隐藏目录，不进产物扫描）。
	cliSkillDir = ".sop/skills"
	// maxCLISkillBundleBytes 与上传上限一致：技能包是整体读入内存的。
	maxCLISkillBundleBytes = 512 << 20
)

// CLISkillStore 是物化技能需要的仓储能力（真实实现 = repository.TenantSkillRepository）。
type CLISkillStore interface {
	ListSkillsByTenant(ctx context.Context, tenantID uint64) ([]*types.TenantSkillEntity, error)
	GetCatalog(ctx context.Context, tenantID uint64, catalogID string) (*types.TenantSkillCatalogEntity, error)
}

// SkillBundleLoader 读取技能包字节；ref 为空时返回错误，由调用方退化为只写 SKILL.md。
type SkillBundleLoader func(ctx context.Context, tenantID uint64, ref string) ([]byte, error)

// CLISkillStager 实现 executor.SkillStager：按技能名把目录物化到工作区。
type CLISkillStager struct {
	Store CLISkillStore
	Load  SkillBundleLoader
}

// NewCLISkillStager 构造物化器。
func NewCLISkillStager(store CLISkillStore, load SkillBundleLoader) *CLISkillStager {
	return &CLISkillStager{Store: store, Load: load}
}

var _ executor.SkillStager = (*CLISkillStager)(nil)

// Stage 逐个物化技能：SKILL.md 取自当前服务的版本正文，其余文件取自上传包。
//
// 单个技能拿不到安装包不阻断执行：正文仍可读，只是脚本/模板缺失，记日志后继续。
func (s *CLISkillStager) Stage(
	ctx context.Context, tenantID uint64, workspaceRoot string, names []string,
) ([]executor.StagedSkill, error) {
	if s == nil || s.Store == nil || len(names) == 0 || strings.TrimSpace(workspaceRoot) == "" {
		return nil, nil
	}
	rows, err := s.Store.ListSkillsByTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("读取技能清单失败：%w", err)
	}
	byName := make(map[string]*types.TenantSkillEntity, len(rows))
	for _, row := range rows {
		view := row.ServedView()
		if view == nil || !view.Enabled || !sandbox.IsValidSkillName(view.Name) {
			continue
		}
		// 同名技能可能装在多个沙箱配置下：先到先得，保持稳定顺序
		if _, exists := byName[view.Name]; !exists {
			byName[view.Name] = view
		}
	}

	out := make([]executor.StagedSkill, 0, len(names))
	for _, name := range names {
		row, ok := byName[name]
		if !ok {
			continue // 未安装的技能不物化，系统提示里仍保留名单
		}
		dir := filepath.Join(workspaceRoot, filepath.FromSlash(cliSkillDir), name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return out, fmt.Errorf("创建技能目录失败：%w", err)
		}
		if err := s.extractBundle(ctx, tenantID, row, dir); err != nil {
			log.Printf("[sop-cli] 技能 %s 的资源文件未物化：%v", name, err)
		}
		// 正文以数据库投射的「当前服务版本」为准，覆盖包内可能过期的 SKILL.md
		if body := strings.TrimSpace(row.Instructions); body != "" {
			file := filepath.Join(dir, skills.SkillFileName)
			if err := os.WriteFile(file, []byte(body+"\n"), 0o600); err != nil {
				return out, fmt.Errorf("写入技能说明失败：%w", err)
			}
		}
		out = append(out, executor.StagedSkill{
			Name: name,
			Dir:  dir,
			File: filepath.Join(dir, skills.SkillFileName),
		})
	}
	return out, nil
}

// extractBundle 下载并解压技能包；没有包时返回可读原因。
func (s *CLISkillStager) extractBundle(
	ctx context.Context, tenantID uint64, row *types.TenantSkillEntity, dir string,
) error {
	if s.Load == nil {
		return fmt.Errorf("技能包读取未配置")
	}
	ref := strings.TrimSpace(row.BundleRef)
	if ref == "" && strings.TrimSpace(row.CatalogID) != "" {
		cat, err := s.Store.GetCatalog(ctx, tenantID, strings.TrimSpace(row.CatalogID))
		if err != nil {
			return err
		}
		if cat != nil {
			ref = strings.TrimSpace(cat.BundleRef)
		}
	}
	if ref == "" {
		return fmt.Errorf("没有可用的技能包")
	}
	archive, err := s.Load(ctx, tenantID, ref)
	if err != nil {
		return err
	}
	if len(archive) > maxCLISkillBundleBytes {
		return fmt.Errorf("技能包超过大小上限")
	}
	_, err = skills.WriteBundleTo(archive, dir)
	return err
}

// NewStorageSkillBundleLoader 基于存储后端读技能包（容器装配用）。
func NewStorageSkillBundleLoader(storage interfaces.StorageBackendResolver) SkillBundleLoader {
	return func(ctx context.Context, tenantID uint64, ref string) ([]byte, error) {
		if storage == nil {
			return nil, fmt.Errorf("存储后端未配置")
		}
		fs, _, err := storage.ResolveFileService(ctx, &types.Tenant{ID: tenantID}, "", "", "")
		if err != nil {
			return nil, err
		}
		if fs == nil {
			return nil, fmt.Errorf("文件服务未配置")
		}
		reader, err := fs.GetFile(ctx, ref)
		if err != nil {
			return nil, err
		}
		defer func() { _ = reader.Close() }()
		archive, err := io.ReadAll(io.LimitReader(reader, maxCLISkillBundleBytes+1))
		if err != nil {
			return nil, err
		}
		if len(archive) > maxCLISkillBundleBytes {
			return nil, fmt.Errorf("技能包超过大小上限")
		}
		return archive, nil
	}
}
