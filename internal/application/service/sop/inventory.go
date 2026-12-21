// inventory.go 提供「当前租户真实可用」的技能/MCP 清单，以及 AI 编排、发布、
// 运行前共用的引用清理与校验口径。
//
// 为什么必须服务端计算：AI 编排时模型很容易凭空写出不存在的技能/MCP 名称；
// 运行期若静默丢弃这些引用，用户只会看到步骤莫名「没有工具/技能」。
// 口径统一为：清单由服务端从真实配置读取，未知引用在草稿阶段剥离并提示，
// 发布/运行前强校验阻断。

package sop

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// TenantSkillLister 列出当前租户全部已安装技能（实现：repository.TenantSkillRepository）。
type TenantSkillLister interface {
	ListSkillsByTenant(ctx context.Context, tenantID uint64) ([]*types.TenantSkillEntity, error)
}

// RoleLister 列出当前租户的智能体角色（实现：interfaces.CustomAgentRepository）。
// 编排/校验清单需要角色信息来计算「角色允许的技能范围」。
type RoleLister interface {
	ListAgentsByTenantID(ctx context.Context, tenantID uint64) ([]*types.CustomAgent, error)
}

// InventorySource 提供当前租户真实可用的编排资源清单。
type InventorySource interface {
	Inventory(ctx context.Context, tenantID uint64) (Inventory, error)
}

// RoleSkillScope 执行角色层面的技能范围快照（来自 CustomAgent.Config）。
type RoleSkillScope struct {
	AgentID        string
	Name           string
	Mode           string   // all | selected | none | ""（旧数据按 all/未限制处理）
	SelectedSkills []string // Mode=selected 时角色勾选的技能
}

// RealInventory 从真实仓储读取技能、MCP、角色清单。
type RealInventory struct {
	MCPs   MCPServiceLister
	Skills TenantSkillLister
	Roles  RoleLister
}

// NewRealInventory 构造真实清单读取器。
func NewRealInventory(mcps MCPServiceLister, skills TenantSkillLister) *RealInventory {
	return &RealInventory{MCPs: mcps, Skills: skills}
}

// WithRoles 注入角色仓储，启用按执行角色收窄技能清单的能力。
func (r *RealInventory) WithRoles(roles RoleLister) *RealInventory {
	if r != nil {
		r.Roles = roles
	}
	return r
}

// Inventory 读取租户启用的 MCP 服务与已安装且启用的技能。
//
// 返回值 Enforce=true：即使清单为空也代表「真实没有可用资源」，后续校验不能
// 再按「未提供清单就不限制」放行。
func (r *RealInventory) Inventory(ctx context.Context, tenantID uint64) (Inventory, error) {
	inv := Inventory{Enforce: true, Skills: []string{}, MCPs: []string{}}
	if r == nil {
		return inv, nil
	}
	if r.MCPs != nil {
		list, err := r.MCPs.List(ctx, tenantID)
		if err != nil {
			return Inventory{}, fmt.Errorf("读取可用 MCP 清单失败：%w", err)
		}
		for _, svc := range list {
			if svc == nil || !svc.Enabled {
				continue
			}
			if name := strings.TrimSpace(svc.Name); name != "" {
				inv.MCPs = append(inv.MCPs, name)
			}
		}
	}
	// Know 知识库 MCP 是平台内置默认服务（新 agent 节点的默认挂载），无论租户是否
	// 单独配置都视为可用，避免默认值被当成「编造」清掉或阻断发布。
	inv.MCPs = append(inv.MCPs, types.SopDefaultMCPServer)

	if r.Skills != nil {
		rows, err := r.Skills.ListSkillsByTenant(ctx, tenantID)
		if err != nil {
			return Inventory{}, fmt.Errorf("读取可用技能清单失败：%w", err)
		}
		for _, row := range rows {
			view := row.ServedView()
			if view == nil || !view.Enabled {
				continue
			}
			if name := strings.TrimSpace(view.Name); name != "" {
				inv.Skills = append(inv.Skills, name)
			}
		}
	}
	inv.Skills = dedupeSorted(inv.Skills)
	inv.MCPs = dedupeSorted(inv.MCPs)

	// 角色清单与技能范围：用于按执行角色收窄可选技能，并在提示词里说明角色约束。
	if r.Roles != nil {
		roles, err := r.Roles.ListAgentsByTenantID(ctx, tenantID)
		if err != nil {
			return Inventory{}, fmt.Errorf("读取可用角色清单失败：%w", err)
		}
		inv.RoleScopes = make(map[string]RoleSkillScope, len(roles))
		seenAgents := make(map[string]bool, len(roles))
		for _, role := range roles {
			if role == nil {
				continue
			}
			id := strings.TrimSpace(role.ID)
			if id == "" || seenAgents[id] {
				continue
			}
			// 内置智能体（builtin-smart-reasoning 等）不是 SOP 节点的执行角色候选：
			// 与设计器前端过滤口径一致，避免 AI 编排从清单里挑中它们。
			if role.IsBuiltin || types.IsBuiltinAgentID(id) || strings.HasPrefix(strings.ToLower(id), "builtin-") {
				continue
			}
			seenAgents[id] = true
			name := strings.TrimSpace(role.Name)
			inv.Agents = append(inv.Agents, InventoryItem{ID: id, Name: name})
			inv.RoleScopes[id] = RoleSkillScope{
				AgentID:        id,
				Name:           name,
				Mode:           strings.TrimSpace(role.Config.SkillsSelectionMode),
				SelectedSkills: append([]string(nil), role.Config.SelectedSkills...),
			}
		}
		sort.Slice(inv.Agents, func(i, j int) bool {
			if inv.Agents[i].Name != inv.Agents[j].Name {
				return inv.Agents[i].Name < inv.Agents[j].Name
			}
			return inv.Agents[i].ID < inv.Agents[j].ID
		})
	}
	return inv, nil
}

