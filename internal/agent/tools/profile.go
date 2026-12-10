// profile.go 是智能体侧的画像工具：按需读取当前用户的画像（人/事/物）。
//
// 口径：
//   - 只读、幂等；工具参数里没有 tenant/user，身份一律取 ctx，模型写不出「查别人的画像」；
//   - 不做每轮注入：只有当模型判断需要个人上下文（安排、规划、给建议）时才调用；
//   - 未登录 / 合成用户（API Key、匿名）不注册，调用也只得到可读的空结果。
package tools

import (
	"context"
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
)

// ToolProfileLookup 是画像读取的工具名。
const ToolProfileLookup = "profile_lookup"

// ProfileLookup 是工具对画像服务的窄契约（真实实现 = *profile.Service）。
type ProfileLookup interface {
	Lookup(ctx context.Context, tenantID uint64, ownerID, domain, query string) (*ProfileLookupResult, error)
}

// ProfileLookupResult 是工具侧的画像读取结果（只含模型能读的字段）。
type ProfileLookupResult struct {
	Domains []ProfileDomain `json:"domains"`
}

// ProfileDomain 是某域的画像条目。
type ProfileDomain struct {
	Domain string          `json:"domain"`
	Items  []ProfileEntry  `json:"items"`
}

// ProfileEntry 是单条画像。
type ProfileEntry struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Value       string `json:"value"`
	Unconfirmed bool   `json:"unconfirmed,omitempty"`
}

// ProfileLookupInput 是工具入参。
type ProfileLookupInput struct {
	Domain string `json:"domain" jsonschema:"enum=person,enum=work,enum=resource,enum=all,description=画像域：person(人)/work(事)/resource(物)/all(全部)"`
	Query  string `json:"query" jsonschema:"description=可选检索词，用于挑出相关画像条目"`
}

// ProfileLookupTool 实现 types.Tool。
type ProfileLookupTool struct {
	src ProfileLookup
}

// NewProfileLookupTool 构造画像读取工具。src 为 nil 时执行会返回可读失败。
func NewProfileLookupTool(src ProfileLookup) types.Tool {
	return &ProfileLookupTool{src: src}
}

// Name 返回工具名。
func (t *ProfileLookupTool) Name() string { return ToolProfileLookup }

// Description 返回工具描述（含「不要每次都调」的使用约束）。
func (t *ProfileLookupTool) Description() string {
	return "查询当前用户的画像（人 / 事 / 物）。当用户要求安排、规划、给建议，或需要理解其偏好与工作方式时调用。" +
		"不要每次都调，只在确实需要个人上下文时用。"
}

// Parameters 返回工具入参 schema。
func (t *ProfileLookupTool) Parameters() json.RawMessage {
	return utils.GenerateSchema[ProfileLookupInput]()
}

// Execute 读取画像。
func (t *ProfileLookupTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if t.src == nil {
		return &types.ToolResult{Success: false, Error: "profile lookup is not available"}, nil
	}
	var in ProfileLookupInput
	if len(args) > 0 {
		_ = json.Unmarshal(args, &in)
	}
	domain := in.Domain
	if domain == "all" {
		domain = ""
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || caller.UserID == "" || types.IsSyntheticUserID(caller.UserID) {
		return &types.ToolResult{Success: false, Error: "profile is only available for signed-in users"}, nil
	}

	res, err := t.src.Lookup(ctx, caller.TenantID, caller.UserID, domain, in.Query)
	if err != nil {
		return &types.ToolResult{Success: false, Error: err.Error()}, nil
	}
	out, _ := json.Marshal(res)
	return &types.ToolResult{Success: true, Output: string(out), Data: map[string]interface{}{"profile": res}}, nil
}
