package container

import (
	"context"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/service"
	insightsvc "github.com/Tencent/WeKnora/internal/application/service/insight"
	profilesvc "github.com/Tencent/WeKnora/internal/application/service/profile"
	workbenchservice "github.com/Tencent/WeKnora/internal/application/service/workbench"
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

// workbenchProfileAdapter 把 *profile.Service 适配成工作台规划用的画像读取面。
type workbenchProfileAdapter struct {
	inner *profilesvc.Service
}

// ReadProfileFacts 实现 workbenchservice.ProfileFactReader：按三域返回可读条目。
func (a workbenchProfileAdapter) ReadProfileFacts(
	ctx context.Context, tenantID uint64, ownerID string,
) ([]workbenchservice.ProfileFact, error) {
	if a.inner == nil {
		return nil, nil
	}
	domains, err := a.inner.LookupForTool(ctx, tenantID, ownerID, "", "")
	if err != nil {
		return nil, err
	}
	facts := make([]workbenchservice.ProfileFact, 0, len(domains))
	for _, d := range domains {
		for _, it := range d.Items {
			facts = append(facts, workbenchservice.ProfileFact{
				Domain: d.Domain, Name: it.Name, Value: it.Value, Unconfirmed: it.Unconfirmed,
			})
		}
	}
	return facts, nil
}

// insightProfileAdapter 把 *profile.Service 适配成洞察「个性探索」的画像读取面。
// 只读，不回写画像；未装配时个性探索按 0 维降级。
type insightProfileAdapter struct {
	inner *profilesvc.Service
}

// ReadProfileFacts 实现 insight.ProfileReader：按三域返回可读条目。
func (a insightProfileAdapter) ReadProfileFacts(
	ctx context.Context, tenantID uint64, ownerID string,
) ([]insightsvc.ProfileFact, error) {
	if a.inner == nil {
		return nil, nil
	}
	domains, err := a.inner.LookupForTool(ctx, tenantID, ownerID, "", "")
	if err != nil {
		return nil, err
	}
	facts := make([]insightsvc.ProfileFact, 0)
	for _, d := range domains {
		for _, it := range d.Items {
			facts = append(facts, insightsvc.ProfileFact{
				Domain: d.Domain, Name: it.Name, Value: it.Value,
			})
		}
	}
	return facts, nil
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

// meetingProfileAdapter 把 *profile.Service 适配成 service.MeetingProfileReader。
type meetingProfileAdapter struct {
	inner *profilesvc.Service
}

// ReadProfileFacts 实现 service.MeetingProfileReader：按三域返回可读条目。
func (a meetingProfileAdapter) ReadProfileFacts(
	ctx context.Context, tenantID uint64, ownerID string,
) ([]service.MeetingProfileFact, error) {
	if a.inner == nil {
		return nil, nil
	}
	domains, err := a.inner.LookupForTool(ctx, tenantID, ownerID, "", "")
	if err != nil {
		return nil, err
	}
	facts := make([]service.MeetingProfileFact, 0)
	for _, d := range domains {
		for _, it := range d.Items {
			facts = append(facts, service.MeetingProfileFact{
				Domain: d.Domain, Name: it.Name, Value: it.Value, Unconfirmed: it.Unconfirmed,
			})
		}
	}
	return facts, nil
}

// meetingProfileSetter 是会议引擎注入画像读取器的最小接口面。
type meetingProfileSetter interface {
	SetProfileReader(service.MeetingProfileReader)
}

// wireMeetingProfile 把画像服务注入会议引擎：各智能体发言时读取当前用户画像并注入上下文。
func wireMeetingProfile(engine interfaces.MeetingEngine, svc *profilesvc.Service) {
	if engine == nil || svc == nil {
		return
	}
	setter, ok := engine.(meetingProfileSetter)
	if !ok {
		logger.Warn(context.Background(), "[Profile] meeting engine does not implement SetProfileReader; profile unavailable in meetings")
		return
	}
	setter.SetProfileReader(meetingProfileAdapter{inner: svc})
}
