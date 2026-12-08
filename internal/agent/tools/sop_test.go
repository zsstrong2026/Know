package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// fakeSOPAssistant is an in-memory SOPAssistant that records the calls the
// tools make, so a test can assert both the forwarded arguments and that a
// rejected call never reached the service at all.
type fakeSOPAssistant struct {
	projects  []SOPProject
	templates []SOPTemplate
	runs      []SOPRunBrief
	view      SOPRunView

	createCalls int
	createArgs  struct {
		TenantID    uint64
		UserID      string
		ProjectID   string
		Title       string
		Description string
		Priority    string
	}
	startCalls int
	startArgs  struct {
		TenantID   uint64
		UserID     string
		TemplateID string
		ItemID     string
	}
	lastTenantID uint64
	startErr     error
}

func (f *fakeSOPAssistant) ListProjects(_ context.Context, tenantID uint64) ([]SOPProject, error) {
	f.lastTenantID = tenantID
	return f.projects, nil
}

func (f *fakeSOPAssistant) ListTemplates(
	_ context.Context, tenantID uint64, projectID string,
) ([]SOPTemplate, error) {
	f.lastTenantID = tenantID
	out := make([]SOPTemplate, 0, len(f.templates))
	for _, tpl := range f.templates {
		if projectID == "" || tpl.ProjectID == projectID {
			out = append(out, tpl)
		}
	}
	return out, nil
}

func (f *fakeSOPAssistant) CreateItem(
	_ context.Context, tenantID uint64, userID, projectID, title, description, priority string,
) (string, string, error) {
	f.createCalls++
	f.lastTenantID = tenantID
	f.createArgs.TenantID = tenantID
	f.createArgs.UserID = userID
	f.createArgs.ProjectID = projectID
	f.createArgs.Title = title
	f.createArgs.Description = description
	f.createArgs.Priority = priority
	return "item-1", "TP-1", nil
}

func (f *fakeSOPAssistant) StartRun(
	_ context.Context, tenantID uint64, userID, templateID, itemID string,
) (string, string, error) {
	f.startCalls++
	f.lastTenantID = tenantID
	f.startArgs.TenantID = tenantID
	f.startArgs.UserID = userID
	f.startArgs.TemplateID = templateID
	f.startArgs.ItemID = itemID
	if f.startErr != nil {
		return "", "", f.startErr
	}
	return "run-1", "queued", nil
}

func (f *fakeSOPAssistant) GetRun(_ context.Context, tenantID uint64, _ string) (SOPRunView, error) {
	f.lastTenantID = tenantID
	return f.view, nil
}

func (f *fakeSOPAssistant) ListRuns(
	_ context.Context, tenantID uint64, _, _, _ string, _ int,
) ([]SOPRunBrief, error) {
	f.lastTenantID = tenantID
	return f.runs, nil
}

// sopCallerContext builds a request carrying a real, signed-in caller.
func sopCallerContext(tenantID uint64, userID string) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: types.TenantRoleContributor,
	})
}

// sopToolByName returns the tool with that name from the group.
func sopToolByName(t *testing.T, group []types.Tool, name string) types.Tool {
	t.Helper()
	for _, tool := range group {
		if tool.Name() == name {
			return tool
		}
	}
	t.Fatalf("tool %q is not in the SOP group", name)
	return nil
}

func TestSOPListProjectsReturnsProjects(t *testing.T) {
	fake := &fakeSOPAssistant{projects: []SOPProject{{ID: "p1", Name: "Payments", Code: "PAY"}}}
	tool := sopToolByName(t, NewSOPTools(fake), ToolSOPListProjects)

	res, err := tool.Execute(sopCallerContext(7, "u1"), json.RawMessage(`{}`))

	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, uint64(7), fake.lastTenantID, "the tenant comes from the caller, not the args")

	var out struct {
		Projects []SOPProject `json:"projects"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Output), &out))
	require.Equal(t, fake.projects, out.Projects)
}

func TestSOPCreateItemForwardsProjectAndTitle(t *testing.T) {
	fake := &fakeSOPAssistant{}
	tool := sopToolByName(t, NewSOPTools(fake), ToolSOPCreateItem)

	args, err := json.Marshal(map[string]string{
		"project_id": "p1", "title": " 评审 ", "description": "评审需求", "priority": "P1",
	})
	require.NoError(t, err)

	res, err := tool.Execute(sopCallerContext(7, "u1"), args)

	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, 1, fake.createCalls)
	require.Equal(t, uint64(7), fake.createArgs.TenantID)
	require.Equal(t, "u1", fake.createArgs.UserID)
	require.Equal(t, "p1", fake.createArgs.ProjectID)
	require.Equal(t, "评审", fake.createArgs.Title, "title is trimmed")
	require.Equal(t, "评审需求", fake.createArgs.Description)
	require.Equal(t, "P1", fake.createArgs.Priority)

	var out struct {
		ItemID string `json:"item_id"`
		No     string `json:"no"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Output), &out))
	require.Equal(t, "item-1", out.ItemID)
	require.Equal(t, "TP-1", out.No)
}

func TestSOPStartRunRequiresConfirmation(t *testing.T) {
	fake := &fakeSOPAssistant{}
	tool := sopToolByName(t, NewSOPTools(fake), ToolSOPStartRun)

	res, err := tool.Execute(sopCallerContext(7, "u1"),
		json.RawMessage(`{"template_id":"tpl-1","item_id":"item-1"}`))

	require.NoError(t, err)
	require.False(t, res.Success)
	require.Contains(t, res.Error, "confirm")
	require.Zero(t, fake.startCalls, "an unconfirmed call must never reach the service")
}

