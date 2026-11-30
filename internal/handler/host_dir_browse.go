package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
)

// hostDirListLimit 单次返回的子目录上限：超大目录（如容器根、家目录）只截断
// 不报错，用户仍可通过手输路径继续下钻。
const hostDirListLimit = 500

// HostDirEntry 目录浏览器中的一条子目录。
type HostDirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// HostDirListing 目录浏览结果：当前目录、上级目录与子目录清单。
type HostDirListing struct {
	Path      string         `json:"path"`
	Parent    string         `json:"parent"`
	Dirs      []HostDirEntry `json:"dirs"`
	Truncated bool           `json:"truncated"`
}

// ListHostDirs 列出服务端可见的子目录，供前端「选择文件夹」弹窗使用。
//
// 浏览器版（Docker/Web）无法打开本机资源管理器，原生选择器只在桌面版可用，
// 因此用服务端列举兜底。只返回目录、不返回文件内容，避免把文件系统整体暴露。
func (*SystemHandler) ListHostDirs(c *gin.Context) {
	raw := strings.TrimSpace(c.Query("path"))
	if raw == "" {
		raw = defaultHostDirStart()
	}
	if !filepath.IsAbs(raw) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   gin.H{"message": "path must be absolute"},
		})
		return
	}
	dir := filepath.Clean(raw)
	entries, err := os.ReadDir(dir)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   gin.H{"message": err.Error()},
		})
		return
	}

	listing := HostDirListing{
		Path:   filepath.ToSlash(dir),
		Parent: hostDirParent(dir),
		Dirs:   make([]HostDirEntry, 0, len(entries)),
	}
	for _, entry := range entries {
		// 符号链接可能是环或指向不可控位置，直接跳过
		if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			continue
		}
		listing.Dirs = append(listing.Dirs, HostDirEntry{
			Name: entry.Name(),
			Path: filepath.ToSlash(filepath.Join(dir, entry.Name())),
		})
	}
	sort.Slice(listing.Dirs, func(i, j int) bool {
		return strings.ToLower(listing.Dirs[i].Name) < strings.ToLower(listing.Dirs[j].Name)
	})
	if len(listing.Dirs) > hostDirListLimit {
		listing.Dirs = listing.Dirs[:hostDirListLimit]
		listing.Truncated = true
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "success", "data": listing})
}

// defaultHostDirStart 给出目录浏览的默认起点：容器内优先宿主机挂载根
// （Docker Desktop 把宿主盘挂在 /run/desktop/mnt/host），没有挂载时从容器根开始，
// 桌面版则回落到家目录。
func defaultHostDirStart() string {
	for _, candidate := range []string{"/run/desktop/mnt/host", "/host"} {
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
	}
	// /.dockerenv 是容器内运行的标志：此时家目录通常为空，从根开始更可用
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return string(filepath.Separator)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return string(filepath.Separator)
}

// hostDirParent 返回上级目录；已到根（无处可上）时返回空串。
func hostDirParent(dir string) string {
	parent := filepath.Dir(dir)
	if parent == dir {
		return ""
	}
	return filepath.ToSlash(parent)
}
