// sop_item_artifacts.go 定时事项产物总览：按执行轮次分组列出产物，并支持整份/单轮打包。
package handler

import (
	"archive/zip"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/sop"
	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/types"
)

// 打包上限：一次最多回看 500 轮，避免一台机器上把历史产物全塞进内存流。
const sopArtifactArchiveMaxRuns = 500

// GetItemArtifacts 定时事项产物总览（?scope=ok|all&limit&offset&node_id&ext&keyword）。
func (h *SOPHandler) GetItemArtifacts(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.items == nil {
		return
	}
	overview, err := h.items.ArtifactOverview(
		c.Request.Context(), tenantID, c.Param("id"),
		c.Query("scope"),
		atoiOr(c.Query("limit"), 20), atoiOr(c.Query("offset"), 0),
		c.Query("node_id"), c.Query("ext"), c.Query("keyword"),
	)
	if err != nil {
		sopFail(c, err, "事项不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": overview})
}

// ArchiveItemArtifacts 导出该事项某口径下的全部产物（zip，按「第N次/节点/文件」分目录）。
func (h *SOPHandler) ArchiveItemArtifacts(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.items == nil {
		return
	}
	groups, err := h.collectItemArtifactGroups(c, tenantID, c.Param("id"), c.Query("scope"))
	if err != nil {
		sopFail(c, err, "事项不存在")
		return
	}
	sopWriteZip(c, "sop-artifacts.zip", groups)
}

// ArchiveRunArtifacts 导出单轮产物（zip，按「节点/文件」分目录）。
func (h *SOPHandler) ArchiveRunArtifacts(c *gin.Context) {
	tenantID := sopTenantID(c)
	if tenantID == 0 || h.runs == nil || h.items == nil {
		return
	}
	run, err := h.runs.GetRun(c.Request.Context(), tenantID, c.Param("id"))
	if err != nil {
		sopFail(c, err, "运行不存在")
		return
	}
	// 单轮复用总览的组装逻辑：直接按该轮产物构造一组。
	arts, err := h.runs.ListArtifacts(c.Request.Context(), tenantID, run.ID)
	if err != nil {
		sopFail(c, err, "")
		return
	}
	// 节点名按快照回填，否则 zip 目录会全是「未命名节点」。
	nodeNames := make(map[string]string, len(run.WorkflowSnapshot.Nodes))
	for i := range run.WorkflowSnapshot.Nodes {
		n := &run.WorkflowSnapshot.Nodes[i]
		if n.Name != "" {
			nodeNames[n.ID] = n.Name
		}
	}
	groups := []sop.SopItemArtifactRun{{
		RunID: run.ID, Seq: 0, Status: run.Status, TriggerKind: run.TriggerKind,
		WorkspaceDir: run.WorkspaceDir,
		Artifacts:    make([]sop.SopItemArtifact, 0, len(arts)),
	}}
	for i := range arts {
		groups[0].Artifacts = append(groups[0].Artifacts, sop.SopItemArtifact{
			ID: arts[i].ID, NodeID: arts[i].NodeID, NodeName: nodeNames[arts[i].NodeID],
			Name: arts[i].Name, Path: arts[i].Path, Size: arts[i].Size,
		})
	}
	sopWriteZip(c, fmt.Sprintf("sop-run-%s.zip", run.ID), groups)
}

// collectItemArtifactGroups 逐页取号直到取完（上限 sopArtifactArchiveMaxRuns 轮）。
func (h *SOPHandler) collectItemArtifactGroups(
	c *gin.Context, tenantID uint64, itemID, scope string,
) ([]sop.SopItemArtifactRun, error) {
	const pageSize = 100
	groups := make([]sop.SopItemArtifactRun, 0, pageSize)
	for offset := 0; offset < sopArtifactArchiveMaxRuns; offset += pageSize {
		overview, err := h.items.ArtifactOverview(
			c.Request.Context(), tenantID, itemID, scope, pageSize, offset, "", "", "",
		)
		if err != nil {
			return nil, err
		}
		groups = append(groups, overview.Runs...)
		if !overview.HasMore || len(overview.Runs) == 0 {
			break
		}
	}
	return groups, nil
}

// sopWriteZip 把若干轮产物流式写进响应。
//
// 缺失文件（工作区被清理）直接跳过：宁可少一个文件也不要整包 500，
// 前端只需保证「点得开」。
func sopWriteZip(c *gin.Context, filename string, groups []sop.SopItemArtifactRun) {
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	zw := zip.NewWriter(c.Writer)
	defer zw.Close()
	used := map[string]int{}
	for gi := range groups {
		g := &groups[gi]
		dir := "全部产物"
		if g.Seq > 0 {
			dir = fmt.Sprintf("第%d次", g.Seq)
		}
		for ai := range g.Artifacts {
			sopZipOne(zw, g.WorkspaceDir, dir, &g.Artifacts[ai], used)
		}
	}
}

// sopZipOne 写入单个产物：同名冲突时追加序号，避免覆盖。
func sopZipOne(
	zw *zip.Writer, workspaceDir, dir string, art *sop.SopItemArtifact, used map[string]int,
) {
	if art.Path == "" {
		return
	}
	ws := &engine.Workspace{Root: strings.TrimSpace(workspaceDir)}
	full, err := engine.SafeWorkspacePath(ws, filepath.ToSlash(art.Path))
	if err != nil {
		return
	}
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return
	}
	entry := path.Join(dir, sopZipSegment(art.NodeName), path.Base(art.Path))
	if n := used[entry]; n > 0 {
		ext := path.Ext(entry)
		entry = fmt.Sprintf("%s(%d)%s", strings.TrimSuffix(entry, ext), n+1, ext)
	}
	used[entry]++
	w, err := zw.Create(entry)
	if err != nil {
		return
	}
	f, err := os.Open(full)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteTo(w)
}

// sopZipSegment 清洗 zip 内目录名：去掉路径分隔符与 Windows 非法字符。
func sopZipSegment(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "未命名节点"
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return '_'
		}
		return r
	}, name)
}

// 显式引用 types，避免该文件未来去掉唯一使用时编译告警。
var _ = types.SopRunSucceeded
