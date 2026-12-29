// 自我洞悉与「我的改变」的追问：上下文严格限定为当前查看的版本/报告，不重新检索全库。
package insight

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// ListSelfMessages 返回某一版自我洞悉追问的会话记录（时间正序）。
func (s *Service) ListSelfMessages(
	ctx context.Context, versionID string,
) ([]*types.InsightSelfMessage, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.repo.GetSelfVersion(ctx, tenantID, ownerID, versionID); err != nil {
		return nil, mapNotFound(err, "self insight version not found")
	}
	items, err := s.repo.ListSelfMessagesByVersion(
		ctx, tenantID, ownerID, versionID, types.InsightSelfMessageListLimit,
	)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	return items, nil
}

// AskSelf 在指定版本说明书的上下文中回答一个追问，并把问答落库。
//
// 上下文限定为「这一版说明书 + 它生成时引用的主题报告摘要」，不读取其他版本。
// 与报告追问一致：模型失败不写任何消息，落库失败只记日志，不吞掉回答。
func (s *Service) AskSelf(ctx context.Context, versionID, question string) (string, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return "", err
	}
	trimmed, err := validateAskQuestion(question)
	if err != nil {
		return "", err
	}
	version, err := s.repo.GetSelfVersion(ctx, tenantID, ownerID, versionID)
	if err != nil {
		return "", mapNotFound(err, "self insight version not found")
	}
	if len(version.ContentJSON) == 0 {
		return "", apperrors.NewValidationError("self insight is not ready")
	}
	model, err := s.chatModelFor(ctx)
	if err != nil {
		return "", err
	}
	history, err := s.repo.ListSelfMessagesByVersion(
		ctx, tenantID, ownerID, version.ID, types.InsightAskHistoryLimit,
	)
	if err != nil {
		return "", err
	}
	for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
		history[i], history[j] = history[j], history[i]
	}
	digests := s.selfDigestsForVersion(ctx, tenantID, ownerID, version)

	messages := buildSelfAskMessages(version.ContentJSON, digests, history, trimmed)
	answer, err := chatOnce(ctx, model, messages)
	if err != nil {
		logger.Warnf(ctx, "insight self ask: model call failed: %v", err)
		return "", apperrors.NewInternalServerError("insight self answer failed")
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return "", apperrors.NewInternalServerError("insight self answer is empty")
	}
	s.persistSelfMessages(ctx, tenantID, ownerID, version.ID, trimmed, answer)
	return answer, nil
}

// persistSelfMessages 落库一轮问答；失败只记日志，不影响回答返回。
func (s *Service) persistSelfMessages(
	ctx context.Context, tenantID uint64, ownerID, versionID, question, answer string,
) {
	now := time.Now()
	userMsg := &types.InsightSelfMessage{
		ID:        uuid.New().String(),
		VersionID: versionID,
		Role:      types.InsightMessageRoleUser,
		Content:   question,
		CreatedAt: now,
	}
	answerMsg := &types.InsightSelfMessage{
		ID:        uuid.New().String(),
		VersionID: versionID,
		Role:      types.InsightMessageRoleAssistant,
		Content:   answer,
		CreatedAt: now.Add(time.Millisecond),
	}
	if err := s.repo.CreateSelfMessage(ctx, tenantID, ownerID, userMsg); err != nil {
		logger.Warnf(ctx, "insight self ask: persist user message failed: %v", err)
	}
	if err := s.repo.CreateSelfMessage(ctx, tenantID, ownerID, answerMsg); err != nil {
		logger.Warnf(ctx, "insight self ask: persist answer failed: %v", err)
	}
}

// selfDigestsForVersion 优先使用版本生成时保存的报告摘要，保证与快照一致；缺失时回退到当前报告。
func (s *Service) selfDigestsForVersion(
	ctx context.Context, tenantID uint64, ownerID string, version *types.InsightSelfVersion,
) []types.InsightSelfReportDigest {
	meta := parseSelfVersionMeta(version.MetaJSON)
	if len(meta.Digests) > 0 {
		return meta.Digests
	}
	return s.selfReportDigests(ctx, tenantID, ownerID)
}

// selfReportDigests 取每个内置主题最新报告的结论摘要；读不到的主题直接跳过。
func (s *Service) selfReportDigests(
	ctx context.Context, tenantID uint64, ownerID string,
) []types.InsightSelfReportDigest {
	themes, err := s.builtinThemeList(ctx, tenantID, ownerID)
	if err != nil {
		return nil
	}
	digests := make([]types.InsightSelfReportDigest, 0, len(themes))
	for _, theme := range themes {
		report, reportErr := s.repo.LatestReportByTheme(ctx, tenantID, ownerID, theme.ID)
		if reportErr != nil {
			continue
		}
		digests = append(digests, buildSelfReportDigest(theme.Name, report))
	}
	return digests
}

