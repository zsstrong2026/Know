package sop

import (
	"context"
	"errors"
	"fmt"
	"strings"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrSopTemplateReadonly 内置模板只读（修改路径是 Copy 出独立草稿）。
var ErrSopTemplateReadonly = errors.New("内置模板只读，请先创建副本再改")

// ErrSopTemplateInvalid 发布校验未通过（逐条白话错误拼在消息里）。
var ErrSopTemplateInvalid = errors.New("流程校验未通过")

// ErrSopTemplateNameRequired 模板名称不能为空。
var ErrSopTemplateNameRequired = errors.New("模板名称不能为空")

// ErrSopTemplateInUse 模板还有未闭环的事项在用，不能删除。
var ErrSopTemplateInUse = errors.New("模板正在被事项使用，无法删除")

// TemplateService 模板业务：保存草稿（派生门禁重算）、发布（白话校验）、副本。
type TemplateService struct {
	templates interfaces.SopTemplateRepository
	projects  interfaces.SopProjectRepository
	// items 用于删除前的占用校验；未注入时跳过校验（仅测试装配会走到）。
	items interfaces.SopItemRepository
	// inventory 提供租户真实可用的技能/MCP 清单；未注入时跳过引用校验（仅测试装配会走到）。
	inventory InventorySource
}

// NewTemplateService 构造模板服务。
func NewTemplateService(
	templates interfaces.SopTemplateRepository, projects interfaces.SopProjectRepository,
) *TemplateService {
	return &TemplateService{templates: templates, projects: projects}
}

// WithItems 注入事项仓储，启用「模板被事项占用时禁止删除」的校验。
func (s *TemplateService) WithItems(items interfaces.SopItemRepository) *TemplateService {
	s.items = items
	return s
}

// WithInventory 注入真实资源清单，启用发布前技能/MCP 存在性校验。
func (s *TemplateService) WithInventory(inv InventorySource) *TemplateService {
	s.inventory = inv
	return s
}

// TemplateUsage 模板的占用情况：Total 引用总数，Open 未闭环（非 done/closed/cancelled）数。
// 只有 Open == 0 才允许删除模板。
type TemplateUsage struct {
	TemplateID string `json:"template_id"`
	Total      int64  `json:"total"`
	Open       int64  `json:"open"`
	Deletable  bool   `json:"deletable"`
}

// Usage 统计模板被事项引用的情况（模板不存在返回 404 语义的 err）。
func (s *TemplateService) Usage(
	ctx context.Context, tenantID uint64, templateID string,
) (*TemplateUsage, error) {
	if _, err := s.templates.GetByID(ctx, tenantID, templateID); err != nil {
		return nil, wrapTemplateRepoErr(err)
	}
	usage := &TemplateUsage{TemplateID: templateID, Deletable: true}
	if s.items == nil {
		return usage, nil
	}
	total, open, err := s.items.CountByTemplate(ctx, tenantID, templateID)
	if err != nil {
		return nil, err
	}
	usage.Total, usage.Open, usage.Deletable = total, open, open == 0
	return usage, nil
}

// TemplateInput 新建/保存草稿的入参。
type TemplateInput struct {
	ProjectID      string
	Name           string
	Description    string
	MetricCategory string
	Definition     types.SopDefinition
}

// Create 新建草稿模板（编号/发布态由模型补齐；定义先归一化并重算派生门禁）。
func (s *TemplateService) Create(
	ctx context.Context, tenantID uint64, userID string, in TemplateInput,
) (*types.SopTemplate, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, ErrSopTemplateNameRequired
	}
	if strings.TrimSpace(in.ProjectID) != "" {
		if _, err := s.projects.GetByID(ctx, tenantID, in.ProjectID); err != nil {
			return nil, err
		}
	}
	def := in.Definition
	types.NormalizeSopDefinition(&def)
	types.EnsureSopDefinitionSlices(&def)
	engine.RefreshDerived(&def)

	tpl := &types.SopTemplate{
		TenantID: tenantID, ProjectID: strings.TrimSpace(in.ProjectID), Name: name,
		Description: in.Description, MetricCategory: in.MetricCategory, Definition: def,
		Status: types.SopTemplateStatusDraft, Version: 1,
	}
	if err := s.templates.Create(ctx, tpl); err != nil {
		return nil, err
	}
	return tpl, nil
}

// List 列可用模板（本租户全局 + 项目 + 内置）。
func (s *TemplateService) List(
	ctx context.Context, tenantID uint64, projectID string,
) ([]types.SopTemplate, error) {
	list, err := s.templates.ListByTenant(ctx, tenantID, projectID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []types.SopTemplate{}
	}
	return list, nil
}

// Get 模板详情（内置跨租户只读可见）。
func (s *TemplateService) Get(ctx context.Context, tenantID uint64, id string) (*types.SopTemplate, error) {
	return s.templates.GetByID(ctx, tenantID, id)
}

// Save 保存草稿：归一化默认值 → 重算派生门禁命令 → 落库（内置拒绝）。
//
// 派生命令（gate_commands）永远由定义现算：前端/AI 传来的值是旧的或乱写的，
// 存进去会在运行时执行一条没人写过的命令。
func (s *TemplateService) Save(ctx context.Context, tenantID uint64, tpl *types.SopTemplate) error {
	if tpl == nil {
		return fmt.Errorf("模板不存在")
	}
	if tpl.IsBuiltin {
		return ErrSopTemplateReadonly
	}
	if strings.TrimSpace(tpl.Name) == "" {
		return ErrSopTemplateNameRequired
	}
	types.NormalizeSopDefinition(&tpl.Definition)
	types.EnsureSopDefinitionSlices(&tpl.Definition)
	engine.RefreshDerived(&tpl.Definition)
	if err := s.templates.Update(ctx, tpl); err != nil {
		return wrapTemplateRepoErr(err)
	}
	return nil
}

