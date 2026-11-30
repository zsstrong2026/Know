package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// listDirs 调用 ListHostDirs 并把响应解析成 HostDirListing。
func listDirs(t *testing.T, path string) (int, HostDirListing) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	url := "/api/v1/system/host-dirs"
	if path != "" {
		url += "?path=" + path
	}
	c.Request = httptest.NewRequest(http.MethodGet, url, nil)
	(&SystemHandler{}).ListHostDirs(c)

	var body struct {
		Data HostDirListing `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body.Data
}

func TestListHostDirsReturnsOnlyDirectories(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "alpha"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "beta"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644))

	code, listing := listDirs(t, filepath.ToSlash(root))
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, filepath.ToSlash(root), listing.Path)
	require.Equal(t, []string{"alpha", "beta"}, []string{listing.Dirs[0].Name, listing.Dirs[1].Name})
	require.NotEmpty(t, listing.Parent)
}

func TestListHostDirsRejectsRelativeAndMissingPath(t *testing.T) {
	code, _ := listDirs(t, "relative/path")
	require.Equal(t, http.StatusBadRequest, code)

	missing := filepath.ToSlash(filepath.Join(t.TempDir(), "not-exist"))
	code, _ = listDirs(t, missing)
	require.Equal(t, http.StatusBadRequest, code)
}

func TestHostDirParentStopsAtRoot(t *testing.T) {
	root := filepath.VolumeName(os.TempDir()) + string(filepath.Separator)
	require.Empty(t, hostDirParent(root))
	require.NotEmpty(t, hostDirParent(filepath.Join(root, "a")))
}
