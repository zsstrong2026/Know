package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// meetingService 会议室 CRUD 与消息入口；讨论本身委托给 MeetingEngine
type meetingService struct {
	roomRepo        interfaces.MeetingRoomRepository
	participantRepo interfaces.MeetingParticipantRepository
	messageRepo     interfaces.MeetingMessageRepository
	agendaRepo      interfaces.MeetingAgendaRepository
	agentRepo       interfaces.CustomAgentRepository
	artifactRepo    interfaces.MeetingArtifactRepository
	drafts          interfaces.MeetingItemDraftRepository
	eventRepo       interfaces.MeetingEventRepository   // 会议事件日志（阶段推进审计）
	messageService  interfaces.MessageService           // 产物详情/下载：读取后台会话消息
	temporaryDocs   interfaces.TemporaryDocumentService // 会议文件：复用临时文档解析链路
	items           SOPItemWriter                       // 事项草稿同步到 SOP 的窄接口
	engine          interfaces.MeetingEngine
}

func NewMeetingService(
	roomRepo interfaces.MeetingRoomRepository,
	participantRepo interfaces.MeetingParticipantRepository,
	messageRepo interfaces.MeetingMessageRepository,
	agendaRepo interfaces.MeetingAgendaRepository,
	agentRepo interfaces.CustomAgentRepository,
	artifactRepo interfaces.MeetingArtifactRepository,
	draftRepo interfaces.MeetingItemDraftRepository,
	eventRepo interfaces.MeetingEventRepository,
	messageService interfaces.MessageService,
	temporaryDocs interfaces.TemporaryDocumentService,
	itemWriter SOPItemWriter,
	engine interfaces.MeetingEngine,
) interfaces.MeetingService {
	return &meetingService{
		roomRepo: roomRepo, participantRepo: participantRepo,
		messageRepo: messageRepo, agendaRepo: agendaRepo, agentRepo: agentRepo,
		artifactRepo: artifactRepo, drafts: draftRepo, eventRepo: eventRepo,
		messageService: messageService,
		temporaryDocs:  temporaryDocs,
		items:          itemWriter,
		engine:         engine,
	}
}

// meetingAttachmentScope 会议文件的作用域键：与聊天附件共用临时文档表，但按会议隔离。
func meetingAttachmentScope(roomID string) string { return "meeting:" + roomID }

// normalizeMeetingMode 会议模式白名单归一：仅 free 生效，其余（含空值/非法值）回退主持模式。
func normalizeMeetingMode(mode string) string {
	if mode == types.MeetingModeFree {
		return types.MeetingModeFree
	}
	return types.MeetingModeHosted
}

// isFreeMeeting 是否自由模式（无主持人参与讨论）。
func isFreeMeeting(room *types.MeetingRoom) bool {
	return room != nil && room.Mode == types.MeetingModeFree
}

// applyRuleDefaults 创建会议时统一套用内置规则（按会议模式区分）。
// 用户只需提供会议名称与参会智能体，其余治理参数不再要求用户理解或配置：
//   - 主持模式：讨论按"动态选人"推进，默认主持人不按固定轮次介入；议题拆解、共识检测、发言观察默认开启；
//   - 自由模式：无主持人，关闭议题拆解与共识检测，全员自由发言并自主向用户挖掘信息；
//   - 联网默认允许（是否真的检索由智能体按需决定，来源以引用呈现）；
//   - 会议级知识库下线，各智能体使用自身知识库，共享资料走会议文件。
//
// 字段仍保留是为了兼容历史数据与 PATCH 调试，但创建入口不再采用请求中的值。
func applyRuleDefaults(room *types.MeetingRoom) {
	room.Mode = normalizeMeetingMode(room.Mode)
	room.BroadcastMode = types.MeetingBroadcastSequential
	room.GuardMaxExchange = 3
	room.HostEveryNRounds = 0
	room.WebSearchEnabled = true
	room.KnowledgeBaseIDs = nil
	// 首轮盲投：两种模式都启用，保证第一个子轮是各智能体的独立观点，而非对首位发言者的附和
	room.OpeningRoundBlind = true
	if isFreeMeeting(room) {
		// 自由模式：没有主持人拆题、点名与裁判判定，全员自由发言
		room.RoutingMode = types.MeetingRoutingFree
		room.ConsensusDetectionEnabled = false
		room.AgendaEnabled = false
		room.AdmissionMode = types.MeetingAdmissionOff
		return
	}
	room.RoutingMode = types.MeetingRoutingHostAssign
	room.ConsensusDetectionEnabled = true
	room.AgendaEnabled = true
	room.AdmissionMode = types.MeetingAdmissionObserve
}

