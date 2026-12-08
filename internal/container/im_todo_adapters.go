// IM 待办车道的容器适配器（子项目 B / Task 10）。
//
// 方向刻意是「container → workbench / im」：im 包只用两个未导出的窄接口
// （imTodoIdentifier / imTodoFeedback）描述自己要什么，workbench 包不知道 IM
// 存在。适配器放在容器层，是唯一同时看得见两边的位置。
//
// 为什么不把 *workbench.AIService 直接传给 setter：那样 im 包就得 import
// workbench 的类型；而这里用值类型适配器把丰富签名映射成 IM 需要的
// (created bool) / (applied bool, askClarify string)，语义转换只在这一处。
package container

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/service/workbench"
)

// todoIdentifyAdapter 把 AIService.IdentifyIMTodo 映射成 im 包期待的形状。
//
// candidate != nil → created = true：IM 只关心「这一轮是不是落了候选」，
// 再用它决定是否给用户回一句提示，具体候选内容留在仓储里等前端确认。
type todoIdentifyAdapter struct {
	ai *workbench.AIService
}

// IdentifyIMTodo 实现 im.imTodoIdentifier。
func (a todoIdentifyAdapter) IdentifyIMTodo(
	ctx context.Context, tenantID uint64, ownerID, itemID, agentID, turnText string,
) (bool, error) {
	if a.ai == nil {
		// 未装配（工作台关闭 / 测试环境）：当作没识别到，不制造错误。
		return false, nil
	}
	candidate, err := a.ai.IdentifyIMTodo(ctx, workbench.IdentifyIMTodoRequest{
		TenantID: tenantID,
		OwnerID:  ownerID,
		ItemID:   itemID,
		AgentID:  agentID,
		TurnText: turnText,
	})
	if err != nil {
		return false, err
	}
	return candidate != nil, nil
}

// todoFeedbackAdapter 把 AIService.HandleTodoFeedback 映射成 im 包期待的形状。
type todoFeedbackAdapter struct {
	ai *workbench.AIService
}

// HandleTodoFeedback 实现 im.imTodoFeedback。
func (a todoFeedbackAdapter) HandleTodoFeedback(
	ctx context.Context, tenantID uint64, ownerID, text string,
) (bool, string, error) {
	if a.ai == nil {
		return false, "", nil
	}
	res, err := a.ai.HandleTodoFeedback(ctx, workbench.TodoFeedbackRequest{
		TenantID: tenantID,
		OwnerID:  ownerID,
		Text:     text,
	})
	if err != nil {
		return false, "", err
	}
	return res.Applied, res.AskClarify, nil
}
