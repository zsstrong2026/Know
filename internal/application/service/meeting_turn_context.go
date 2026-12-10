package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// meetingTurnContext 首轮盲投（OpeningRoundBlind）的共享上下文快照。
//
// 在子轮开始前一次性读取，本子轮所有发言者共用同一份内容，后发言者看不到同轮先发言者的观点，
// 从结构上保证首轮是各智能体的独立判断，而不是对首位发言者的附和。
// 议程开启时锁定当前议题与议题记录；未开启时锁定全房间最近消息。
type meetingTurnContext struct {
	// recent 非议程模式：快照时刻的最近消息
	recent []*types.MeetingMessage
	// agendaOn 是否按议题组织上下文
	agendaOn bool
	// agendaItem 快照时刻的活跃议题（nil 表示全部议题已覆盖）
	agendaItem *types.MeetingAgendaItem
	// agendaItems 全部议题，用于生成议程进度摘要
	agendaItems []*types.MeetingAgendaItem
	// itemMsgs 活跃议题下已有发言
	itemMsgs []*types.MeetingMessage
}

// captureTurnContext 在子轮开始前定格上下文（读取失败时降级为空上下文，绝不阻断讨论）。
func (e *meetingEngine) captureTurnContext(ctx context.Context, room *types.MeetingRoom) *meetingTurnContext {
	tc := &meetingTurnContext{}
	if !room.AgendaEnabled || e.agendaRepo == nil {
		msgs, err := e.messageRepo.ListRecent(ctx, room.ID, e.contextMax)
		if err != nil {
			logger.Warnf(ctx, "meeting blind context load failed, room=%s err=%v", room.ID, err)
			msgs = nil
		}
		tc.recent = msgs
		return tc
	}
	tc.agendaOn = true
	tc.agendaItems, tc.agendaItem = e.ensureActiveAgenda(ctx, room)
	if tc.agendaItem == nil {
		return tc
	}
	itemMsgs, err := e.messageRepo.ListByAgendaItem(ctx, room.ID, tc.agendaItem.ID, meetingAgendaContextMax)
	if err != nil {
		logger.Warnf(ctx, "meeting blind agenda context load failed, room=%s item=%s err=%v",
			room.ID, tc.agendaItem.ID, err)
		itemMsgs = nil
	}
	tc.itemMsgs = itemMsgs
	return tc
}

// buildSnapshotTurnQuery 用快照组装发言 query：结构与实时路径一致，只是上下文来自定格内容。
// 上下文同样按该智能体的已读水位裁剪（增量上下文），盲投时各发言者各自切分、互不影响。
func (e *meetingEngine) buildSnapshotTurnQuery(
	room *types.MeetingRoom, replyTo *types.MeetingMessage, agentID string,
	participants []*types.MeetingParticipant, kbIDs []string, userName, attachmentCtx string,
	tc *meetingTurnContext,
) builtTurnQuery {
	if !tc.agendaOn {
		unseen, watermark, trimmed := e.sliceContext(room.ID, agentID, "", tc.recent)
		return builtTurnQuery{
			query:     attachmentCtx + buildMeetingQuery(room, replyTo.Content, unseen, participants, userName),
			kbIDs:     kbIDs,
			watermark: watermark,
			trimmed:   trimmed,
		}
	}
	if tc.agendaItem == nil {
		// 议题已全部覆盖：仍按会议主题作答，不再注入子议题上下文
		return builtTurnQuery{
			query: attachmentCtx + buildMeetingQuery(room, replyTo.Content, nil, participants, userName),
			kbIDs: kbIDs,
		}
	}
	// 议题级知识库优先，与实时路径保持同一规则
	if len(tc.agendaItem.KnowledgeBaseIDs) > 0 {
		kbIDs = mergeUnique(kbIDs, tc.agendaItem.KnowledgeBaseIDs)
	}
	unseen, watermark, trimmed := e.sliceContext(room.ID, agentID, tc.agendaItem.ID, tc.itemMsgs)
	return builtTurnQuery{
		query: attachmentCtx + buildAgendaQuery(
			room, tc.agendaItem, tc.agendaItems, replyTo.Content,
			replyToSenderName(replyTo, agentNamesByID(participants)), unseen, participants, userName,
		),
		agendaItemID: tc.agendaItem.ID,
		kbIDs:        kbIDs,
		watermark:    watermark,
		trimmed:      trimmed,
	}
}