func applyMeetingRuleDefaults(room *types.MeetingRoom) {
	applyRuleDefaults(room)
	if isFreeMeeting(room) {
		// 自由模式没有主持人开场，创建即进入讨论
		room.Status = types.MeetingStatusActive
		return
	}
	room.Status = types.MeetingStatusAwaitingConfirmation // 创建即待确认；开场后自动开始
}

// ApplyMeetingRuleDefaults 供旧会议显式升级：只重置治理参数，保留标题/描述/成员/状态。
func ApplyMeetingRuleDefaults(room *types.MeetingRoom) {
	applyRuleDefaults(room)
}

// validateMeetingCreate 创建参数校验（仅保留标题与参会智能体两项必填），其余规则一律套用内置默认
func validateMeetingCreate(room *types.MeetingRoom, agentIDs []string) error {
	if room.Title == "" {
		return errors.New("title is required")
	}
	if len(agentIDs) == 0 {
		return errors.New("at least one agent is required")
	}
	applyMeetingRuleDefaults(room)
	return nil
}

func (s *meetingService) CreateMeeting(ctx context.Context, room *types.MeetingRoom, agentIDs []string) (*types.MeetingRoom, error) {
	if err := validateMeetingCreate(room, agentIDs); err != nil {
		return nil, err
	}
	// 校验智能体归属本租户并取显示名/头像
	participants := make([]*types.MeetingParticipant, 0, len(agentIDs)+1)
	// 主持模式由系统自动担任主持人（唯一不可移除）；自由模式没有主持人
	if !isFreeMeeting(room) {
		participants = append(participants, &types.MeetingParticipant{
			MeetingRoomID: room.ID, Kind: types.ParticipantKindHost,
			DisplayName: "主持人", OrderIndex: 0,
		})
	}
	for i, agentID := range agentIDs {
		agent, err := s.agentRepo.GetAgentByID(ctx, agentID, room.TenantID)
		if err != nil {
			return nil, errors.New("agent not found: " + agentID)
		}
		participants = append(participants, &types.MeetingParticipant{
			MeetingRoomID: room.ID, Kind: types.ParticipantKindAgent,
			AgentID: agent.ID, DisplayName: agent.Name, Avatar: agent.Avatar, OrderIndex: i + 1,
		})
	}
	if err := s.roomRepo.Create(ctx, room); err != nil {
		return nil, err
	}
	for _, p := range participants {
		p.MeetingRoomID = room.ID
	}
	if err := s.participantRepo.CreateBatch(ctx, participants); err != nil {
		return nil, err
	}
	// 显式阶段 + 事件留痕：创建即进入开场分析；自由模式没有开场，直接进入讨论
	createdPhase := types.MeetingPhaseOpening
	if isFreeMeeting(room) {
		createdPhase = types.MeetingPhaseDiscussing
	}
	advanceMeetingPhase(ctx, s.roomRepo, s.eventRepo, room, createdPhase,
		types.MeetingEventRoomCreated, types.MeetingSenderUser, room.CreatedBy, "会议创建",
		map[string]any{"mode": room.Mode, "agent_count": len(agentIDs)})
	if isFreeMeeting(room) {
		// 自由模式没有主持人开场：落一条开题系统消息后直接开跑首轮讨论
		go func() {
			bgCtx := logger.CloneContext(ctx)
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf(bgCtx, "meeting free mode start panic, room=%s recover=%v", room.ID, r)
				}
			}()
			s.startFreeModeDiscussion(bgCtx, room)
		}()
		return room, nil
	}
	// 创建成功即异步触发主持人开场（M3）：不阻塞创建返回；失败由引擎落 system 兜底，房间保持待确认
	go func() {
		bgCtx := logger.CloneContext(ctx)
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf(bgCtx, "meeting GenerateOpening panic, room=%s recover=%v", room.ID, r)
			}
		}()
		if err := s.engine.GenerateOpening(bgCtx, room, ""); err != nil {
			logger.Errorf(bgCtx, "meeting GenerateOpening failed, room=%s err=%v", room.ID, err)
		}
	}()
	return room, nil
}

