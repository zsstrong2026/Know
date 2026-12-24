package sop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// fakeJudgeModel 固定返回一段正文，用来覆盖提示词与解析路径。
type fakeJudgeModel struct {
	reply string
	err   error
}

func (f *fakeJudgeModel) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &types.ChatResponse{Content: f.reply}, nil
}

func (f *fakeJudgeModel) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeJudgeModel) GetModelName() string { return "fake" }
func (f *fakeJudgeModel) GetModelID() string   { return "fake-id" }

type fakeModelService struct {
	models []*types.Model
	chat   chat.Chat
	err    error
}

func (f *fakeModelService) ListModels(context.Context) ([]*types.Model, error) {
	return f.models, f.err
}

func (f *fakeModelService) GetChatModel(context.Context, string) (chat.Chat, error) {
	return f.chat, f.err
}

func newJudgeService(reply string) *ContentJudgeService {
	return NewContentJudgeService(ContentJudgeDeps{Models: &fakeModelService{
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA, IsDefault: true}},
		chat:   &fakeJudgeModel{reply: reply},
	}})
}

func judgeReq() engine.ContentJudgeRequest {
	return engine.ContentJudgeRequest{
		NodeName:   "分析步骤",
		TaskPrompt: "读完上游分析，写出实施方案",
		Criteria:   []string{"报告需给出至少 3 个可执行建议", "须说明风险"},
		Samples: []engine.ContentSample{
			{Name: "报告", Path: "out/n1/report.md", MediaType: types.SopMediaMarkdown, Text: "# 结论"},
		},
	}
}

func TestContentJudgeAllPass(t *testing.T) {
	svc := newJudgeService(`[{"index":1,"pass":true},{"index":2,"pass":true,"reason":"已说明"}]`)
	got, err := svc.Judge(context.Background(), judgeReq())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.Pass || len(got.Failures) != 0 {
		t.Fatalf("期望全部通过，实际 %+v", got)
	}
}

func TestContentJudgeFailuresCarryCriterion(t *testing.T) {
	svc := newJudgeService("```json\n[{\"index\":1,\"pass\":false,\"reason\":\"只给了 1 个建议\"},{\"index\":2,\"pass\":true}]\n```")
	got, err := svc.Judge(context.Background(), judgeReq())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Pass {
		t.Fatal("有失败条目时不应判通过")
	}
	if len(got.Failures) != 1 {
		t.Fatalf("失败条目数 = %d, want 1: %v", len(got.Failures), got.Failures)
	}
	if !strings.Contains(got.Failures[0], "至少 3 个可执行建议") || !strings.Contains(got.Failures[0], "只给了 1 个建议") {
		t.Fatalf("返工意见应包含判据原文与理由，实际 %q", got.Failures[0])
	}
}

func TestContentJudgeToleratesProseAroundJSON(t *testing.T) {
	svc := newJudgeService("审核结果如下：[{\"index\":1,\"pass\":true},{\"index\":2,\"pass\":true}] 以上。")
	got, err := svc.Judge(context.Background(), judgeReq())
	if err != nil {
		t.Fatalf("夹带说明文字应能解析: %v", err)
	}
	if !got.Pass {
		t.Fatalf("期望通过，实际 %+v", got)
	}
}

func TestContentJudgeItemCountMismatchIsError(t *testing.T) {
	svc := newJudgeService(`[{"index":1,"pass":true}]`)
	if _, err := svc.Judge(context.Background(), judgeReq()); err == nil {
		t.Fatal("条目数与判据数不一致时应返回错误（引擎侧放行）")
	}
}

func TestContentJudgeModelErrorPropagates(t *testing.T) {
	svc := NewContentJudgeService(ContentJudgeDeps{Models: &fakeModelService{
		models: []*types.Model{{ID: "m1", Type: types.ModelTypeKnowledgeQA, IsDefault: true}},
		chat:   &fakeJudgeModel{err: errors.New("quota exceeded")},
	}})
	if _, err := svc.Judge(context.Background(), judgeReq()); err == nil {
		t.Fatal("模型调用失败应向上返回错误")
	}
}

func TestContentJudgeNoModelFallsThrough(t *testing.T) {
	svc := NewContentJudgeService(ContentJudgeDeps{Models: &fakeModelService{}})
	if _, err := svc.Judge(context.Background(), judgeReq()); err == nil {
		t.Fatal("没有可用模型时应返回错误，由引擎放行")
	}
}

// 没有判据或没有样本时直接通过，不调用模型。
func TestContentJudgeSkipsWithoutCriteriaOrSamples(t *testing.T) {
	svc := newJudgeService("should-not-be-called")
	req := judgeReq()
	req.Criteria = nil
	got, err := svc.Judge(context.Background(), req)
	if err != nil || !got.Pass {
		t.Fatalf("无判据应直接通过，实际 %+v / %v", got, err)
	}
	req = judgeReq()
	req.Samples = nil
	got, err = svc.Judge(context.Background(), req)
	if err != nil || !got.Pass {
		t.Fatalf("无样本应直接通过，实际 %+v / %v", got, err)
	}
}
