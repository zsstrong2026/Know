package compile

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// tplAttr 构造预置 Schema 属性；enum 仅当类型为 enum 时传入。
func tplAttr(name, label, typ string, required bool, enum ...string) types.CompileAttributeSchema {
	return types.CompileAttributeSchema{
		Name:     name,
		Label:    label,
		Type:     typ,
		Required: required,
		Enum:     enum,
	}
}

func tplObj(name, label, description string, attrs ...types.CompileAttributeSchema) types.CompileObjectSchema {
	return types.CompileObjectSchema{Name: name, Label: label, Description: description, Attributes: attrs}
}

func tplRel(name, label, from, to, cardinality, description string) types.CompileRelationSchema {
	return types.CompileRelationSchema{
		Name:        name,
		Label:       label,
		From:        from,
		To:          to,
		Cardinality: cardinality,
		Description: description,
	}
}

// compileIndustryTemplates 返回内置行业模板；每个模板自带初始 Schema 与推荐编译目标。
func compileIndustryTemplates() []*types.CompileTemplateInfo {
	return []*types.CompileTemplateInfo{
		{
			ID:          "product_pricing",
			Name:        "产品与定价",
			Description: "面向产品手册、套餐说明与报价文档，抽取产品线、产品、套餐与适用对象。",
			Scenario:    "适合产品目录、版本套餐、报价单等资料的结构化梳理。",
			Goal:        "梳理产品线、产品、套餐与定价规则，建立产品与套餐、适用对象之间的关系，便于售前方案与报价检索。",
			Schema: &types.CompileSchema{
				Objects: []types.CompileObjectSchema{
					tplObj("产品线", "产品线", "产品所属的业务线",
						tplAttr("name", "产品线名称", "string", true),
						tplAttr("owner", "负责人", "string", false),
						tplAttr("description", "说明", "string", false),
					),
					tplObj("产品", "产品", "可售卖或交付的产品",
						tplAttr("name", "产品名称", "string", true),
						tplAttr("product_code", "产品编码", "string", true),
						tplAttr("positioning", "产品定位", "string", false),
						tplAttr("status", "销售状态", "enum", true, "在售", "停售", "规划中"),
						tplAttr("summary", "简介", "string", false),
					),
					tplObj("套餐", "套餐", "产品下的版本或计费套餐",
						tplAttr("name", "套餐名称", "string", true),
						tplAttr("price", "价格描述", "string", false),
						tplAttr("billing_cycle", "计费周期", "enum", false, "月", "年", "一次性", "按量"),
						tplAttr("features", "功能范围", "string", false),
					),
					tplObj("适用对象", "适用对象", "套餐面向的客户类型或行业",
						tplAttr("name", "客户类型", "string", true),
						tplAttr("industry", "行业", "string", false),
						tplAttr("scale", "规模", "string", false),
					),
				},
				Relations: []types.CompileRelationSchema{
					tplRel("belongs_to_line", "归属产品线", "产品", "产品线", "n:1", "产品归属某条产品线"),
					tplRel("has_package", "包含套餐", "产品", "套餐", "1:n", "产品包含的版本或套餐"),
					tplRel("targets_customer", "适用客户", "套餐", "适用对象", "n:n", "套餐适用的客户类型"),
				},
			},
		},
		{
			ID:          "customer_support",
			Name:        "客户服务与故障处理",
			Description: "面向 FAQ、售后手册与排障文档，抽取产品、故障现象、原因与解决方案。",
			Scenario:    "适合客服知识库、故障排查手册、售后 SOP 的知识结构化。",
			Goal:        "梳理产品常见故障现象、原因与解决方案，建立现象到原因、原因到方案的关联，支撑客服问答与排障检索。",
			Schema: &types.CompileSchema{
				Objects: []types.CompileObjectSchema{
					tplObj("产品", "产品", "发生故障的产品",
						tplAttr("name", "产品名称", "string", true),
						tplAttr("version", "版本/型号", "string", false),
					),
					tplObj("故障现象", "故障现象", "用户可观察到的异常表现",
						tplAttr("name", "现象描述", "string", true),
						tplAttr("symptom", "典型表现", "string", false),
						tplAttr("severity", "严重程度", "enum", false, "低", "中", "高"),
					),
					tplObj("故障原因", "故障原因", "导致故障现象的原因",
						tplAttr("name", "原因说明", "string", true),
						tplAttr("category", "原因分类", "enum", false, "硬件", "软件", "配置", "网络", "其他"),
					),
					tplObj("解决方案", "解决方案", "处理故障的步骤与方案",
						tplAttr("name", "解决方案", "string", true),
						tplAttr("steps", "处理步骤", "string", false),
						tplAttr("channel", "适用渠道", "string", false),
					),
				},
				Relations: []types.CompileRelationSchema{
					tplRel("occurs_on", "发生于", "故障现象", "产品", "n:1", "故障现象发生在某个产品上"),
					tplRel("caused_by", "由…导致", "故障现象", "故障原因", "n:n", "故障现象对应的原因"),
					tplRel("resolved_by", "解决方式", "故障原因", "解决方案", "n:n", "原因对应的解决方案"),
				},
			},
		},
		{
			ID:          "project_delivery",
			Name:        "项目交付管理",
			Description: "面向项目方案、实施计划与验收文档，抽取项目、阶段、交付物、角色与风险。",
			Scenario:    "适合实施交付方案、里程碑计划、验收材料与项目复盘文档。",
			Goal:        "梳理项目阶段、交付物、角色与风险，建立项目交付过程的结构化知识，支撑交付过程检索与复盘。",
			Schema: &types.CompileSchema{
				Objects: []types.CompileObjectSchema{
					tplObj("项目", "项目", "一次交付项目",
						tplAttr("name", "项目名称", "string", true),
						tplAttr("customer", "客户", "string", false),
						tplAttr("status", "项目状态", "enum", true, "规划中", "实施中", "已验收", "已暂停"),
						tplAttr("owner", "项目负责人", "string", false),
					),
					tplObj("阶段", "阶段", "项目交付阶段",
						tplAttr("name", "阶段名称", "string", true),
						tplAttr("order", "阶段顺序", "integer", false),
						tplAttr("deliverable", "主要交付", "string", false),
					),
					tplObj("交付物", "交付物", "阶段产出的交付物",
						tplAttr("name", "交付物名称", "string", true),
						tplAttr("format", "形式/格式", "string", false),
						tplAttr("acceptance", "验收标准", "string", false),
					),
					tplObj("角色", "角色", "项目参与角色",
						tplAttr("name", "角色名称", "string", true),
						tplAttr("responsibility", "职责", "string", false),
					),
					tplObj("风险", "风险", "项目风险项",
						tplAttr("name", "风险描述", "string", true),
						tplAttr("level", "风险等级", "enum", false, "低", "中", "高"),
						tplAttr("mitigation", "应对措施", "string", false),
					),
				},
				Relations: []types.CompileRelationSchema{
					tplRel("has_stage", "包含阶段", "项目", "阶段", "1:n", "项目包含的交付阶段"),
					tplRel("produces", "产出交付物", "阶段", "交付物", "1:n", "阶段产出的交付物"),
					tplRel("requires_role", "需要角色", "阶段", "角色", "n:n", "阶段需要的参与角色"),
					tplRel("faces_risk", "面临风险", "项目", "风险", "1:n", "项目面临的风险"),
				},
			},
		},
	}
}