// startFreeModeDiscussion 自由模式的开题：没有主持人分析，落一条系统开题消息并直接开跑讨论轮。
// 参会智能体据此了解会议已开始，并在 prompt 引导下主动向用户提问、相互讨论。
func (s *meetingService) startFreeModeDiscussion(ctx context.Context, room *types.MeetingRoom) {
	if s.engine == nil {
		return
	}
	msg := &types.MeetingMessage{
		MeetingRoomID: room.ID,
		SenderKind:    types.MeetingSenderSystem,
		Content: fmt.Sprintf(
			"【会议开始】本次为自由讨论模式，没有主持人。请各位围绕「%s」自行展开讨论："+
				"先说明你对议题的理解与关键假设，信息不足时直接向用户提问，用户会随时补充、纠正或收束讨论。",
			room.Title,
		),
	}
	if err := s.messageRepo.Create(ctx, msg); err != nil {
		logger.Errorf(ctx, "meeting free mode kickoff message failed, room=%s err=%v", room.ID, err)
		return
	}
	publishEvent(s.engine, room.ID, MeetingEvent{Type: MeetingEventMessageCreated, Data: msg})
	if err := s.engine.RunTurn(ctx, room.ID, msg.ID); err != nil {
		logger.Errorf(ctx, "meeting free mode RunTurn failed, room=%s err=%v", room.ID, err)
	}
}

var (
	// ErrTurnRunning 讨论轮进行中（handler 判等映射 409）
	ErrTurnRunning = errors.New("meeting: discussion turn is running")
	// ErrNoAgents 全量替换至少保留一个智能体（handler 判等映射 400）
	ErrNoAgents = errors.New("meeting: at least one agent is required")
)

// ReplaceParticipants 全量替换参会智能体（host 记录由仓储层强制保留，请求无法移除主持人）。
// 顺序：归档拒绝 → ≥1 agent → 讨论锁 409 → 全量预校验 → 先删后插。
func (s *meetingService) ReplaceParticipants(ctx context.Context, tenantID uint64, roomID string, agentIDs []string) ([]*types.MeetingParticipant, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return nil, err // 租户校验（仓储按 tenant+created_by 过滤）
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err // archived 只读；awaiting_confirmation 允许
	}
	ids := dedupeAgentIDs(agentIDs)
	if len(ids) == 0 {
		return nil, ErrNoAgents
	}
	running, err := s.engine.IsTurnRunning(ctx, roomID)
	if err != nil {
		return nil, err
	}
	if running {
		return nil, ErrTurnRunning
	}
	// 先全量预校验并构建参与者，避免"删了一半发现 agent 不存在"的部分替换
	agents := make([]*types.CustomAgent, 0, len(ids))
	for _, id := range ids {
		agent, err := s.agentRepo.GetAgentByID(ctx, id, room.TenantID)
		if err != nil {
			return nil, errors.New("agent not found: " + id)
		}
		agents = append(agents, agent)
	}
	if err := s.participantRepo.DeleteAgentsByRoom(ctx, roomID); err != nil {
		return nil, err
	}
	ps := make([]*types.MeetingParticipant, 0, len(agents))
	for i, agent := range agents {
		ps = append(ps, &types.MeetingParticipant{
			MeetingRoomID: roomID, Kind: types.ParticipantKindAgent,
			AgentID: agent.ID, DisplayName: agent.Name, Avatar: agent.Avatar, OrderIndex: i + 1,
		})
	}
	if err := s.participantRepo.CreateBatch(ctx, ps); err != nil {
		return nil, err
	}
	return s.participantRepo.ListByRoom(ctx, roomID)
}

// dedupeAgentIDs 去重保序（全量替换语义下重复 ID 无意义）
func dedupeAgentIDs(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (s *meetingService) GetMeeting(ctx context.Context, tenantID uint64, id string) (*types.MeetingRoom, []*types.MeetingParticipant, error) {
	room, err := s.roomRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, nil, err
	}
	participants, err := s.participantRepo.ListByRoom(ctx, id)
	return room, participants, err
}

func (s *meetingService) ListMeetings(ctx context.Context, tenantID uint64, createdBy string, status string, offset, limit int) ([]*types.MeetingRoom, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return s.roomRepo.ListByCreator(ctx, tenantID, createdBy, status, offset, limit)
}

func (s *meetingService) UpdateMeeting(ctx context.Context, room *types.MeetingRoom) error {
	return s.roomRepo.Update(ctx, room)
}

func (s *meetingService) DeleteMeeting(ctx context.Context, tenantID uint64, id string) error {
	return s.roomRepo.Delete(ctx, id, tenantID)
}

