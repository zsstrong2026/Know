package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
)

// fakeSOPAssistant satisfies tools.SOPAssistant without a SOP service. The
// gate under test is registration, not behaviour, so every method returns an
// empty answer and only the interface surface matters.
type fakeSOPAssistant struct{}

// svcWithSOP builds an agentService with the SOP assistant installed via the
// niladic SetSOPAssistant setter.
func svcWithSOP(svc *agentService, a tools.SOPAssistant) *agentService {
	svc.SetSOPAssistant(a)
	return svc
}

func (fakeSOPAssistant) ListProjects(context.Context, uint64) ([]tools.SOPProject, error) {
	return nil, nil
}

func (fakeSOPAssistant) ListTemplates(context.Context, uint64, string) ([]tools.SOPTemplate, error) {
	return nil, nil
}

func (fakeSOPAssistant) CreateItem(
	context.Context, uint64, string, string, string, string, string,
) (string, string, error) {
	return "", "", nil
}

func (fakeSOPAssistant) StartRun(context.Context, uint64, string, string, string) (string, string, error) {
	return "", "", nil
}

func (fakeSOPAssistant) GetRun(context.Context, uint64, string) (tools.SOPRunView, error) {
	return tools.SOPRunView{}, nil
}

func (fakeSOPAssistant) ListRuns(
	context.Context, uint64, string, string, string, int,
) ([]tools.SOPRunBrief, error) {
	return nil, nil
}

// boundIMCtx is a real signed-in account acting through the IM pipeline.
func boundIMCtx() context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "u1", Role: types.TenantRoleAdmin,
	})
	return types.WithAuditAgentAction(ctx, types.AuditAgentAction{
		SessionID: "s1", ActingVia: "im:ch1",
	})
}

func TestRegisterSOPToolsForBoundIMRegistersGroup(t *testing.T) {
	svc := svcWithSOP(&agentService{}, fakeSOPAssistant{})
	registry := tools.NewToolRegistry()

	svc.registerSOPToolsForBoundIM(boundIMCtx(), registry, &types.AgentConfig{})

	names := registry.ListTools()
	for _, toolName := range []string{
		tools.ToolSOPListProjects,
		tools.ToolSOPListTemplates,
		tools.ToolSOPCreateItem,
		tools.ToolSOPStartRun,
		tools.ToolSOPGetRun,
		tools.ToolSOPListRuns,
	} {
		require.Contains(t, names, toolName)
	}
	_, err := registry.GetTool(tools.ToolSOPCreateItem)
	require.NoError(t, err)
}

// A Web console run acting in person keeps today's surface: SOP is reached
// through the UI, not through agent tools.
func TestRegisterSOPToolsSkippedWithoutActingVia(t *testing.T) {
	svc := svcWithSOP(&agentService{}, fakeSOPAssistant{})
	registry := tools.NewToolRegistry()
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "u1"})

	svc.registerSOPToolsForBoundIM(ctx, registry, &types.AgentConfig{})

	require.Empty(t, registry.ListTools())
	_, err := registry.GetTool(tools.ToolSOPCreateItem)
	require.Error(t, err, "SOP tools are offerable only to bound IM sessions")
}

// Another actor (automation, API key, embed) and the synthetic system user are
// not bound IM users either.
func TestRegisterSOPToolsSkippedForOtherActors(t *testing.T) {
	cases := map[string]context.Context{
		"automation": types.WithAuditAgentAction(
			types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "u1"}),
			types.AuditAgentAction{ActingVia: "automation:a1"},
		),
		"im prefix but synthetic user": types.WithAuditAgentAction(
			types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "system-7"}),
			types.AuditAgentAction{ActingVia: "im:ch1"},
		),
		"im prefix but no tenant": types.WithAuditAgentAction(
			types.WithCaller(context.Background(), types.Caller{UserID: "u1"}),
			types.AuditAgentAction{ActingVia: "im:ch1"},
		),
		"im prefix but no user": types.WithAuditAgentAction(
			types.WithCaller(context.Background(), types.Caller{TenantID: 1}),
			types.AuditAgentAction{ActingVia: "im:ch1"},
		),
	}
	for name, ctx := range cases {
		t.Run(name, func(t *testing.T) {
			svc := svcWithSOP(&agentService{}, fakeSOPAssistant{})
			registry := tools.NewToolRegistry()

			svc.registerSOPToolsForBoundIM(ctx, registry, &types.AgentConfig{})

			require.Empty(t, registry.ListTools())
		})
	}
}

// Without a wired adapter the group is withheld instead of advertising six
// tools that can only answer "SOP assistant is not available".
func TestRegisterSOPToolsSkippedWithoutAssistant(t *testing.T) {
	svc := &agentService{}
	registry := tools.NewToolRegistry()

	require.NotPanics(t, func() {
		svc.registerSOPToolsForBoundIM(boundIMCtx(), registry, &types.AgentConfig{})
	})
	require.Empty(t, registry.ListTools())
}

func TestRegisterSOPToolsSkippedWithoutConfig(t *testing.T) {
	svc := svcWithSOP(&agentService{}, fakeSOPAssistant{})
	registry := tools.NewToolRegistry()

	svc.registerSOPToolsForBoundIM(boundIMCtx(), registry, nil)

	require.Empty(t, registry.ListTools())
}