// ListSelfChangeMessages 返回「我的改变」追问的会话记录（时间正序）。
func (s *Service) ListSelfChangeMessages(
	ctx context.Context,
) ([]*types.InsightSelfChangeMessage, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ListSelfChangeMessages(
		ctx, tenantID, ownerID, types.InsightSelfMessageListLimit,
	)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	return items, nil
}

// AskSelfChange 在当前「我的改变」分析报告上下文中回答追问。
// 上下文限定为本次分析报告 + 它引用的版本说明书，不读取其他版本。
func (s *Service) AskSelfChange(ctx context.Context, question string) (string, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return "", err
	}
	trimmed, err := validateAskQuestion(question)
	if err != nil {
		return "", err
	}
	change, err := s.repo.GetSelfChange(ctx, tenantID, ownerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", apperrors.NewValidationError("change analysis is not ready")
		}
		return "", err
	}
	if change.Status != types.InsightSelfStatusReady || len(change.ContentJSON) == 0 {
		return "", apperrors.NewValidationError("change analysis is not ready")
	}
	model, err := s.chatModelFor(ctx)
	if err != nil {
		return "", err
	}
	history, err := s.repo.ListSelfChangeMessages(ctx, tenantID, ownerID, types.InsightAskHistoryLimit)
	if err != nil {
		return "", err
	}
	for i, j := 0, len(history)-1; i < j; i, j = i+1, j-1 {
		history[i], history[j] = history[j], history[i]
	}
	versions := s.changeReferencedVersions(ctx, tenantID, ownerID, change.VersionsJSON)
	messages := buildSelfChangeAskMessages(change.ContentJSON, versions, history, trimmed)
	answer, err := chatOnce(ctx, model, messages)
	if err != nil {
		logger.Warnf(ctx, "insight change ask: model call failed: %v", err)
		return "", apperrors.NewInternalServerError("change analysis answer failed")
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return "", apperrors.NewInternalServerError("change analysis answer is empty")
	}
	now := time.Now()
	if err := s.repo.CreateSelfChangeMessage(ctx, tenantID, ownerID, &types.InsightSelfChangeMessage{
		ID:        uuid.New().String(),
		Role:      types.InsightMessageRoleUser,
		Content:   trimmed,
		CreatedAt: now,
	}); err != nil {
		logger.Warnf(ctx, "insight change ask: persist user message failed: %v", err)
	}
	if err := s.repo.CreateSelfChangeMessage(ctx, tenantID, ownerID, &types.InsightSelfChangeMessage{
		ID:        uuid.New().String(),
		Role:      types.InsightMessageRoleAssistant,
		Content:   answer,
		CreatedAt: now.Add(time.Millisecond),
	}); err != nil {
		logger.Warnf(ctx, "insight change ask: persist answer failed: %v", err)
	}
	return answer, nil
}

// changeReferencedVersions 按版本号取本次分析引用的、当前仍存在的版本（升序）。
func (s *Service) changeReferencedVersions(
	ctx context.Context, tenantID uint64, ownerID string, raw types.JSON,
) []changeVersionInput {
	nos := decodeVersionNos(raw)
	out := make([]changeVersionInput, 0, len(nos))
	for _, no := range nos {
		row, err := s.repo.GetSelfVersionByNo(ctx, tenantID, ownerID, no)
		if err != nil {
			continue
		}
		out = append(out, changeVersionInputFromRow(row))
	}
	return out
}

// changeVersionInputFromRow 把版本行转成提示词输入。
func changeVersionInputFromRow(row *types.InsightSelfVersion) changeVersionInput {
	meta := parseSelfVersionMeta(row.MetaJSON)
	return changeVersionInput{
		VersionNo: row.VersionNo,
		CreatedAt: row.CreatedAt,
		ModelID:   row.ModelID,
		Reports:   meta.Reports,
		Docs:      meta.Docs,
		Evidenced: meta.Evidenced,
		Total:     meta.Total,
		Content:   row.ContentJSON,
	}
}

func decodeVersionNos(raw types.JSON) []int {
	if len(raw) == 0 {
		return nil
	}
	var nos []int
	if err := json.Unmarshal(raw, &nos); err != nil {
		return nil
	}
	return nos
}

// validateAskQuestion 校验追问文本非空且不超长。
func validateAskQuestion(question string) (string, error) {
	trimmed := strings.TrimSpace(question)
	if trimmed == "" {
		return "", apperrors.NewValidationError("question is required")
	}
	if utf8.RuneCountInString(trimmed) > types.InsightAskQuestionMaxRunes {
		return "", apperrors.NewValidationError("question is too long")
	}
	return trimmed, nil
}