// ConfirmFlow 「开始会议」：awaiting_confirmation → active（幂等），以最近一条开场消息为触发自动开跑首轮。
func (s *meetingService) ConfirmFlow(ctx context.Context, tenantID uint64, roomID string) error {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return err // 租户校验（仓储按 tenant+created_by 过滤）
	}
	switch room.Status {
	case types.MeetingStatusActive:
		return nil // 幂等：已确认直接返回
	case types.MeetingStatusArchived:
		return ErrRoomArchived
	}
	room.Status = types.MeetingStatusActive
	if err := s.roomRepo.Update(ctx, room); err != nil {
		return err
	}
	// 流程确认即进入讨论阶段；阶段推进与事件分离，事件表用于回放
	advanceMeetingPhase(ctx, s.roomRepo, s.eventRepo, room, types.MeetingPhaseDiscussing,
		types.MeetingEventFlowConfirmed, types.MeetingSenderUser, "", "用户确认流程", nil)
	// 触发消息取最近一条开场（含主题分析 + 建议流程，天然的讨论起点）；无开场则等用户首条发言
	triggerID := s.latestOpeningMessageID(ctx, roomID)
	if triggerID == "" {
		return nil
	}
	go func() {
		bgCtx := logger.CloneContext(ctx)
		defer func() {
			// 兜底 recover：讨论轮异步重管线，单次 panic 不应拖垮服务进程
			if r := recover(); r != nil {
				logger.Errorf(bgCtx, "meeting RunTurn panic, room=%s recover=%v", roomID, r)
			}
		}()
		if err := s.engine.RunTurn(bgCtx, roomID, triggerID); err != nil {
			logger.Errorf(bgCtx, "meeting RunTurn failed, room=%s err=%v", roomID, err)
		}
	}()
	return nil
}

// latestOpeningMessageID 倒序找最近一条开场消息 ID（payload.stage=opening）；无则空串
func (s *meetingService) latestOpeningMessageID(ctx context.Context, roomID string) string {
	if msg := s.latestOpeningMessage(ctx, roomID); msg != nil {
		return msg.ID
	}
	return ""
}

// latestOpeningMessage 倒序找最近一条开场消息（payload.stage=opening）；无则 nil
func (s *meetingService) latestOpeningMessage(ctx context.Context, roomID string) *types.MeetingMessage {
	msgs, err := s.messageRepo.ListByRoom(ctx, roomID, "", 100)
	if err != nil {
		return nil
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		var p openingPayload
		if json.Unmarshal(msgs[i].Payload, &p) == nil && p.Stage == MeetingOpeningStage {
			return msgs[i]
		}
	}
	return nil
}

// openingNeedsClarification 最近一条开场消息是否处于「等待用户澄清主题」态（payload.needs_clarification）
func (s *meetingService) openingNeedsClarification(ctx context.Context, roomID string) bool {
	msg := s.latestOpeningMessage(ctx, roomID)
	if msg == nil {
		return false
	}
	var p openingPayload
	return json.Unmarshal(msg.Payload, &p) == nil && p.NeedsClarification
}

func (s *meetingService) SendUserMessage(ctx context.Context, tenantID uint64, roomID string, userID string, content string, mentionedAgentIDs []string, adjustFlow bool) (*types.MeetingMessage, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return nil, err // 租户校验（仓储按 tenant+created_by 过滤）
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err // 归档守卫：archived 房间只读
	}
	msg := &types.MeetingMessage{
		MeetingRoomID:     roomID,
		SenderKind:        types.MeetingSenderUser,
		SenderID:          userID,
		Content:           content,
		MentionedAgentIDs: mentionedAgentIDs,
		AgendaItemID:      s.currentAgendaItemID(ctx, room),
	}
	if err := s.messageRepo.Create(ctx, msg); err != nil {
		return nil, err
	}
	// 「调整流程」或「回答澄清」：保持 awaiting_confirmation，主持人结合该意见重出开场（新的 opening 消息）。
	// 澄清态（最近开场 needs_clarification）下用户直接打字语义为「补充说明」，而非隐式确认开会。
	if room.Status == types.MeetingStatusAwaitingConfirmation &&
		(adjustFlow || s.openingNeedsClarification(ctx, roomID)) {
		go func() {
			bgCtx := logger.CloneContext(ctx)
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf(bgCtx, "meeting GenerateOpening panic, room=%s recover=%v", roomID, r)
				}
			}()
			if err := s.engine.GenerateOpening(bgCtx, room, msg.ID); err != nil {
				logger.Errorf(bgCtx, "meeting GenerateOpening failed, room=%s err=%v", roomID, err)
			}
		}()
		return msg, nil
	}
	// 直接打字 = 隐式确认：awaiting_confirmation → active，再进入正常讨论轮
	if room.Status == types.MeetingStatusAwaitingConfirmation {
		room.Status = types.MeetingStatusActive
		if err := s.roomRepo.Update(ctx, room); err != nil {
			return nil, err
		}
	}
	// 异步触发讨论轮；CloneContext 保留 trace，避免请求 ctx 取消中断讨论
	go func() {
		bgCtx := logger.CloneContext(ctx)
		// 兜底 recover：讨论轮是异步重管线，单次 panic 不应拖垮整个服务进程
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf(bgCtx, "meeting RunTurn panic, room=%s recover=%v", roomID, r)
			}
		}()
		if err := s.engine.RunTurn(bgCtx, roomID, msg.ID); err != nil {
			logger.Errorf(bgCtx, "meeting RunTurn failed, room=%s err=%v", roomID, err)
		}
	}()
	return msg, nil
}

