package container

import (
	"context"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	profilesvc "github.com/Tencent/WeKnora/internal/application/service/profile"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// profileToolsAdapter 把 *profile.Service 适配成 tools.ProfileLookup。
type profileToolsAdapter struct {
	inner *profilesvc.Service
}

// Lookup 实现 tools.ProfileLookup：调用服务层并转换成工具的窄结构。
func (a profileToolsAdapter) Lookup(
	ctx context.Context, tenantID uint64, ownerID, domain, query string,
) (*tools.ProfileLookupResult, error) {
	if a.inner == nil {
		return &tools.ProfileLookupResult{}, nil
	}
	domains, err := a.inner.LookupForTool(ctx, tenantID, ownerID, domain, query)
	if err != nil {
		return nil, err
	}
	res := &tools.ProfileLookupResult{}
	for _, d := range domains {
		pd := tools.ProfileDomain{Domain: d.Domain}
		for _, it := range d.Items {
			pd.Items = append(pd.Items, tools.ProfileEntry{
				Key: it.Key, Name: it.Name, Value: it.Value, Unconfirmed: it.Unconfirmed,
			})
		}
		res.Domains = append(res.Domains, pd)
	}
	return res, nil
}

// profileLookupSetter 是 agentService.SetProfileLookup 的最小接口面。
type profileLookupSetter interface {
	SetProfileLookup(tools.ProfileLookup)
}

// wireProfileToolsToAgents 把画像服务作为工具注入 agent 服务；未装配时静默跳过。
func wireProfileToolsToAgents(agents interfaces.AgentService, svc *profilesvc.Service) {
	if agents == nil || svc == nil {
		return
	}
	setter, ok := agents.(profileLookupSetter)
	if !ok {
		logger.Warn(context.Background(), "[Profile] agent service does not implement SetProfileLookup; tool unavailable")
		return
	}
	setter.SetProfileLookup(profileToolsAdapter{inner: svc})
}
