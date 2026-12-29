package insight

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

func mustSelfContent(t *testing.T, layers []map[string]interface{}) types.JSON {
	t.Helper()
	raw, err := json.Marshal(map[string]interface{}{
		"portrait": "画像",
		"layers":   layers,
	})
	if err != nil {
		t.Fatalf("marshal content: %v", err)
	}
	return types.JSON(raw)
}

func selfLayer(no int, name string, dims ...map[string]string) map[string]interface{} {
	list := make([]map[string]string, 0, len(dims))
	list = append(list, dims...)
	return map[string]interface{}{"no": no, "name": name, "dims": list}
}

// 变化摘要：首次有证据、维度覆盖变化、报告/文档增量都要写出来。
func TestBuildSelfDelta(t *testing.T) {
	prevContent := mustSelfContent(t, []map[string]interface{}{
		selfLayer(1, "内核层",
			map[string]string{"name": "A", "status": "evidence"},
			map[string]string{"name": "B", "status": "blank"},
		),
	})
	curContent := mustSelfContent(t, []map[string]interface{}{
		selfLayer(1, "内核层",
			map[string]string{"name": "A", "status": "evidence"},
			map[string]string{"name": "B", "status": "evidence"},
		),
	})
	prevMeta := types.InsightSelfVersionMeta{Reports: 1, Docs: 10, Evidenced: 1}
	curMeta := types.InsightSelfVersionMeta{Reports: 2, Docs: 20, Evidenced: 2}
	prev := &types.InsightSelfVersion{VersionNo: 3, ContentJSON: prevContent}

	delta, changed := buildSelfDelta(prev, prevMeta, curContent, curMeta)
	if !changed {
		t.Fatal("delta should report changed when new evidence appears")
	}
	for _, want := range []string{"较第 3 版", "L1「B」首次有证据", "维度覆盖 +1（1 → 2）", "新增 1 份报告、10 篇文档"} {
		if !strings.Contains(delta, want) {
			t.Fatalf("delta = %q, want contain %q", delta, want)
		}
	}
}

// 变化矩阵：首次出现 / 正在松动 / 基本没变三类计数与变化列判断。
func TestComputeChangeStructureCounts(t *testing.T) {
	v1 := mustSelfContent(t, []map[string]interface{}{
		selfLayer(1, "内核层",
			map[string]string{"name": "A", "status": "evidence"},
			map[string]string{"name": "B", "status": "blank"},
			map[string]string{"name": "D", "status": "partial"},
		),
		selfLayer(2, "动力层", map[string]string{"name": "C", "status": "partial"}),
	})
	v2 := mustSelfContent(t, []map[string]interface{}{
		selfLayer(1, "内核层",
			map[string]string{"name": "A", "status": "evidence"},
			map[string]string{"name": "B", "status": "evidence"},
			map[string]string{"name": "D", "status": "partial"},
		),
		selfLayer(2, "动力层", map[string]string{"name": "C", "status": "partial"}),
	})
	v3 := mustSelfContent(t, []map[string]interface{}{
		selfLayer(1, "内核层",
			map[string]string{"name": "A", "status": "evidence"},
			map[string]string{"name": "B", "status": "evidence"},
			map[string]string{"name": "D", "status": "partial"},
		),
		selfLayer(2, "动力层", map[string]string{"name": "C", "status": "evidence"}),
	})
	now := time.Now()
	inputs := []changeVersionInput{
		{VersionNo: 1, CreatedAt: now, Content: v1},
		{VersionNo: 2, CreatedAt: now, Content: v2},
		{VersionNo: 3, CreatedAt: now, Content: v3},
	}
	structure := computeChangeStructure(inputs)
	if structure.TotalDims != 4 {
		t.Fatalf("total dims = %d, want 4", structure.TotalDims)
	}
	if structure.NewCount != 1 {
		t.Fatalf("new count = %d, want 1", structure.NewCount)
	}
	if structure.LooseningCount != 1 {
		t.Fatalf("loosening count = %d, want 1", structure.LooseningCount)
	}
	if structure.SteadyCount != 2 {
		t.Fatalf("steady count = %d, want 2", structure.SteadyCount)
	}
	if len(structure.Layers) != 2 || len(structure.Layers[0].Dims) != 3 {
		t.Fatalf("unexpected layer matrix: %+v", structure.Layers)
	}
	dimB := structure.Layers[0].Dims[1]
	if dimB.ChangeKind != "new" || !strings.Contains(dimB.Change, "第 2 版") {
		t.Fatalf("dim B change = %q / %q, want new at v2", dimB.ChangeKind, dimB.Change)
	}
	if dimB.Cells[0] != "blank" || dimB.Cells[1] != "ok" {
		t.Fatalf("dim B cells = %v, want [blank ok ok]", dimB.Cells)
	}
	if structure.Layers[0].EvidencedFrom != 2 || structure.Layers[0].EvidencedTo != 3 {
		t.Fatalf("layer1 coverage %d → %d, want 2 → 3",
			structure.Layers[0].EvidencedFrom, structure.Layers[0].EvidencedTo)
	}
}