// ListEvents 会议事件时间线：先做租户归属校验，再返回最近 limit 条（limit 缺省/越界回退 100，上限 200）。
func (s *meetingService) ListEvents(ctx context.Context, tenantID uint64, roomID string, limit int) ([]*types.MeetingEvent, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID) // 租户校验
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	if s.eventRepo == nil {
		return []*types.MeetingEvent{}, nil
	}
	events, err := s.eventRepo.ListByRoom(ctx, room.ID, limit)
	if err != nil {
		return nil, err
	}
	if events == nil {
		return []*types.MeetingEvent{}, nil
	}
	return events, nil
}

// ListAgenda 本会议议程项（未启用议程时返回空列表；只读）
func (s *meetingService) ListAgenda(ctx context.Context, tenantID uint64, roomID string) ([]*types.MeetingAgendaItem, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID) // 租户校验
	if err != nil {
		return nil, err
	}
	if s.agendaRepo == nil {
		return []*types.MeetingAgendaItem{}, nil
	}
	items, err := s.agendaRepo.ListByRoom(ctx, room.ID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []*types.MeetingAgendaItem{}, nil
	}
	return items, nil
}

// AdvanceAgenda 人工推进议程：把指定项（默认当前活跃项）标记完成。
// 不再自动激活下一项——后续动作为生成方案/继续讨论/追加议题/结束，由用户在前端弹框中决定。
// 讨论进行中拒绝（避免与引擎推进竞争）；归档房间只读。
func (s *meetingService) AdvanceAgenda(ctx context.Context, tenantID uint64, roomID string, itemID string) ([]*types.MeetingAgendaItem, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID) // 租户校验
	if err != nil {
		return nil, err
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err
	}
	if s.agendaRepo == nil {
		return nil, ErrAgendaDisabled
	}
	if running, rerr := s.engine.IsTurnRunning(ctx, roomID); rerr == nil && running {
		return nil, ErrTurnRunning
	}
	items, err := s.agendaRepo.ListByRoom(ctx, roomID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("meeting: no agenda to advance")
	}
	// 目标项：显式指定则用之，否则取当前活跃项
	var target *types.MeetingAgendaItem
	for _, it := range items {
		if itemID != "" && it.ID == itemID {
			target = it
			break
		}
		if itemID == "" && it.Status == types.MeetingAgendaActive {
			target = it
			break
		}
	}
	if target == nil {
		return nil, ErrAgendaItemNotFound
	}
	target.Status = types.MeetingAgendaDone
	if err := s.agendaRepo.Update(ctx, target); err != nil {
		return nil, err
	}
	// 不再自动激活下一项：用户需在前端「下一步」弹框中显式决定后续动作
	updated, err := s.agendaRepo.ListByRoom(ctx, roomID)
	if err != nil {
		return nil, err
	}
	publishEvent(s.engine, roomID, MeetingEvent{Type: MeetingEventAgendaUpdated, Data: map[string]interface{}{
		"room_id": roomID, "items": updated,
	}})
	return updated, nil
}

// AppendAgenda 追加新议题并开启其讨论（用户选择「继续增加议题」时调用）。
func (s *meetingService) AppendAgenda(
	ctx context.Context, tenantID uint64, roomID string, userID string, title string, goal string,
) ([]*types.MeetingAgendaItem, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID) // 租户校验
	if err != nil {
		return nil, err
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err
	}
	if err := s.ensureNoRunningTurn(ctx, roomID); err != nil {
		return nil, err
	}
	items, err := s.engine.AppendAgendaItem(ctx, room, strings.TrimSpace(title), strings.TrimSpace(goal))
	if err != nil {
		return nil, err
	}
	if _, err := s.startAgendaDiscussion(ctx, roomID, items); err != nil {
		return nil, err
	}
	return items, nil
}

