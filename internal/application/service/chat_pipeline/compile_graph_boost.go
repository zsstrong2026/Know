package chatpipeline

import (
	"context"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// CompileGraphBoostEnv 是编译图谱检索加权系数环境变量。
	// 默认 1.0（中性/关闭）；大于 1 时生效，例如 1.5。
	CompileGraphBoostEnv = "COMPILE_GRAPH_BOOST"
	// compileGraphNoRerankBaseScore 是缺少重排模型时为编译图谱命中建立的基准分。
	compileGraphNoRerankBaseScore = 0.5
	compileGraphBoostMinFactor    = 1.0
	compileGraphBoostMaxFactor    = 5.0
)

// CompileGraphBoostFactor 解析并校验加权系数；缺失或非法值回退中性值 1.0。
func CompileGraphBoostFactor() float64 {
	raw := strings.TrimSpace(os.Getenv(CompileGraphBoostEnv))
	if raw == "" {
		return 1.0
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= compileGraphBoostMinFactor {
		return 1.0
	}
	if v > compileGraphBoostMaxFactor {
		return compileGraphBoostMaxFactor
	}
	return v
}

// compileGraphChunkAssetIDs 汇总编译节点携带的切片 ID 到资产 ID 的映射。
func compileGraphChunkAssetIDs(graph *types.GraphData) map[string]string {
	if graph == nil {
		return nil
	}
	out := map[string]string{}
	for _, node := range graph.Node {
		if node == nil || node.SourceKind != types.CompileGraphSourceKind {
			continue
		}
		for _, chunkID := range node.Chunks {
			if chunkID == "" {
				continue
			}
			if _, exists := out[chunkID]; !exists {
				out[chunkID] = node.CompileAssetID
			}
		}
	}
	return out
}

// markCompileGraphSource 给来自编译图谱的检索结果打上来源标记。
func markCompileGraphSource(result *types.SearchResult, compileChunks map[string]string) {
	if result == nil || len(compileChunks) == 0 {
		return
	}
	assetID, ok := compileChunks[result.ID]
	if !ok {
		return
	}
	result.GraphSourceKind = types.CompileGraphSourceKind
	result.CompileAssetID = assetID
}

// inheritCompileGraphSource 在去重时把编译图谱标记继承给保留结果，避免加权丢失。
func inheritCompileGraphSource(dst, src *types.SearchResult) {
	if dst == nil || src == nil || src.GraphSourceKind != types.CompileGraphSourceKind {
		return
	}
	if dst.GraphSourceKind == "" {
		dst.GraphSourceKind = types.CompileGraphSourceKind
		dst.CompileAssetID = src.CompileAssetID
	}
}

// PluginCompileGraphBoost 在重排阶段之后对编译图谱命中做可配置加权。
// 它只修改带编译来源标记的结果，且系数为中性值 1.0 时完全跳过，保证未启用/无编译节点时行为不变。
type PluginCompileGraphBoost struct{}

// NewPluginCompileGraphBoost 创建并注册编译图谱加权插件。
func NewPluginCompileGraphBoost(eventManager *EventManager) *PluginCompileGraphBoost {
	p := &PluginCompileGraphBoost{}
	eventManager.Register(p)
	return p
}

func (p *PluginCompileGraphBoost) ActivationEvents() []types.EventType {
	return []types.EventType{types.CHUNK_RERANK}
}

func (p *PluginCompileGraphBoost) OnEvent(
	ctx context.Context, eventType types.EventType, chatManage *types.ChatManage, next func() *PluginError,
) *PluginError {
	if err := next(); err != nil {
		return err
	}
	factor := CompileGraphBoostFactor()
	if factor <= 1.0 {
		return nil
	}
	rows := chatManage.RerankResult
	hasRerank := len(rows) > 0
	if !hasRerank {
		rows = chatManage.SearchResult
	}
	if len(rows) == 0 {
		return nil
	}
	boosted := 0
	for _, row := range rows {
		if row == nil || row.GraphSourceKind != types.CompileGraphSourceKind {
			continue
		}
		original := row.Score
		if hasRerank || original > 0 {
			row.Score = original * factor
		} else {
			row.Score = math.Min(1.0, compileGraphNoRerankBaseScore*factor)
		}
		if row.Metadata == nil {
			row.Metadata = map[string]string{}
		}
		row.Metadata["compile_graph_boosted"] = "true"
		row.Metadata["compile_graph_boost_factor"] = strconv.FormatFloat(factor, 'f', 2, 64)
		row.Metadata["compile_graph_original_score"] = strconv.FormatFloat(original, 'f', 4, 64)
		boosted++
	}
	if boosted == 0 {
		logger.Debugf(ctx, "CompileGraphBoost: factor=%.2f but no compile graph hits found", factor)
		return nil
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Score != rows[j].Score {
			return rows[i].Score > rows[j].Score
		}
		return rows[i].ID < rows[j].ID
	})
	logger.Infof(ctx, "CompileGraphBoost: boosted %d compile graph chunks by %.2fx (rerank=%v)",
		boosted, factor, hasRerank)
	return nil
}
