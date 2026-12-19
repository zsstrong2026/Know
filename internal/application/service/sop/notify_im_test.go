package sop

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// fakePusher 记录每次推送，可配置返回错误以验证「失败不外抛」。
type fakePusher struct {
	calls [][3]string // platform, imUserID, text
	kinds []string    // progress / approval
	err   error
}

func (f *fakePusher) PushProgress(_ context.Context, _ uint64, platform, imUserID, text string) error {
	f.kinds = append(f.kinds, "progress")
	f.calls = append(f.calls, [3]string{platform, imUserID, text})
	return f.err
}

func (f *fakePusher) PushApproval(_ context.Context, _ uint64, platform, imUserID, text string) error {
	f.kinds = append(f.kinds, "approval")
	f.calls = append(f.calls, [3]string{platform, imUserID, text})
	return f.err
}

func (f *fakePusher) PushProgressWithRef(_ context.Context, _ uint64, platform, imUserID, text string, _ types.PushRef) error {
	f.kinds = append(f.kinds, "progress")
	f.calls = append(f.calls, [3]string{platform, imUserID, text})
	return f.err
}

func (f *fakePusher) PushApprovalWithRef(_ context.Context, _ uint64, platform, imUserID, text string, _ types.PushRef) error {
	f.kinds = append(f.kinds, "approval")
	f.calls = append(f.calls, [3]string{platform, imUserID, text})
	return f.err
}

// fakeBindingRepo 只实现 FindActiveBindingByUser，其余方法用嵌入接口兜住（调用即 panic）。
type fakeBindingRepo struct {
	interfaces.IMBindingRepository
	binding *types.IMUserBinding
	err     error
	asked   int
}

func (f *fakeBindingRepo) FindActiveBindingByUser(_ context.Context, _ uint64, _ string) (*types.IMUserBinding, error) {
	f.asked++
	return f.binding, f.err
}

func boundRepo(platform, imUserID string) *fakeBindingRepo {
	return &fakeBindingRepo{binding: &types.IMUserBinding{Platform: platform, IMUserID: imUserID}}
}

func TestNotifyIMFinishedPushesToBoundCreator(t *testing.T) {
	pusher := &fakePusher{}
	repo := boundRepo("wecom", "zhangsan")

	NotifyIM(context.Background(), pusher, repo, NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_run_finished",
		Title: "周报汇总", RefID: "run-1",
	})

	require.Len(t, pusher.calls, 1)
	require.Equal(t, "wecom", pusher.calls[0][0])
	require.Equal(t, "zhangsan", pusher.calls[0][1])
	require.Contains(t, pusher.calls[0][2], "周报汇总")
}

func TestNotifyIMSkipsWhenUnbound(t *testing.T) {
	pusher := &fakePusher{}
	repo := &fakeBindingRepo{binding: nil}

	NotifyIM(context.Background(), pusher, repo, NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_run_finished",
		Title: "周报汇总", RefID: "run-1",
	})

	require.Empty(t, pusher.calls)
}

func TestNotifyIMFailedIncludesBody(t *testing.T) {
	pusher := &fakePusher{}

	NotifyIM(context.Background(), pusher, boundRepo("wecom", "zhangsan"), NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_run_failed",
		Title: "周报汇总", Body: "节点 draft 超时", RefID: "run-1",
	})

	require.Len(t, pusher.calls, 1)
	require.Contains(t, pusher.calls[0][2], "节点 draft 超时")
}

// 待审批事件走审批通道（可穿透夜间免打扰），终态走进展通道。
func TestNotifyIMApprovalUsesApprovalChannel(t *testing.T) {
	pusher := &fakePusher{}

	NotifyIM(context.Background(), pusher, boundRepo("wecom", "zhangsan"), NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_approval",
		Title: "发布审批", RefID: "run-1",
	})

	require.Equal(t, []string{"approval"}, pusher.kinds)
}

func TestNotifyIMApprovalIncludesWebLink(t *testing.T) {
	t.Setenv("APP_EXTERNAL_URL", "https://weknora.example.com/")
	pusher := &fakePusher{}

	NotifyIM(context.Background(), pusher, boundRepo("wecom", "zhangsan"), NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_approval",
		Title: "发布评审", RefID: "run-9",
	})

	require.Len(t, pusher.calls, 1)
	require.Contains(t, pusher.calls[0][2], "https://weknora.example.com/platform/sop/runs/run-9")
}

// 超时升级通知同样走审批通道并生成升级文案（不再被未知 kind 静默丢弃）。
func TestNotifyIMApprovalEscalationUsesApprovalChannel(t *testing.T) {
	pusher := &fakePusher{}

	NotifyIM(context.Background(), pusher, boundRepo("wechat", "wx-1"), NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_approval_escalation",
		Title: "发布评审", RefID: "run-9",
	})

	require.Equal(t, []string{"approval"}, pusher.kinds)
	require.Contains(t, pusher.calls[0][2], "审批已升级")
	require.Contains(t, pusher.calls[0][2], "发布评审")
}

func TestNotifyIMApprovalWithoutExternalURLKeepsText(t *testing.T) {
	t.Setenv("APP_EXTERNAL_URL", "")
	pusher := &fakePusher{}

	NotifyIM(context.Background(), pusher, boundRepo("wecom", "zhangsan"), NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_approval",
		Title: "发布评审", RefID: "run-9",
	})

	require.Len(t, pusher.calls, 1)
	require.Contains(t, pusher.calls[0][2], "发布评审")
	require.NotContains(t, pusher.calls[0][2], "/platform/sop/runs/")
}

func TestNotifyIMPusherErrorIsSwallowed(t *testing.T) {
	pusher := &fakePusher{err: errors.New("im push: bot token expired")}

	// 不 panic、不重试、不追加第二次推送。
	NotifyIM(context.Background(), pusher, boundRepo("wecom", "zhangsan"), NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_run_finished",
		Title: "周报汇总", RefID: "run-1",
	})

	require.Len(t, pusher.calls, 1)
}

func TestNotifyIMSkipsUnknownKind(t *testing.T) {
	pusher := &fakePusher{}
	repo := boundRepo("wecom", "zhangsan")

	NotifyIM(context.Background(), pusher, repo, NotifyInput{
		TenantID: 1, CreatorID: "user-1", Kind: "sop_node_started",
		Title: "节点开始", RefID: "run-1",
	})

	require.Empty(t, pusher.calls)
	require.Zero(t, repo.asked, "未知事件不该查绑定表")
}