// ReopenAgenda 恢复指定议题继续讨论（用户选择「本议题还需补充」时调用）。
func (s *meetingService) ReopenAgenda(
	ctx context.Context, tenantID uint64, roomID string, itemID string,
) ([]*types.MeetingAgendaItem, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID) // 租户校验
	if err != nil {
		return nil, err
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err
	}
	if strings.TrimSpace(itemID) == "" {
		return nil, ErrAgendaItemNotFound
	}
	if err := s.ensureNoRunningTurn(ctx, roomID); err != nil {
		return nil, err
	}
	items, err := s.engine.ReopenAgenda(ctx, room, itemID)
	if err != nil {
		return nil, err
	}
	if _, err := s.startAgendaDiscussion(ctx, roomID, items); err != nil {
		return nil, err
	}
	return items, nil
}

// ensureNoRunningTurn 讨论进行中拒绝议程变更（避免与引擎推进竞争）
func (s *meetingService) ensureNoRunningTurn(ctx context.Context, roomID string) error {
	running, err := s.engine.IsTurnRunning(ctx, roomID)
	if err != nil {
		return err
	}
	if running {
		return ErrTurnRunning
	}
	return nil
}

// startAgendaDiscussion 为当前活跃议题落一条「议题开题」主持消息，并异步开启新一轮讨论。
// 引擎的 AppendAgendaItem/ReopenAgenda 只改议程状态不触发讨论，而 RunTurn 需要合法触发消息 ID，
// 故由 service 层补齐这一环；无活跃议题时返回 (nil, nil) 表示无需开题。
func (s *meetingService) startAgendaDiscussion(
	ctx context.Context, roomID string, items []*types.MeetingAgendaItem,
) (*types.MeetingMessage, error) {
	var active *types.MeetingAgendaItem
	for _, it := range items {
		if it.Status == types.MeetingAgendaActive {
			active = it
			break
		}
	}
	if active == nil {
		return nil, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "【议题开题】%d/%d「%s」", active.Seq+1, len(items), active.Title)
	if active.Goal != "" {
		b.WriteString("\n本议题要产出的结论：" + active.Goal)
	}
	b.WriteString("\n请各位围绕本议题给出见解；已有结论的部分不必重复。")
	msg := &types.MeetingMessage{
		MeetingRoomID: roomID,
		SenderKind:    types.MeetingSenderHost,
		AgendaItemID:  active.ID,
		Content:       b.String(),
	}
	if err := s.messageRepo.Create(ctx, msg); err != nil {
		return nil, err
	}
	publishEvent(s.engine, roomID, MeetingEvent{Type: MeetingEventMessageCreated, Data: msg})
	// 异步开跑讨论轮：不阻塞接口返回，失败仅记日志
	go func() {
		bgCtx := logger.CloneContext(ctx)
		defer func() {
			if r := recover(); r != nil {
				logger.Errorf(bgCtx, "meeting RunTurn panic, room=%s recover=%v", roomID, r)
			}
		}()
		if err := s.engine.RunTurn(bgCtx, roomID, msg.ID); err != nil {
			logger.Errorf(bgCtx, "meeting RunTurn failed, room=%s err=%v", roomID, err)
		}
	}()
	return msg, nil
}

// currentAgendaItemID 取用户消息应归属的议程项 ID；未启用议程或无活跃议题时返回空。
// service 层不持有引擎的闭环逻辑，这里只做只读查询，异常时静默回退为空（不影响发言落库）。
func (s *meetingService) currentAgendaItemID(ctx context.Context, room *types.MeetingRoom) string {
	provider, ok := s.engine.(agendaActiveProvider)
	if !ok || !room.AgendaEnabled {
		return ""
	}
	item, err := provider.ActiveAgendaItem(ctx, room)
	if err != nil || item == nil {
		return ""
	}
	return item.ID
}

// agendaActiveProvider 引擎侧暴露"当前活跃议题"的收窄接口（与 broadcasterProvider 同一模式）
type agendaActiveProvider interface {
	ActiveAgendaItem(ctx context.Context, room *types.MeetingRoom) (*types.MeetingAgendaItem, error)
}