func TestSOPStartRunWithConfirmationStartsRun(t *testing.T) {
	fake := &fakeSOPAssistant{}
	tool := sopToolByName(t, NewSOPTools(fake), ToolSOPStartRun)

	res, err := tool.Execute(sopCallerContext(7, "u1"),
		json.RawMessage(`{"template_id":"tpl-1","item_id":"item-1","confirmed":true}`))

	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, 1, fake.startCalls)
	require.Equal(t, "tpl-1", fake.startArgs.TemplateID)
	require.Equal(t, "item-1", fake.startArgs.ItemID)
	require.Equal(t, "u1", fake.startArgs.UserID)

	var out struct {
		RunID  string `json:"run_id"`
		Status string `json:"status"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Output), &out))
	require.Equal(t, "run-1", out.RunID)
	require.Equal(t, "queued", out.Status)
}

func TestSOPToolsWithoutAssistantFailGracefully(t *testing.T) {
	// A group built without an adapter must answer with a readable failure, not panic.
	for _, tool := range NewSOPTools(nil) {
		res, err := tool.Execute(sopCallerContext(7, "u1"),
			json.RawMessage(`{"project_id":"p1","title":"t","template_id":"tpl-1","run_id":"r1",
				"confirmed":true}`))
		require.NoErrorf(t, err, "%s", tool.Name())
		require.Falsef(t, res.Success, "%s must fail without an assistant", tool.Name())
		require.Equalf(t, "SOP assistant is not available", res.Error, "%s error message", tool.Name())
	}
}

func TestSOPToolsRejectMissingCaller(t *testing.T) {
	// No caller at all, and a synthetic principal: neither may reach the service.
	contexts := map[string]context.Context{
		"no caller":  context.Background(),
		"synthetic":  types.WithCaller(context.Background(), types.Caller{TenantID: 7, UserID: "system-7"}),
		"no user id": types.WithCaller(context.Background(), types.Caller{TenantID: 7}),
	}
	for name, ctx := range contexts {
		fake := &fakeSOPAssistant{}
		group := NewSOPTools(fake)
		for _, tool := range group {
			args := json.RawMessage(`{"project_id":"p1","title":"t","template_id":"tpl-1","run_id":"r1",
				"confirmed":true}`)
			res, err := tool.Execute(ctx, args)
			require.NoErrorf(t, err, "%s/%s", name, tool.Name())
			require.Falsef(t, res.Success, "%s/%s must fail without a signed-in user",
				name, tool.Name())
			require.Equalf(t, "this action requires a signed-in user", res.Error,
				"%s/%s error message", name, tool.Name())
		}
		require.Zero(t, fake.createCalls, "%s: no item may be created", name)
		require.Zero(t, fake.startCalls, "%s: no run may be started", name)
	}
}

func TestSOPStartRunDedupesRepeatedConfirm(t *testing.T) {
	fake := &fakeSOPAssistant{}
	tool := sopToolByName(t, NewSOPTools(fake), ToolSOPStartRun)
	ctx := sopCallerContext(9001, "u1")
	args := json.RawMessage(`{"template_id":"tpl-dedupe","item_id":"item-dedupe","confirmed":true}`)

	first, err := tool.Execute(ctx, args)
	require.NoError(t, err)
	require.True(t, first.Success)
	require.Equal(t, 1, fake.startCalls)

	second, err := tool.Execute(ctx, args)
	require.NoError(t, err)
	require.False(t, second.Success, "a repeat within the window must be rejected")
	require.Contains(t, second.Error, "刚刚已经提交")
	require.Equal(t, 1, fake.startCalls, "dedupe must not reach the service again")
}

func TestSOPStartRunDedupeScopedByTemplate(t *testing.T) {
	fake := &fakeSOPAssistant{}
	tool := sopToolByName(t, NewSOPTools(fake), ToolSOPStartRun)
	ctx := sopCallerContext(9002, "u1")

	first, _ := tool.Execute(ctx, json.RawMessage(`{"template_id":"tpl-a","item_id":"item-x","confirmed":true}`))
	require.True(t, first.Success)
	// A different template for the same item is a genuinely new request.
	other, _ := tool.Execute(ctx, json.RawMessage(`{"template_id":"tpl-b","item_id":"item-x","confirmed":true}`))
	require.True(t, other.Success)
	require.Equal(t, 2, fake.startCalls)
}

func TestSOPStartRunReleasesDedupeOnFailure(t *testing.T) {
	// When the underlying start fails, the dedupe key is released so the user can retry.
	fake := &fakeSOPAssistant{startErr: errors.New("boom")}
	tool := sopToolByName(t, NewSOPTools(fake), ToolSOPStartRun)
	ctx := sopCallerContext(9003, "u1")
	args := json.RawMessage(`{"template_id":"tpl-fail","item_id":"item-fail","confirmed":true}`)

	first, _ := tool.Execute(ctx, args)
	require.False(t, first.Success)

	// Retry succeeds once the fake is cleared — the key must not be stuck.
	fake.startErr = nil
	second, _ := tool.Execute(ctx, args)
	require.True(t, second.Success)
}