// roleSkillScopeForNode 取节点所选执行角色的技能范围快照。
// 平台节点看 executor.agent_id；CLI 节点看可选 executor.role_id。
func roleSkillScopeForNode(inv Inventory, n *types.SopNode) (RoleSkillScope, bool) {
	if n == nil || inv.RoleScopes == nil {
		return RoleSkillScope{}, false
	}
	roleID := strings.TrimSpace(n.Executor.AgentID)
	if n.Executor.Kind == types.SopExecutorCLI && n.Executor.RoleID != nil {
		if id := strings.TrimSpace(*n.Executor.RoleID); id != "" {
			roleID = id
		}
	}
	if roleID == "" {
		return RoleSkillScope{}, false
	}
	scope, ok := inv.RoleScopes[roleID]
	return scope, ok
}

func roleScopeName(scope RoleSkillScope) string {
	if name := strings.TrimSpace(scope.Name); name != "" {
		return name
	}
	if id := strings.TrimSpace(scope.AgentID); id != "" {
		return id
	}
	return "所选角色"
}

// allowedSkillsForNode 返回节点在角色范围内可用的技能（均已安装）。
// restricted=false 表示清单不含角色信息，按租户全量已安装技能处理。
func allowedSkillsForNode(inv Inventory, n *types.SopNode) (allowed []string, scope RoleSkillScope, restricted bool) {
	scope, ok := roleSkillScopeForNode(inv, n)
	if !ok {
		return inv.Skills, RoleSkillScope{}, false
	}
	switch scope.Mode {
	case "none":
		return []string{}, scope, true
	case "selected":
		out := make([]string, 0, len(scope.SelectedSkills))
		for _, name := range dedupeIDs(scope.SelectedSkills) {
			if containsName(inv.Skills, name) {
				out = append(out, name)
			}
		}
		return dedupeSorted(out), scope, true
	default: // all / 空串（旧数据按未限制处理）
		return inv.Skills, scope, true
	}
}

// ScopedInventoryForNode 返回按指定节点角色范围收窄技能后的清单副本，供节点模式编排
// 提示词使用（AI 只看到该角色真正可用的技能）。原清单的 RoleScopes 保留给服务端校验用。
func ScopedInventoryForNode(inv Inventory, node *types.SopNode) Inventory {
	if !inv.Enforce || node == nil {
		return inv
	}
	allowed, _, restricted := allowedSkillsForNode(inv, node)
	if !restricted {
		return inv
	}
	out := inv
	out.Skills = allowed
	// 已按该节点角色收窄，提示词不再重复列出其他角色的范围。
	out.RoleScopes = nil
	return out
}

