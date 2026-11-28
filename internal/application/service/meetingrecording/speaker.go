// 说话人改名与摘要重算。
//
// 改名的成本必须小：用户看到「spk0」想改成「张三」，最坏的情况是等一小时
// 转写重跑一遍。所以这里只改 speaker_map，重算也只重跑摘要（不重转）。
package meetingrecording

import (
	"context"
	"encoding/json"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// 单条记录允许的说话人条目上限：一次会议不会超过几十人，超了通常是恶意构造。
const maxSpeakerEntries = 64

// 名字长度上限（字符数）：UI 里内联编辑，过长会把侧栏撑坏。
const maxSpeakerNameLen = 64

// RenameSpeakers 更新说话人映射，可选立刻重算纪要。
//
// recompute 为真且已有转写时：先重渲染 transcript（BuildTranscript 在摘要
// 里做），再异步入队一个 scope=summary 的任务。之所以异步：摘要一次要几十秒，
// 同步做会让改名请求超时，而改名本身是即时生效的（映射已经落库）。
func (s *Service) RenameSpeakers(
	ctx context.Context, id string, speakerMap map[string]string, recompute bool,
) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	clean, err := normalizeSpeakerMap(speakerMap)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}

	raw, marshalErr := marshalJSON(clean)
	if marshalErr != nil {
		return nil, apperrors.NewInternalServerError("failed to encode speaker map").
			WithDetails(marshalErr.Error())
	}
	if err := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, map[string]any{
		"speaker_map": raw,
	}); err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	rec.SpeakerMap = raw

	if !recompute {
		return rec, nil
	}
	if !rec.HasTranscript() {
		// 没有转写就没有可重算的东西：改名已经生效，直接回当前行。
		return rec, nil
	}
	if rec.Source == "" || rec.Status == types.MeetingStatusCancelled {
		return rec, nil
	}
	// 先把行从终态挪回 summarizing，再入队：worker 里所有进度回写都走 patch
	// 的终态守卫，行若还是 ready/partial，那次重算的第一笔写入就会被拒绝，
	// 用户看到「已提交」却永远等不到新纪要。先改状态 + 后入队也顺带堵住了
	// 「任务已经跑完、状态才被改回 summarizing」的时序窗口。
	//
	// 这里是少数几个「允许离开终态」的入口（与 Retry 同类），所以直接写仓储
	// 而不经过 patch —— 守卫的语义正是要挡住这种写入，只有用户动作能破例。
	previous := rec.Status
	if err := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, map[string]any{
		"status":        types.MeetingStatusSummarizing,
		"error_code":    "",
		"error_message": "",
	}); err != nil {
		// 状态没挪动就不入队：入队了也只会被守卫挡回来，白跑一次模型。
		logger.Warnf(ctx, "meeting: mark %s summarizing after rename failed: %v", rec.ID, err)
		return rec, nil
	}
	rec.Status = types.MeetingStatusSummarizing
	rec.ErrorCode, rec.ErrorMessage = "", ""
	if err := s.enqueueTranscribe(ctx, rec, RetryScope{Summary: true, SliceIndex: -1}); err != nil {
		// 入队失败不回滚改名，但要回滚状态：留着 summarizing 会让前端永远
		// 等一个不存在的任务，比停在原来的 ready 更糟。
		logger.Warnf(ctx, "meeting: enqueue summary recompute for %s failed: %v", rec.ID, err)
		if rollbackErr := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, map[string]any{
			"status": previous,
		}); rollbackErr != nil {
			logger.Warnf(ctx, "meeting: rollback status of %s failed: %v", rec.ID, rollbackErr)
		} else {
			rec.Status = previous
		}
	}
	return rec, nil
}

// normalizeSpeakerMap 校验并清洗映射。
//
// 拒绝而不是丢字段：用户传了 {"map": "not-an-object"} 时，静默当成空 map
// 会让前端以为改名成功了，实际什么都没变。
func normalizeSpeakerMap(in map[string]string) (map[string]string, error) {
	if len(in) > maxSpeakerEntries {
		return nil, apperrors.NewValidationError("too many speakers").
			WithDetails(map[string]any{"limit": maxSpeakerEntries, "actual": len(in)})
	}
	out := make(map[string]string, len(in))
	for label, name := range in {
		label = strings.TrimSpace(label)
		if label == "" {
			return nil, apperrors.NewValidationError("speaker label must not be empty")
		}
		name = strings.TrimSpace(name)
		if len([]rune(name)) > maxSpeakerNameLen {
			return nil, apperrors.NewValidationError("speaker name is too long").
				WithDetails(map[string]any{"label": label, "limit": maxSpeakerNameLen})
		}
		// 空名字表示「取消这条改名」，保留键但值为空，读的时候回退到原始标签。
		out[label] = name
	}
	if out == nil {
		out = map[string]string{}
	}
	return out, nil
}

// RenameSpeakersRequest 是 PUT /speakers 的请求体。
type RenameSpeakersRequest struct {
	Map map[string]string `json:"map"`
}

// DecodeSpeakerMap 解析请求体里的 map，并区分「字段缺失」与「类型不对」。
//
// 用 json.RawMessage 先取原始值：直接 Unmarshal 到 map[string]string 时，
// 类型不匹配的错误只说明「cannot unmarshal string」，handler 层没法给出
// 面向用户的提示。
func DecodeSpeakerMap(body []byte) (map[string]string, error) {
	var envelope struct {
		Map json.RawMessage `json:"map"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, apperrors.NewValidationError("invalid request data").WithDetails(err.Error())
	}
	if len(envelope.Map) == 0 {
		return nil, apperrors.NewValidationError("map is required")
	}
	var result map[string]string
	if err := json.Unmarshal(envelope.Map, &result); err != nil {
		return nil, apperrors.NewValidationError("map must be an object of strings").
			WithDetails(err.Error())
	}
	if result == nil {
		result = map[string]string{}
	}
	return result, nil
}
