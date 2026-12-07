package workbench

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// feedbackOpenRow 是一条未完成镜像，供反馈车道定位。
func feedbackOpenRow(rowID, title string) *types.WorkbenchTodoMirror {
	return &types.WorkbenchTodoMirror{
		ID:       "mirror-" + rowID,
		TenantID: 7,
		OwnerID:  "user-1",
		ItemID:   "item-1",
		RowID:    rowID,
		Title:    title,
		Status:   "todo",
		DueDate:  "2026-12-10",
		RemindAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC),
	}
}

// feedbackService 让模型固定回一段文本，并接上带未完成镜像的假仓储。
func feedbackService(content string, open ...*types.WorkbenchTodoMirror) (*AIService, *fakeTodoRepo) {
	repo := &fakeTodoRepo{open: open}
	svc := todoServiceWithModel(content).WithTodoRepo(repo)
	return svc, repo
}

func feedbackRequest() TodoFeedbackRequest {
	return TodoFeedbackRequest{TenantID: 7, OwnerID: "user-1", Text: "交报表了"}
}

// 「交了」→ 匹配镜像 → 生成 set_cell(status=done) + 镜像状态改 done（停发提醒）。
func TestTodoFeedbackDone(t *testing.T) {
	svc, repo := feedbackService(
		`{"match_row_id":"row-1","action":"done","new_date":"","ambiguous":false}`,
		feedbackOpenRow("row-1", "交报表"),
	)

	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.Equal(t, "交报表", result.MatchedTitle)
	assert.Empty(t, result.AskClarify)

	require.Len(t, repo.updates, 1, "必须落一条待应用变更")
	update := repo.updates[0]
	assert.Equal(t, types.WorkbenchTodoPending, update.Status)
	assert.Equal(t, uint64(7), update.TenantID)
	assert.Equal(t, "user-1", update.OwnerID)
	assert.Equal(t, "item-1", update.ItemID)
	assert.Equal(t, "row-1", update.RowID)

	var patch types.WorkbenchAIDatabasePatch
	require.NoError(t, json.Unmarshal(update.PatchJSON, &patch))
	require.Len(t, patch.Ops, 1)
	assert.Equal(t, types.WorkbenchAIDatabaseOpSetCell, patch.Ops[0].Op)
	assert.Equal(t, "row-1", patch.Ops[0].RowID)
	assert.Equal(t, "wb-col-status", patch.Ops[0].ColumnID)
	assert.Equal(t, "done", patch.Ops[0].Value)
	assert.NoError(t, patch.Validate(), "服务端产出的补丁自身必须通过校验")

	assert.Equal(t, []string{"done"}, repo.statusCalls, "镜像状态要改成 done 以停发提醒")
}

// 「推迟到下周」→ 同一行改成只改日期，镜像状态保持不变。
func TestTodoFeedbackReschedule(t *testing.T) {
	svc, repo := feedbackService(
		`{"match_row_id":"row-2","action":"reschedule","new_date":"2026-12-18","ambiguous":false}`,
		feedbackOpenRow("row-1", "交报表"),
		feedbackOpenRow("row-2", "写周报"),
	)

	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.Equal(t, "写周报", result.MatchedTitle)

	require.Len(t, repo.updates, 1)
	assert.Equal(t, "row-2", repo.updates[0].RowID)

	var patch types.WorkbenchAIDatabasePatch
	require.NoError(t, json.Unmarshal(repo.updates[0].PatchJSON, &patch))
	require.Len(t, patch.Ops, 1)
	assert.Equal(t, "wb-col-date", patch.Ops[0].ColumnID)
	assert.Equal(t, "2026-12-18", patch.Ops[0].Value)

	assert.Empty(t, repo.statusCalls, "只改日期时不动镜像状态")
}

// 「不做了」→ 取消：set_cell(status=cancelled) + 镜像状态改 cancelled。
func TestTodoFeedbackCancel(t *testing.T) {
	svc, repo := feedbackService(
		`{"match_row_id":"row-1","action":"cancel","new_date":"","ambiguous":false}`,
		feedbackOpenRow("row-1", "交报表"),
	)

	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.True(t, result.Applied)

	var patch types.WorkbenchAIDatabasePatch
	require.NoError(t, json.Unmarshal(repo.updates[0].PatchJSON, &patch))
	require.Len(t, patch.Ops, 1)
	assert.Equal(t, "wb-col-status", patch.Ops[0].ColumnID)
	assert.Equal(t, "cancelled", patch.Ops[0].Value)
	assert.Equal(t, []string{"cancelled"}, repo.statusCalls)
}

// 模型说歧义：只反问，不落变更、不改状态。
func TestTodoFeedbackAmbiguous(t *testing.T) {
	svc, repo := feedbackService(
		`{"match_row_id":"","action":"done","new_date":"","ambiguous":true}`,
		feedbackOpenRow("row-1", "交报表"),
		feedbackOpenRow("row-2", "交周报"),
	)

	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.False(t, result.Applied)
	assert.NotEmpty(t, result.AskClarify)
	assert.Empty(t, repo.updates, "歧义时不得生成变更")
	assert.Empty(t, repo.statusCalls, "歧义时不得改镜像状态")
}

// 模型给了一个不在候选里的 row_id：按歧义处理，不越权写别的行。
func TestTodoFeedbackUnknownRow(t *testing.T) {
	svc, repo := feedbackService(
		`{"match_row_id":"row-404","action":"done","new_date":"","ambiguous":false}`,
		feedbackOpenRow("row-1", "交报表"),
	)

	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.False(t, result.Applied)
	assert.NotEmpty(t, result.AskClarify)
	assert.Empty(t, repo.updates)
}

// 跟待办无关的一句话：不反问、不写库（触发钩子每轮都跑，反问会变噪音）。
func TestTodoFeedbackUnrelated(t *testing.T) {
	svc, repo := feedbackService(
		`{"match_row_id":"","action":"","new_date":"","ambiguous":false}`,
		feedbackOpenRow("row-1", "交报表"),
	)

	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.False(t, result.Applied)
	assert.Empty(t, result.AskClarify, "与待办无关的话不该反问")
	assert.Empty(t, repo.updates)
}

// 模型输出不可解析：静默降级，既不报错也不写库。
func TestTodoFeedbackUnparsable(t *testing.T) {
	svc, repo := feedbackService("看起来你已经交了。", feedbackOpenRow("row-1", "交报表"))

	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.False(t, result.Applied)
	assert.Empty(t, repo.updates)
}

// 没有未完成镜像 / 未装配仓储 / 正文为空：什么都不做，也不调模型。
func TestTodoFeedbackNoOpenRows(t *testing.T) {
	svc, repo := feedbackService(`{"match_row_id":"row-1","action":"done"}`)
	result, err := svc.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.False(t, result.Applied)
	assert.Empty(t, result.AskClarify, "没有待办可反馈时不该反问")
	assert.Empty(t, repo.updates)

	// 未注入仓储：功能未启用。
	bare := todoServiceWithModel(`{"match_row_id":"row-1","action":"done"}`)
	result, err = bare.HandleTodoFeedback(inlineCtx(), feedbackRequest())
	require.NoError(t, err)
	assert.False(t, result.Applied)

	// 正文全是空白：没什么可解析的。
	svc, repo = feedbackService(
		`{"match_row_id":"row-1","action":"done"}`, feedbackOpenRow("row-1", "交报表"),
	)
	req := feedbackRequest()
	req.Text = "  \t "
	result, err = svc.HandleTodoFeedback(inlineCtx(), req)
	require.NoError(t, err)
	assert.False(t, result.Applied)
	assert.Empty(t, repo.updates)
}
