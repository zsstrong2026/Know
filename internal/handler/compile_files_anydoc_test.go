//go:build anydoc && cgo

package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	compilesvc "github.com/Tencent/WeKnora/internal/application/service/compile"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestParseCompileFilesHTTPAnyDoc 在链接 anydoc 的构建中通过真实 multipart 上传
// 验证 DOCX / PDF 文本提取与单文件错误提示（P4-D2）。
func TestParseCompileFilesHTTPAnyDoc(t *testing.T) {
	docx, err := os.ReadFile("../application/service/compile/testdata/compile_manual.docx")
	require.NoError(t, err)
	pdf, err := os.ReadFile("../application/service/compile/testdata/compile_material.pdf")
	require.NoError(t, err)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	addFile := func(field, name string, content []byte) {
		part, err := writer.CreateFormFile(field, name)
		require.NoError(t, err)
		_, err = part.Write(content)
		require.NoError(t, err)
	}
	addFile("files", "compile_manual.docx", docx)
	addFile("files", "compile_material.pdf", pdf)
	addFile("files", "bad.exe", []byte("not allowed"))
	require.NoError(t, writer.Close())

	gin.SetMode(gin.TestMode)
	router := gin.New()
	svc := compilesvc.NewService(nil, nil, nil, nil, nil, nil, nil)
	h := NewCompileHandler(svc)
	router.POST("/api/v1/compile/files/parse", h.ParseFiles)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/compile/files/parse", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var resp types.CompileFileParseResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Len(t, resp.Files, 3)
	require.Empty(t, resp.Files[0].Error)
	require.Contains(t, resp.Files[0].Text, "Fixture Document")
	require.Empty(t, resp.Files[1].Error)
	require.Contains(t, resp.Files[1].Text, "Compile material")
	require.Contains(t, resp.Files[2].Error, "unsupported file type")
}
