package compile

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// officialSkillIDPrefix 标识内置官方 Skill；其余 ID 视为工作区技能目录 ID。
const officialSkillIDPrefix = "official:"

const (
	officialSkillOntologyID = "official:ontology"
	officialSkillGraphID    = "official:graph"
)

// ListOfficialSkills 返回知识编译内置官方 Skill（编译模板 + 行业模板）。
// 官方 Skill 不落库：会话中选择后直接注入编译提示词，面板中展示调用说明。
func (s *Service) ListOfficialSkills(_ context.Context) ([]*types.CompileOfficialSkill, error) {
	skills := []*types.CompileOfficialSkill{
		{
			ID:          officialSkillOntologyID,
			Name:        "本体语义构建",
			Template:    types.CompileTemplateOntology,
			Description: "从文档中提炼对象、属性与关系，生成可审阅的本体 Schema 提案。",
			Usage:       "在编译会话的「调用 Skill」中选择后，填写业务目标即可生成 Schema 提案；适合概念多、规则严谨的业务域。",
			Instructions: "优先识别稳定的业务对象与它们之间的关系，属性要能支撑业务问答与推理，" +
				"对象与关系命名使用业务通用术语，并明确属性类型与必填约束。",
		},
		{
			ID:          officialSkillGraphID,
			Name:        "知识图谱构建",
			Template:    types.CompileTemplateGraph,
			Description: "直接从文档抽取实体与关系并沉淀为知识图谱资产，支持图谱探索与检索。",
			Usage:       "在编译会话的「调用 Skill」中选择后直接构建知识图谱；适合挖掘跨文档关联与探索性问题。",
			Instructions: "重点抽取文档中的人、事、物及其关联，关系方向与类型要语义明确，" +
				"同名实体合并为同一节点并保留来源证据。",
		},
	}
	for _, tpl := range compileIndustryTemplates() {
		if tpl == nil {
			continue
		}
		skills = append(skills, &types.CompileOfficialSkill{
			ID:                officialSkillIDPrefix + "template:" + tpl.ID,
			Name:              "行业模板 · " + tpl.Name,
			Template:          types.CompileTemplateOntology,
			Description:       strings.TrimSpace(tpl.Description + " " + tpl.Scenario),
			Usage:             "在编译会话的「调用 Skill」中选择后，将自动带入该行业预置 Schema 与推荐目标，可继续编辑后生成提案。",
			RecommendedPrompt: tpl.Goal,
			Instructions: fmt.Sprintf("按「%s」行业预置 Schema 抽取对象与关系实例，"+
				"Schema 未覆盖但业务目标明确要求的对象可补充建议，但不要改动已有对象与关系定义。", tpl.Name),
			Schema: tpl.Schema,
		})
	}
	return skills, nil
}

// findOfficialSkill 按 ID 查找官方 Skill；非官方前缀返回 nil。
func findOfficialSkill(skillID string) *types.CompileOfficialSkill {
	skillID = strings.TrimSpace(skillID)
	if !strings.HasPrefix(skillID, officialSkillIDPrefix) {
		return nil
	}
	skills, _ := (&Service{}).ListOfficialSkills(context.Background())
	for _, skill := range skills {
		if skill != nil && skill.ID == skillID {
			return skill
		}
	}
	return nil
}
