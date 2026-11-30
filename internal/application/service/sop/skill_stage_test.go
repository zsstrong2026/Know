package sop

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// fakeCLISkillStore 只实现物化用到的两个查询。
type fakeCLISkillStore struct {
	rows []*types.TenantSkillEntity
	cat  *types.TenantSkillCatalogEntity
}

func (f fakeCLISkillStore) ListSkillsByTenant(
	context.Context, uint64,
) ([]*types.TenantSkillEntity, error) {
	return f.rows, nil
}

func (f fakeCLISkillStore) GetCatalog(
	context.Context, uint64, string,
) (*types.TenantSkillCatalogEntity, error) {
	return f.cat, nil
}

func TestCLISkillStagerWritesInstructions(t *testing.T) {
	ws := t.TempDir()
	store := fakeCLISkillStore{rows: []*types.TenantSkillEntity{{
		Name: "pdf-tools", Instructions: "# pdf-tools\n\n用法说明",
		Enabled: true, Status: types.SkillStatusReady,
	}}}
	stager := NewCLISkillStager(store, nil)

	staged, err := stager.Stage(context.Background(), 7, ws, []string{"pdf-tools", "missing"})
	require.NoError(t, err)
	require.Len(t, staged, 1, "未安装的技能不物化")
	require.Equal(t, "pdf-tools", staged[0].Name)

	body, err := os.ReadFile(staged[0].File)
	require.NoError(t, err)
	require.Contains(t, string(body), "用法说明")
	require.Equal(t, filepath.Join(ws, ".sop", "skills", "pdf-tools"), staged[0].Dir)
}

// 停用的技能不物化，避免把管理员关闭的能力重新递给 CLI。
func TestCLISkillStagerSkipsDisabled(t *testing.T) {
	store := fakeCLISkillStore{rows: []*types.TenantSkillEntity{{
		Name: "pdf-tools", Instructions: "# pdf", Enabled: false, Status: types.SkillStatusReady,
	}}}
	stager := NewCLISkillStager(store, nil)
	staged, err := stager.Stage(context.Background(), 7, t.TempDir(), []string{"pdf-tools"})
	require.NoError(t, err)
	require.Empty(t, staged)
}

// 没有技能包时仍写出 SKILL.md，执行不因缺资源阻断。
func TestCLISkillStagerWithoutBundle(t *testing.T) {
	store := fakeCLISkillStore{rows: []*types.TenantSkillEntity{{
		Name: "pdf-tools", Instructions: "# pdf", Enabled: true, Status: types.SkillStatusReady,
	}}}
	loadErr := func(context.Context, uint64, string) ([]byte, error) {
		return nil, os.ErrNotExist
	}
	stager := NewCLISkillStager(store, loadErr)
	staged, err := stager.Stage(context.Background(), 7, t.TempDir(), []string{"pdf-tools"})
	require.NoError(t, err)
	require.Len(t, staged, 1)
}
