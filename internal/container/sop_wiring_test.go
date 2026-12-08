package container

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	sop "github.com/Tencent/WeKnora/internal/application/service/sop"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// recordingAgentService 只记录 SetSOPAssistant 的入参；其余方法由内嵌的
// 接口提供（不会被调用，草稿期也不需要它们的行为）。
type recordingAgentService struct {
	interfaces.AgentService
	calls int
	got   tools.SOPAssistant
}

// SetSOPAssistant 实现 agentService 上那个可被断言的 setter 形状。
func (r *recordingAgentService) SetSOPAssistant(a tools.SOPAssistant) {
	r.calls++
	r.got = a
}

// TestWireSOPToolsToAgentsSetsAssistant 钉住容器的接线动作本身：Invoke 拿到的是
// interfaces.AgentService（该接口不含 setter），所以装配只能靠类型断言。断言写错
// （签名漂移、setter 又变回可链式返回）在生产里表现为「绑定用户没有 SOP 工具」，
// 却不会有任何编译错误——这里把那条静默路径变成红灯。
func TestWireSOPToolsToAgentsSetsAssistant(t *testing.T) {
	agents := &recordingAgentService{}
	assistant := &sop.Assistant{} // 依赖全 nil：本测试只关心注入的是适配器本身。

	wireSOPToolsToAgents(agents, assistant)

	if agents.calls != 1 {
		t.Fatalf("SetSOPAssistant called %d times, want exactly 1", agents.calls)
	}
	if agents.got == nil {
		t.Fatal("SetSOPAssistant received a nil SOPAssistant; bound IM runs would get no SOP tools")
	}
	if _, ok := agents.got.(sopToolsAdapter); !ok {
		t.Fatalf("SetSOPAssistant received %T, want container.sopToolsAdapter", agents.got)
	}
}

// TestWireSOPToolsToAgentsNilAssistantIsNoop 保证装配缺 Assistant 时不动智能体：
// 留着 nil setter 会让工具组整体被 withhold（正确），而起 panic 会打崩启动。
func TestWireSOPToolsToAgentsNilAssistantIsNoop(t *testing.T) {
	agents := &recordingAgentService{}

	wireSOPToolsToAgents(agents, nil)

	if agents.calls != 0 {
		t.Fatalf("SetSOPAssistant called %d times for a nil assistant, want 0", agents.calls)
	}
}

// TestSOPToolsAdapterSatisfiesToolContract 是编译期断言之外的运行时复核：
// 适配器没有内层（装配漏了 Assistant）时失败是 error 而不是 panic——工具组
// 的「可用性」由 agent_service 的 nil 判定把关，适配器自身也要能安全降级。
func TestSOPToolsAdapterSatisfiesToolContract(t *testing.T) {
	var a tools.SOPAssistant = sopToolsAdapter{}
	if a == nil {
		t.Fatal("adapter resolved to a nil tools.SOPAssistant")
	}
	if _, _, err := a.CreateItem(t.Context(), 1, "u", "p", "t", "", ""); err == nil {
		t.Fatal("CreateItem without an inner assistant returned no error; want a readable failure")
	}
	if _, _, err := a.StartRun(t.Context(), 1, "u", "tpl", ""); err == nil {
		t.Fatal("StartRun without an inner assistant returned no error; want a readable failure")
	}
	if _, err := a.GetRun(t.Context(), 1, "run"); err == nil {
		t.Fatal("GetRun without an inner assistant returned no error; want a readable failure")
	}
}