// Publish 发布：先校验定义（内置豁免执行器完整性），错误逐条白话返回。
//
// 内置模板同样允许发布：它们是平台上随版本下发的流程样例，发布态用于「按此模板
// 发起运行」，缺执行器等配置由发起时的节点设置补齐（澄清 17）。
func (s *TemplateService) Publish(
	ctx context.Context, tenantID uint64, id, userID string,
) (*types.SopTemplateRevision, error) {
	return s.PublishInScope(ctx, tenantID, id, userID, nil)
}

// validateDefinition 校验模板定义并按条返回白话错误；def 为空时用模板当前定义。
//
// 结构校验之外，注入真实清单时追加技能/MCP 存在性校验：AI 编排可能编造名字，
// 发布前必须阻断，避免运行期静默失效。
func (s *TemplateService) validateTemplateDefinition(
	ctx context.Context, tenantID uint64, tpl *types.SopTemplate, def *types.SopDefinition,
) ([]string, error) {
	target := tpl.Definition
	if def != nil {
		target = *def
	}
	types.NormalizeSopDefinition(&target)
	errs := engine.ValidateDefinitionWithSelf(&target, tpl.ID, tpl.IsBuiltin)
	if s.inventory != nil {
		inv, err := s.inventory.Inventory(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		errs = append(errs, ValidateDefinitionInventory(&target, inv)...)
	}
	if errs == nil {
		return []string{}, nil
	}
	return errs, nil
}

// Validate 发布前校验：可校验传入的未保存定义（设计器草稿），不传则校验已保存定义。
// 返回逐条白话错误，空切片表示通过。
func (s *TemplateService) Validate(
	ctx context.Context, tenantID uint64, id string, def *types.SopDefinition,
) ([]string, error) {
	tpl, err := s.templates.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.validateTemplateDefinition(ctx, tenantID, tpl, def)
}

// PublishInScope 发布并可选切换模板归属：projectID=nil 保持原归属，
// 空串发布为全局模板，非空发布为指定项目模板。先校验定义再改归属，
// 校验失败不会把模板归属改掉。
func (s *TemplateService) PublishInScope(
	ctx context.Context, tenantID uint64, id, userID string, projectID *string,
) (*types.SopTemplateRevision, error) {
	tpl, err := s.templates.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	errs, err := s.validateTemplateDefinition(ctx, tenantID, tpl, nil)
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%w：%s", ErrSopTemplateInvalid, strings.Join(errs, "；"))
	}
	if projectID != nil {
		next := strings.TrimSpace(*projectID)
		if next != "" {
			if _, err := s.projects.GetByID(ctx, tenantID, next); err != nil {
				return nil, err
			}
		}
		if next != tpl.ProjectID {
			if tpl.IsBuiltin {
				return nil, ErrSopTemplateReadonly
			}
			if err := s.templates.UpdateScope(ctx, tenantID, id, next); err != nil {
				return nil, wrapTemplateRepoErr(err)
			}
		}
	}
	rev, err := s.templates.Publish(ctx, tenantID, id, userID)
	if err != nil {
		return nil, wrapTemplateRepoErr(err)
	}
	return rev, nil
}

// Delete 软删模板（内置拒绝）。还有未闭环事项在用该模板时拒绝删除：
// 事项已关闭/已完成/已取消后再删，历史运行仍能按快照回看。
func (s *TemplateService) Delete(ctx context.Context, tenantID uint64, id string) error {
	if s.items != nil {
		_, open, err := s.items.CountByTemplate(ctx, tenantID, id)
		if err != nil {
			return err
		}
		if open > 0 {
			return fmt.Errorf("%w：仍有 %d 个事项在使用，事项关闭/完成/取消后才能删除", ErrSopTemplateInUse, open)
		}
	}
	if err := s.templates.Delete(ctx, tenantID, id); err != nil {
		return wrapTemplateRepoErr(err)
	}
	return nil
}

// Copy 复制出独立草稿（内置模板唯一的修改路径）。
// projectID 非空时副本归该项目，与「新建模板」同一归属口径。
func (s *TemplateService) Copy(
	ctx context.Context, tenantID uint64, id, name, projectID string,
) (*types.SopTemplate, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID != "" {
		if _, err := s.projects.GetByID(ctx, tenantID, projectID); err != nil {
			return nil, err
		}
	}
	cp, err := s.templates.Copy(ctx, tenantID, id, strings.TrimSpace(name), projectID)
	if err != nil {
		return nil, wrapTemplateRepoErr(err)
	}
	return cp, nil
}

// ListRevisions 列模板的发布历史（revision 降序）。
func (s *TemplateService) ListRevisions(
	ctx context.Context, tenantID uint64, templateID string,
) ([]types.SopTemplateRevision, error) {
	if _, err := s.templates.GetByID(ctx, tenantID, templateID); err != nil {
		return nil, err
	}
	list, err := s.templates.ListRevisions(ctx, tenantID, templateID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []types.SopTemplateRevision{}
	}
	return list, nil
}

// GetRevision 取某条冻结快照。
func (s *TemplateService) GetRevision(
	ctx context.Context, tenantID uint64, id string,
) (*types.SopTemplateRevision, error) {
	return s.templates.GetRevision(ctx, tenantID, id)
}

// wrapTemplateRepoErr 把仓储的「只读」哨兵翻译成本层哨兵（handler 据此映射 400）。
func wrapTemplateRepoErr(err error) error {
	if errors.Is(err, apprepo.ErrSopTemplateBuiltinReadonly) {
		return ErrSopTemplateReadonly
	}
	return err
}
