package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/models/tts"
)

// 测试用 ModelService 桩：补齐 TTS 能力，统一返回未实现，避免逐个测试文件重复实现。

func (s *installModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *stubModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *rerankModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *recordingEmbeddingModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *inlineImageModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *wikiUnavailableModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *sharedChatModels) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *fakeVLMModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}

func (s *resolveVLMTestModelService) GetTTSModel(context.Context, string) (tts.TTS, error) {
	return nil, nil
}