// SanitizeInventoryRefs 按真实清单清理节点上的未知技能/MCP 引用，返回给用户看的修正说明。
//
// 只清理 agent 节点；非强制清单（Enforce=false，多为测试/旧调用）不处理。
// 清理后若原显式清单一个都没剩下，则回退为 nil（沿用角色默认技能 / 默认 MCP），
// 而不是保留空数组把节点能力全部关掉。
func SanitizeInventoryRefs(def *types.SopDefinition, inv Inventory) []string {
	if def == nil || !inv.Enforce {
		return nil
	}
	var notes []string
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.Type != "" && n.Type != types.SopNodeTypeAgent {
			continue
		}
		label := nodeLabel(n)
		if n.Skills != nil {
			allowed, scope, restricted := allowedSkillsForNode(inv, n)
			var kept, unknown, forbidden []string
			for _, raw := range n.Skills {
				name := strings.TrimSpace(raw)
				if name == "" {
					continue
				}
				if !containsName(inv.Skills, name) {
					unknown = append(unknown, name)
					continue
				}
				if restricted && !containsName(allowed, name) {
					forbidden = append(forbidden, name)
					continue
				}
				kept = append(kept, name)
			}
			if len(unknown) > 0 {
				notes = append(notes, fmt.Sprintf("%s：技能 %s 不存在，已从技能清单移除",
					label, strings.Join(unknown, "、")))
			}
			if len(forbidden) > 0 {
				notes = append(notes, fmt.Sprintf("%s：技能 %s 不在执行角色「%s」允许范围内，已从技能清单移除",
					label, strings.Join(forbidden, "、"), roleScopeName(scope)))
			}
			if len(unknown)+len(forbidden) > 0 {
				if len(n.Skills) > 0 && len(kept) == 0 {
					n.Skills = nil
					notes = append(notes,
						fmt.Sprintf("%s：没有保留任何有效技能，已改为沿用角色默认技能", label))
				} else {
					n.Skills = dedupeIDs(kept)
				}
			}
		}
		if n.MCP != nil {
			kept, dropped := filterKnownNames(n.MCP, inv.MCPs)
			if len(dropped) > 0 {
				notes = append(notes,
					fmt.Sprintf("%s：MCP 服务 %s 不存在，已从 MCP 清单移除", label, strings.Join(dropped, "、")))
				if len(n.MCP) > 0 && len(kept) == 0 {
					n.MCP = nil
					notes = append(notes,
						fmt.Sprintf("%s：没有保留任何有效 MCP，已改为沿用默认 MCP", label))
				} else {
					n.MCP = kept
				}
			}
		}
	}
	return notes
}

// ValidateDefinitionInventory 校验流程定义里的技能/MCP 引用都真实可用（技能还需在
// 节点执行角色允许范围内），返回逐条白话错误。
//
// Enforce=false（无真实清单）时不校验，保持旧调用/测试兼容。
func ValidateDefinitionInventory(def *types.SopDefinition, inv Inventory) []string {
	if def == nil || !inv.Enforce {
		return nil
	}
	var errs []string
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.Type != "" && n.Type != types.SopNodeTypeAgent {
			continue
		}
		label := nodeLabel(n)
		// 执行角色校验：清单按真实自定义智能体计算（内置智能体已被排除）；
		// 空清单同样代表「确实没有可用角色」，不允许残留任意 agent_id。
		if (n.Executor.Kind == "" || n.Executor.Kind == types.SopExecutorPlatformAgent) && inv.Enforce {
			if agentID := strings.TrimSpace(n.Executor.AgentID); agentID != "" && !agentInInventory(inv, agentID) {
				errs = append(errs, fmt.Sprintf("%s：执行角色不存在或不可用：%s（请重新选择平台智能体）", label, agentID))
			}
		}
		allowed, scope, restricted := allowedSkillsForNode(inv, n)
		for _, raw := range n.Skills {
			skill := strings.TrimSpace(raw)
			if skill == "" {
				continue
			}
			if !containsName(inv.Skills, skill) {
				errs = append(errs, fmt.Sprintf("%s：技能不存在：%s", label, skill))
				continue
			}
			if restricted && !containsName(allowed, skill) {
				errs = append(errs, fmt.Sprintf("%s：技能不在执行角色「%s」允许范围内：%s",
					label, roleScopeName(scope), skill))
			}
		}
		for _, mcp := range n.MCP {
			if isBuiltinMCPServer(mcp) {
				continue
			}
			if !containsName(inv.MCPs, mcp) {
				errs = append(errs, fmt.Sprintf("%s：MCP 服务不存在：%s", label, mcp))
			}
		}
	}
	return errs
}