// ListTemplates 返回内置行业模板列表。
func (s *Service) ListTemplates(_ context.Context) ([]*types.CompileTemplateInfo, error) {
	return compileIndustryTemplates(), nil
}

// CreateSpaceFromTemplate 按行业模板一键创建编译空间，并生成初始本体 Schema 草稿资产。
func (s *Service) CreateSpaceFromTemplate(
	ctx context.Context, req *types.CreateCompileSpaceFromTemplateRequest,
) (*types.CreateCompileSpaceFromTemplateResponse, error) {
	if req == nil || strings.TrimSpace(req.TemplateID) == "" {
		return nil, compileBadRequest("template_id is required")
	}
	templateID := strings.TrimSpace(req.TemplateID)
	var template *types.CompileTemplateInfo
	for _, item := range compileIndustryTemplates() {
		if item.ID == templateID {
			template = item
			break
		}
	}
	if template == nil {
		return nil, compileNotFound("compile template not found")
	}
	schema := sanitizeCompileSchema(template.Schema)
	if len(schema.Objects) == 0 {
		return nil, compileBadRequest("template schema is empty")
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = template.Name
	}
	description := strings.TrimSpace(req.Description)
	if description == "" {
		description = template.Description
	}
	space, err := s.CreateSpace(ctx, &types.CreateCompileSpaceRequest{
		Name:        name,
		Description: description,
		Visibility:  req.Visibility,
	})
	if err != nil {
		return nil, err
	}

	now := time.Now()
	asset := &types.CompileAsset{
		ID:          uuid.NewString(),
		TenantID:    compileTenantID(ctx),
		SpaceID:     space.ID,
		Kind:        types.CompileAssetKindOntologySchema,
		Name:        template.Name + " Schema",
		Description: "来自行业模板：" + template.Name,
		Status:      types.CompileAssetStatusDraft,
		Content:     mustJSON(schema),
		Stats: mustJSON(map[string]interface{}{
			"objects":   len(schema.Objects),
			"relations": len(schema.Relations),
		}),
		SourceRefs:  types.StringArray{},
		SourceState: mustJSON(types.CompileSourceState{CheckedAt: &now}),
		CreatedBy:   compileCaller(ctx).UserID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateAsset(ctx, asset); err != nil {
		// 资产创建失败时回滚空间，避免留下空壳空间。
		_ = s.repo.DeleteSpaceCascade(ctx, compileTenantID(ctx), space.ID)
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileTemplateApplied, space.ID, asset.ID,
		map[string]interface{}{"template_id": template.ID})
	return &types.CreateCompileSpaceFromTemplateResponse{
		Space:    space,
		Asset:    asset,
		Template: template,
	}, nil
}
