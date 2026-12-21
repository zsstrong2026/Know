package sop

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestItemTemplateModeCreateUpdateAndLaunch(t *testing.T) {
	svc, db := newItemTestService(t)
	ctx := context.Background()
	proj := &types.SopProject{TenantID: 1, Name: "P", Code: "TP", DefaultTemplateID: "tpl-default"}
	require.NoError(t, repository.NewSopProjectRepo(db).Create(ctx, proj))

	// custom：必须带模板 id（未注入模板仓储时只校验非空）。
	_, err := svc.Create(ctx, 1, "u1", proj.ID, CreateItemInput{
		Title: "缺少模板", TemplateMode: types.SopTemplateModeCustom,
	})
	require.ErrorIs(t, err, ErrSopItemTemplateRequired)

	custom, err := svc.Create(ctx, 1, "u1", proj.ID, CreateItemInput{
		Title: "指定模板", TemplateMode: types.SopTemplateModeCustom, TemplateID: "tpl-c",
	})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeCustom, custom.TemplateMode)
	require.Equal(t, "tpl-c", custom.TemplateID)
	tpl, err := svc.LaunchTemplateFor(ctx, 1, custom)
	require.NoError(t, err)
	require.Equal(t, "tpl-c", tpl)

	// none：清空 template_id，且触发被拒绝。
	manual, err := svc.Create(ctx, 1, "u1", proj.ID, CreateItemInput{
		Title: "手动事项", TemplateMode: types.SopTemplateModeNone, TemplateID: "tpl-c",
	})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeNone, manual.TemplateMode)
	require.Empty(t, manual.TemplateID)
	_, err = svc.LaunchTemplateFor(ctx, 1, manual)
	require.ErrorIs(t, err, ErrSopItemManualNotLaunchable)

	// default：回落项目默认模板。
	def, err := svc.Create(ctx, 1, "u1", proj.ID, CreateItemInput{
		Title: "跟随默认", TemplateMode: types.SopTemplateModeDefault,
	})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeDefault, def.TemplateMode)
	require.Empty(t, def.TemplateID)
	tpl, err = svc.LaunchTemplateFor(ctx, 1, def)
	require.NoError(t, err)
	require.Equal(t, "tpl-default", tpl)

	// 更新：none → custom 传模板 id；custom → default 清空 template_id。
	noneMode := types.SopTemplateModeNone
	updated, err := svc.Update(ctx, 1, "u1", manual.ID, UpdateItemInput{
		TemplateMode: &noneMode, TemplateID: strPtr("tpl-x"),
	})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeNone, updated.TemplateMode)
	require.Empty(t, updated.TemplateID)

	customMode := types.SopTemplateModeCustom
	updated, err = svc.Update(ctx, 1, "u1", updated.ID, UpdateItemInput{
		TemplateMode: &customMode, TemplateID: strPtr("tpl-y"),
	})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeCustom, updated.TemplateMode)
	require.Equal(t, "tpl-y", updated.TemplateID)

	defMode := types.SopTemplateModeDefault
	updated, err = svc.Update(ctx, 1, "u1", updated.ID, UpdateItemInput{TemplateMode: &defMode})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeDefault, updated.TemplateMode)
	require.Empty(t, updated.TemplateID)

	// 兼容旧接口：仅传 template_id 非空 → custom；传空 → default。
	updated, err = svc.Update(ctx, 1, "u1", updated.ID, UpdateItemInput{TemplateID: strPtr("tpl-z")})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeCustom, updated.TemplateMode)
	require.Equal(t, "tpl-z", updated.TemplateID)
	updated, err = svc.Update(ctx, 1, "u1", updated.ID, UpdateItemInput{TemplateID: strPtr("")})
	require.NoError(t, err)
	require.Equal(t, types.SopTemplateModeDefault, updated.TemplateMode)
	require.Empty(t, updated.TemplateID)
}

func strPtr(v string) *string { return &v }
