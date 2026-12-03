package container

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 断言：SOP 引擎开关与 asynq worker 开关同口径。
//
// 会议实例与主应用共用同一业务库，SOP 运行租约是库级抢占、不经队列。若会议实例
// （没装任何 CLI）仍启动 SOP 引擎，会抢到运行并把节点判成「未检测到 pi 命令」。
func TestSopEngineFollowsWorkerSwitch(t *testing.T) {
	for _, raw := range []string{"", "true", "maybe", "false", "0", "no", "OFF"} {
		t.Run("WEKNORA_ASYNQ_WORKER="+raw, func(t *testing.T) {
			t.Setenv("WEKNORA_ASYNQ_WORKER", raw)
			require.Equal(t, asynqWorkerEnabled(), sopEngineEnabled(),
				"SOP 引擎必须与队列消费开关保持一致")
		})
	}
}

// 未设置时默认推进 SOP（主应用必须能跑），显式 false 时才停。
func TestSopEngineDefaultsOn(t *testing.T) {
	t.Setenv("WEKNORA_ASYNQ_WORKER", "")
	require.True(t, sopEngineEnabled())
	t.Setenv("WEKNORA_ASYNQ_WORKER", "false")
	require.False(t, sopEngineEnabled())
}
