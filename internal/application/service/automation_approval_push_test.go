package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type fakeAutomationApprovalPusher struct {
	userID string
	text   string
	ref    types.PushRef
}

func (f *fakeAutomationApprovalPusher) PushApprovalToUser(
	_ context.Context, _ uint64, userID, text string, ref types.PushRef,
) error {
	f.userID = userID
	f.text = text
	f.ref = ref
	return nil
}

func TestAutomationAwaitingApprovalPushesIMToOwner(t *testing.T) {
	f := newAutomationFixture(t)
	pusher := &fakeAutomationApprovalPusher{}
	f.svc.WithApprovalPusher(pusher)

	a := &types.Automation{ID: "auto1", TenantID: automationTenant, OwnerUserID: "u-owner", Name: "周报生成"}
	run := &types.AutomationRun{ID: "run1", AutomationID: a.ID, Status: types.AutomationRunAwaitingApproval}
	f.svc.notify(context.Background(), a, run, types.NotificationAutomationAwaitingApproval, "")

	require.Equal(t, "u-owner", pusher.userID)
	require.Contains(t, pusher.text, "周报生成")
	require.Equal(t, types.PushRef{SourceType: "automation_run", SourceID: "run1"}, pusher.ref)
}