// CollectDroppedInventoryGaps 在清理未知/越权引用之前，把这些引用转成能力缺口
// （模型没主动输出 capability_gaps 时的兜底之一）。
func CollectDroppedInventoryGaps(def *types.SopDefinition, inv Inventory) []CapabilityGap {
	if def == nil || !inv.Enforce {
		return nil
	}
	var gaps []CapabilityGap
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.Type != "" && n.Type != types.SopNodeTypeAgent {
			continue
		}
		allowed, scope, restricted := allowedSkillsForNode(inv, n)
		for _, raw := range n.Skills {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			switch {
			case !containsName(inv.Skills, name):
				gaps = append(gaps, CapabilityGap{
					NodeID:     n.ID,
					Need:       "技能：" + name,
					Reason:     "当前租户没有安装该技能，已从节点技能清单移除",
					Suggestion: "到「平台设置 → 技能管理」安装该技能后重试，或改用现有技能/script 节点替代",
				})
			case restricted && !containsName(allowed, name):
				gaps = append(gaps, CapabilityGap{
					NodeID:     n.ID,
					Need:       "技能：" + name,
					Reason:     fmt.Sprintf("该技能不在执行角色「%s」允许范围内，已从节点技能清单移除", roleScopeName(scope)),
					Suggestion: "到智能体角色配置里勾选该技能（或切换角色），或改用角色已允许的技能",
				})
			}
		}
		for _, raw := range n.MCP {
			name := strings.TrimSpace(raw)
			if name == "" || isBuiltinMCPServer(name) {
				continue
			}
			if !containsName(inv.MCPs, name) {
				gaps = append(gaps, CapabilityGap{
					NodeID:     n.ID,
					Need:       "MCP：" + name,
					Reason:     "当前租户没有启用该 MCP 服务，已从节点 MCP 清单移除",
					Suggestion: "到「平台设置 → MCP 服务」配置并启用该服务，或改用 script 节点直接调用接口",
				})
			}
		}
	}
	return gaps
}

var (
	externalCapabilityRe = regexp.MustCompile(
		`(?i)(https?://|\bapi\b|\bgithub\b|\bproducthunt\b|\bproduct hunt\b|\bwebhook\b|\bcurl\b|\bwget\b|\brss\b|\bscrape\b|\bcrawl\b|\bfetch\b|\bbrowser\b)`)
	externalCapabilityWords = []string{
		"联网", "网页", "爬取", "抓取", "抓包", "下载", "浏览器", "外部接口", "调用接口", "外部数据",
		"网页搜索", "网络搜索", "检索网页", "网页抓取",
	}
)