func (s *meetingService) ListMessages(ctx context.Context, roomID string, beforeID string, limit int) ([]*types.MeetingMessage, error) {
	if limit <= 0 || limit > 100 {
		limit = 100 // 前端展示默认 100 条 + 顶部"加载更早"
	}
	return s.messageRepo.ListByRoom(ctx, roomID, beforeID, limit)
}

// InterruptDiscussion 用户主动打断进行中的讨论轮（先做租户归属校验，再置打断标记）
func (s *meetingService) InterruptDiscussion(ctx context.Context, tenantID uint64, roomID string) error {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return err // 租户校验（仓储按 tenant+created_by 过滤）
	}
	if err := ensureRoomActive(room); err != nil {
		return err // 归档守卫：archived 房间只读
	}
	return s.engine.Interrupt(ctx, roomID)
}

// validReviewStates 允许前端设置的评审状态（none 只是初始值，不允许回设）
var validReviewStates = map[string]bool{
	types.ReviewStatePending:  true,
	types.ReviewStateAdopted:  true,
	types.ReviewStateRejected: true,
}

// broadcasterProvider 引擎侧暴露广播器的收窄接口（与 handler.engineBroadcaster 同一模式）
type broadcasterProvider interface{ Broadcaster() *MeetingBroadcaster }

// publishEvent 经引擎广播器发 SSE 事件；引擎类型不符时静默跳过（不阻断主流程）
func publishEvent(engine interfaces.MeetingEngine, roomID string, evt MeetingEvent) {
	if bp, ok := engine.(broadcasterProvider); ok {
		bp.Broadcaster().Publish(roomID, evt)
	}
}

// UpdateReviewState 更新智能体消息的评审状态并广播；仅允许评审 agent 讨论消息
func (s *meetingService) UpdateReviewState(ctx context.Context, tenantID uint64, roomID string, messageID string, state string) (*types.MeetingMessage, error) {
	if !validReviewStates[state] {
		return nil, fmt.Errorf("invalid review state: %s", state)
	}
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID) // 租户校验（仓储按 tenant 过滤）
	if err != nil {
		return nil, err
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err // 归档守卫：archived 房间只读
	}
	msg, err := s.messageRepo.GetByID(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if msg.MeetingRoomID != room.ID {
		return nil, fmt.Errorf("message %s not in room %s", messageID, roomID)
	}
	if msg.SenderKind != types.MeetingSenderAgent || msg.IsSolution {
		return nil, fmt.Errorf("only agent discussion messages can be reviewed")
	}
	if err := s.messageRepo.UpdateReviewState(ctx, messageID, state); err != nil {
		return nil, err
	}
	msg.ReviewState = state
	publishEvent(s.engine, roomID, MeetingEvent{Type: MeetingEventMessageReviewUpdated, Data: msg})
	return msg, nil
}

// GenerateSolution 先做租户归属校验取 room，再委托引擎生成方案（引擎无租户上下文）
func (s *meetingService) GenerateSolution(ctx context.Context, tenantID uint64, roomID string, userID string) (*types.MeetingMessage, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return nil, err
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err // 归档守卫：archived 房间只读
	}
	return s.engine.GenerateSolution(ctx, room, userID)
}

