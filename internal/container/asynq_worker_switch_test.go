package container

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 断言：worker 开关默认开启，只有显式 false/0/no/off 才关闭。
//
// 这条约定是「会议实例不与主应用抢 meeting 队列」的唯一依据：若默认变成
// 关闭，主应用将不再消费任何队列；若 false 被当成未知值，会议实例又会
// 重新参与竞争。两种偏差都不会报错，只会在运行期表现为任务不执行或随机失败。
func TestAsynqWorkerEnabled(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "未设置默认开启", raw: "", want: true},
		{name: "true", raw: "true", want: true},
		{name: "1", raw: "1", want: true},
		{name: "false", raw: "false", want: false},
		{name: "0", raw: "0", want: false},
		{name: "no", raw: "no", want: false},
		{name: "off 大写", raw: "OFF", want: false},
		{name: "带空格 false", raw: "  false  ", want: false},
		{name: "无法识别的值仍开启", raw: "maybe", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WEKNORA_ASYNQ_WORKER", tc.raw)
			require.Equal(t, tc.want, asynqWorkerEnabled(), tc.name)
		})
	}
}