// needsExternalCapability 用关键词粗判任务书是否涉及外部网络/API 访问。
func needsExternalCapability(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	if externalCapabilityRe.MatchString(text) {
		return true
	}
	for _, kw := range externalCapabilityWords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

// effectiveSkillCount 计算节点实际可继承/显式拥有的技能数量（清理之后调用）。
func effectiveSkillCount(inv Inventory, n *types.SopNode) int {
	if n.Skills != nil {
		return len(dedupeIDs(n.Skills))
	}
	if scope, ok := roleSkillScopeForNode(inv, n); ok {
		switch scope.Mode {
		case "none":
			return 0
		case "selected":
			count := 0
			for _, name := range dedupeIDs(scope.SelectedSkills) {
				if containsName(inv.Skills, name) {
					count++
				}
			}
			return count
		default:
			return len(inv.Skills)
		}
	}
	return len(inv.Skills)
}

func hasExternalMCP(n *types.SopNode) bool {
	for _, raw := range n.MCP {
		name := strings.TrimSpace(raw)
		if name != "" && !isBuiltinMCPServer(name) {
			return true
		}
	}
	return false
}

// gapCoversExternalNeed 判断已有缺口是否已覆盖「联网/外部访问」这一能力维度。
func gapCoversExternalNeed(g CapabilityGap) bool {
	text := strings.ToLower(strings.Join([]string{g.Need, g.Reason, g.Suggestion}, " "))
	for _, kw := range []string{"联网", "外部", "网络", "api", "http", "github", "mcp", "抓取", "爬取", "网页", "搜索", "web", "爬虫", "浏览器"} {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

// FallbackCapabilityGaps 模型没输出 capability_gaps 时的服务端兜底：
// 节点没有任何可用技能/外部 MCP，但任务书明显涉及外部网络/API 访问时补一条缺口。
// existing 已覆盖的节点不再重复补。
func FallbackCapabilityGaps(
	def *types.SopDefinition, inv Inventory, existing []CapabilityGap,
) []CapabilityGap {
	if def == nil || !inv.Enforce {
		return nil
	}
	noted := make(map[string]bool, len(existing))
	for _, g := range existing {
		if g.NodeID == "" {
			continue
		}
		// 只有已经提到外部/联网能力相关的缺口才视为已覆盖；像「技能不存在」
		// 这类引用缺口并不代表联网需求已被识别，仍需补兜底缺口。
		if gapCoversExternalNeed(g) {
			noted[g.NodeID] = true
		}
	}
	var out []CapabilityGap
	for i := range def.Nodes {
		n := &def.Nodes[i]
		if n.Type != "" && n.Type != types.SopNodeTypeAgent {
			continue
		}
		if noted[n.ID] {
			continue
		}
		if effectiveSkillCount(inv, n) > 0 || hasExternalMCP(n) || n.WebSearchEnabled {
			continue
		}
		text := strings.Join([]string{n.Name, n.TaskPrompt, n.ExtraRules}, "\n")
		if !needsExternalCapability(text) {
			continue
		}
		out = append(out, CapabilityGap{
			NodeID:     n.ID,
			Need:       "联网/外部数据访问能力",
			Reason:     "该步骤任务涉及外部网络或 API 访问，但节点既没有可用技能，也没有配置外部 MCP（仅有默认能力/知识库）",
			Suggestion: "到「平台设置 → 技能管理 / MCP 服务」安装或配置对应能力，或把该步骤改为 script 节点直接调用接口",
		})
	}
	return out
}

// InventoryPromptBlock 把真实清单渲染成提示词片段，供 AI 编排严格按清单选择。
func InventoryPromptBlock(inv Inventory) string {
	var b strings.Builder
	b.WriteString("## 当前真实可用的资源清单（只能从清单中选择，禁止编造）\n\n")
	if !inv.Enforce {
		b.WriteString("- 本次未提供服务端清单：不要填写 skills / mcp，留空沿用角色默认配置。\n")
	} else {
		if len(inv.Agents) > 0 {
			names := make([]string, 0, len(inv.Agents))
			for _, a := range inv.Agents {
				label := a.Name
				if label == "" {
					label = a.ID
				}
				names = append(names, fmt.Sprintf("%s（%s）", label, a.ID))
			}
			b.WriteString("- 可用执行角色（executor.agent_id 只能填这些）：" + strings.Join(names, "、") + "\n")
		}
		if len(inv.RoleScopes) > 0 {
			b.WriteString("- 角色技能范围（节点显式选的技能还必须在该角色允许范围内，否则会被移除）：\n")
			ids := make([]string, 0, len(inv.RoleScopes))
			for id := range inv.RoleScopes {
				ids = append(ids, id)
			}
			sort.Slice(ids, func(i, j int) bool {
				ni, nj := inv.RoleScopes[ids[i]].Name, inv.RoleScopes[ids[j]].Name
				if ni != nj {
					return ni < nj
				}
				return ids[i] < ids[j]
			})
			for _, id := range ids {
				scope := inv.RoleScopes[id]
				desc := "全部已安装技能"
				switch scope.Mode {
				case "none":
					desc = "不使用技能"
				case "selected":
					allowed := make([]string, 0, len(scope.SelectedSkills))
					for _, name := range dedupeIDs(scope.SelectedSkills) {
						if containsName(inv.Skills, name) {
							allowed = append(allowed, name)
						}
					}
					if len(allowed) > 0 {
						desc = "仅可用：" + strings.Join(dedupeSorted(allowed), "、")
					} else {
						desc = "未配置可用技能（selected 为空或勾选的技能未安装）"
					}
				}
				b.WriteString(fmt.Sprintf("  · %s（%s）：%s\n", roleScopeName(scope), id, desc))
			}
		}
		if len(inv.Skills) > 0 {
			b.WriteString("- 租户已安装技能清单（skills 只能填这些名字，且需满足节点角色范围）：" + strings.Join(inv.Skills, "、") + "\n")
		} else {
			b.WriteString("- 当前没有已安装且启用的技能：不要填写 skills（留空或省略，沿用角色默认）。\n")
		}
		if len(inv.MCPs) > 0 {
			b.WriteString("- 可用 MCP 服务（mcp 只能填这些名字）：" + strings.Join(inv.MCPs, "、") + "\n")
		} else {
			b.WriteString("- 当前没有启用的 MCP 服务：不要填写 mcp（留空或省略，沿用默认）。\n")
		}
		b.WriteString("- 不在清单中或超出角色范围的技能/MCP 会被服务端直接移除并列为警告；拿不准就留空。\n")
	}
	// 选型与能力缺口规则与是否有清单无关：即使没注入清单也要指导模型正确产出。
	b.WriteString("- 每个 agent 节点都必须配置 executor，并从上面的可用执行角色里选一个填 agent_id；清单为空时写 {\"kind\":\"platform_agent\"}，由用户后续选择。\n")
	b.WriteString("- 选型规则：分析、写作、提取、审阅、规划用 agent 并留空 skills/mcp（沿用默认能力）；只有上游已经产出文件后的确定性文件处理/校验/构建才用 script 节点，不要用 script 节点访问网络或读取不存在的文件。\n")
	b.WriteString("- 需要检索公开网页/联网核验信息的 agent 节点把 web_search_enabled 设为 true（平台已配置搜索服务时可用）；需要调用特定外部 API 但清单里没有合适能力时，不要编造接口或写联网脚本，保持 agent 节点并在 capability_gaps 说明。\n")
	b.WriteString("- 若某步骤确实找不到合适的技能/MCP（包括用户点名但未安装的），不要编造或硬填：把节点保持为合适的类型并留空 skills/mcp，" +
		"同时在输出 JSON 顶层的 capability_gaps 中逐条写明 node_id / need / reason / suggestion；用户点名但未安装的名字只写进 capability_gaps，不要写进节点 skills/mcp。\n")
	return b.String()
}

func nodeLabel(n *types.SopNode) string {
	if n == nil {
		return ""
	}
	if name := strings.TrimSpace(n.Name); name != "" {
		return "步骤「" + name + "」"
	}
	return "步骤 " + n.ID
}

// hasAgentItem 判断执行角色是否在真实清单内；空清单不允许任何 agent_id。
func hasAgentItem(items []InventoryItem, id string) bool {
	target := strings.TrimSpace(id)
	if target == "" {
		return true
	}
	for _, it := range items {
		if strings.EqualFold(strings.TrimSpace(it.ID), target) {
			return true
		}
	}
	return false
}

// agentInInventory 校验执行角色：优先看真实 Agents 清单；旧调用只带了角色技能范围
// （RoleScopes）且 Agents 为空时按范围里的角色放行；两者都没有则视为不存在。
func agentInInventory(inv Inventory, id string) bool {
	target := strings.TrimSpace(id)
	if target == "" {
		return true
	}
	if len(inv.Agents) > 0 {
		return hasAgentItem(inv.Agents, target)
	}
	if inv.RoleScopes != nil {
		_, ok := inv.RoleScopes[target]
		return ok
	}
	return false
}

func isBuiltinMCPServer(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), types.SopDefaultMCPServer)
}

// filterKnownNames 保留清单内的名字（保持原顺序），返回保留结果与被剔除的名字。
func filterKnownNames(got, allowed []string) (kept, dropped []string) {
	if allowed == nil {
		return got, nil
	}
	for _, name := range got {
		trimmed := strings.TrimSpace(name)
		if containsName(allowed, trimmed) {
			kept = append(kept, trimmed)
			continue
		}
		dropped = append(dropped, trimmed)
	}
	return kept, dropped
}

func containsName(list []string, name string) bool {
	target := strings.TrimSpace(name)
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), target) {
			return true
		}
	}
	return false
}

func dedupeSorted(list []string) []string {
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, item := range list {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}