// ListArtifacts 本会议历史方案产物（含正文），按版本升序返回
func (s *meetingService) ListArtifacts(ctx context.Context, tenantID uint64, roomID string) ([]*types.MeetingArtifactDetail, error) {
	if _, err := s.roomRepo.GetByID(ctx, roomID, tenantID); err != nil { // 租户校验
		return nil, err
	}
	artifacts, err := s.artifactRepo.ListByRoom(ctx, roomID)
	if err != nil {
		return nil, err
	}
	// 仓储按 version DESC 返回，接口约定升序（v1 -> vN），这里就地重排
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Version < artifacts[j].Version })
	out := make([]*types.MeetingArtifactDetail, 0, len(artifacts))
	for _, a := range artifacts {
		a = types.NormalizeMeetingArtifact(a) // 历史行 kind/status 兜底
		d := &types.MeetingArtifactDetail{MeetingArtifact: a}
		if a.SolutionMessageID != "" {
			if msg, err := s.messageRepo.GetByID(ctx, a.SolutionMessageID); err == nil {
				d.Content = msg.Content // 正文关联失败降级为空串，不拖垮整个列表
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// RollbackSolution 把房间当前方案指针切到指定历史版本，并落系统消息广播
func (s *meetingService) RollbackSolution(ctx context.Context, tenantID uint64, roomID string, version int) error {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return err
	}
	if err := ensureRoomActive(room); err != nil {
		return err // 归档守卫：archived 房间只读
	}
	artifacts, err := s.artifactRepo.ListByRoom(ctx, roomID)
	if err != nil {
		return err
	}
	var target *types.MeetingArtifact
	for _, a := range artifacts {
		if a.Version == version {
			target = a
			break
		}
	}
	if target == nil {
		return fmt.Errorf("solution version %d not found", version)
	}
	msg, err := s.messageRepo.GetByID(ctx, target.SolutionMessageID)
	if err != nil {
		return err
	}
	if !msg.IsSolution || msg.MeetingRoomID != roomID { // 防跨房间指针污染
		return fmt.Errorf("invalid solution message for version %d", version)
	}
	room.CurrentSolutionMessageID = msg.ID
	if err := s.roomRepo.Update(ctx, room); err != nil {
		return err
	}
	// 系统消息告知回滚（SSE 对端经 message.created 同步）
	sysMsg := &types.MeetingMessage{
		MeetingRoomID: roomID,
		SenderKind:    types.MeetingSenderSystem,
		Content:       fmt.Sprintf("已将当前方案回滚到 v%d", version),
	}
	if err := s.messageRepo.Create(ctx, sysMsg); err == nil {
		publishEvent(s.engine, roomID, MeetingEvent{Type: MeetingEventMessageCreated, Data: sysMsg})
	}
	return nil
}

// UploadAttachment 上传会议文件并异步解析。
// 与聊天附件共用临时文档链路（解析、分块、图片描述），作用域隔离到 meeting:{roomID}。
func (s *meetingService) UploadAttachment(
	ctx context.Context, tenantID uint64, roomID, fileName, mimeType string, fileSize int64, reader io.Reader,
) (*types.TemporaryDocument, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return nil, err // 租户/创建者校验
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err // 归档房间只读
	}
	if s.temporaryDocs == nil {
		return nil, errors.New("meeting attachments are not available")
	}
	docs, err := s.temporaryDocs.List(ctx, tenantID, meetingAttachmentScope(roomID))
	if err != nil {
		return nil, err
	}
	if len(docs) >= types.MaxTemporaryAttachmentsPerMessage {
		return nil, fmt.Errorf("a meeting can use at most %d attachments", types.MaxTemporaryAttachmentsPerMessage)
	}
	doc, err := s.temporaryDocs.Create(
		ctx, tenantID, meetingAttachmentScope(roomID), fileName, mimeType, fileSize, reader,
		types.TemporaryDocumentCreateOptions{},
	)
	if err != nil {
		return nil, err
	}
	publishEvent(s.engine, roomID, MeetingEvent{Type: MeetingEventAttachmentUpdated, Data: map[string]interface{}{
		"room_id": roomID, "attachment": doc.ForClient(),
	}})
	return doc.ForClient(), nil
}

// ListAttachments 本会议已上传文件（按上传时间升序，供前端展示解析状态）
func (s *meetingService) ListAttachments(
	ctx context.Context, tenantID uint64, roomID string,
) ([]*types.TemporaryDocument, error) {
	if _, err := s.roomRepo.GetByID(ctx, roomID, tenantID); err != nil {
		return nil, err
	}
	if s.temporaryDocs == nil {
		return []*types.TemporaryDocument{}, nil
	}
	docs, err := s.temporaryDocs.List(ctx, tenantID, meetingAttachmentScope(roomID))
	if err != nil {
		return nil, err
	}
	out := make([]*types.TemporaryDocument, 0, len(docs))
	for _, doc := range docs {
		out = append(out, doc.ForClient())
	}
	return out, nil
}

// DeleteAttachment 删除会议文件（归档房间拒绝）
func (s *meetingService) DeleteAttachment(ctx context.Context, tenantID uint64, roomID, attachmentID string) error {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return err
	}
	if err := ensureRoomActive(room); err != nil {
		return err
	}
	if s.temporaryDocs == nil {
		return errors.New("meeting attachments are not available")
	}
	if err := s.temporaryDocs.Delete(ctx, tenantID, meetingAttachmentScope(roomID), attachmentID); err != nil {
		return err
	}
	publishEvent(s.engine, roomID, MeetingEvent{Type: MeetingEventAttachmentUpdated, Data: map[string]interface{}{
		"room_id": roomID, "attachment_id": attachmentID, "deleted": true,
	}})
	return nil
}
