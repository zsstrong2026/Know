package service

import (
	"sync"

	"github.com/Tencent/WeKnora/internal/types"
)

// meetingUnseenHint 增量上下文的补充说明：告诉模型更早的内容已读过，
// 避免它因为「讨论记录变短」而误以为上下文缺失、重复铺垫背景。
const meetingUnseenHint = "\n【阅读进度】更早的讨论内容你已读过，无需复述；请只基于上面的新增发言继续。"

// sliceUnseenMessages 按已读水位切出智能体尚未读过的会议消息（纯函数，便于单测覆盖）。
//
// 参数 all 为按时间升序（旧→新）的当前窗口消息；lastSeenID 为该智能体上次已读到的最后一条消息 ID。
//   - lastSeenID 为空（首次阅读）：返回全量；
//   - 水位已不在窗口内（例如被 contextMax 截断）：返回全量，等价于重新读一遍，只会多读不会漏读；
//   - 命中水位：只返回其后的消息。
//
// 返回值：未读消息、新水位（未读切片的最后一条消息 ID）、是否发生裁剪（用于追加提示）。
func sliceUnseenMessages(all []*types.MeetingMessage, lastSeenID string) ([]*types.MeetingMessage, string, bool) {
	if len(all) == 0 {
		return nil, lastSeenID, false
	}
	latest := all[len(all)-1].ID
	if lastSeenID == "" {
		return all, latest, false
	}
	idx := -1
	for i, m := range all {
		if m.ID == lastSeenID {
			idx = i // 取最后一次出现，避免重复 ID 时切到错误位置
		}
	}
	if idx < 0 {
		return all, latest, false
	}
	unseen := all[idx+1:]
	if len(unseen) == 0 {
		return nil, lastSeenID, true // 没有新消息：确认已全部读过
	}
	return unseen, unseen[len(unseen)-1].ID, true
}

// seenWatermarkKey 已读水位的维度键。
// 议题作为键的一部分：议题切换后自动从「全量阅读」重新开始，无需显式重置。
type seenWatermarkKey struct {
	roomID       string
	agentID      string
	agendaItemID string
}

// meetingReadWatermarkLimit 水位表上限：超限直接整体清空。
// 水位只影响「少读多少」，丢失只会退化为重新读全量，不影响正确性。
const meetingReadWatermarkLimit = 4096

// meetingReadWatermarks 进程内已读水位表。
// 引擎已假设单副本运行（轮次锁与广播器均为进程内），因此无需持久化。
type meetingReadWatermarks struct {
	mu    sync.Mutex
	marks map[seenWatermarkKey]string
}

func (w *meetingReadWatermarks) get(k seenWatermarkKey) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.marks[k]
}

func (w *meetingReadWatermarks) set(k seenWatermarkKey, msgID string) {
	if msgID == "" {
		return // 无法定位的消息（如测试夹具）不推进水位
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.marks) >= meetingReadWatermarkLimit {
		w.marks = make(map[seenWatermarkKey]string)
	}
	if w.marks == nil {
		w.marks = make(map[seenWatermarkKey]string)
	}
	w.marks[k] = msgID
}

// sliceContext 按 (房间, 智能体, 议题) 的已读水位切出未读消息。
// 只读取水位、不提交：必须等该次发言真正成功后，才由 executeAgentTurn 提交新水位，
// 避免「生成失败但水位已前移」导致下轮丢失上下文。
func (e *meetingEngine) sliceContext(
	roomID, agentID, agendaItemID string, msgs []*types.MeetingMessage,
) ([]*types.MeetingMessage, string, bool) {
	return sliceUnseenMessages(msgs, e.readMarks.get(seenWatermarkKey{roomID, agentID, agendaItemID}))
}
