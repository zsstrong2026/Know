//go:build anydoc && cgo

package compile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// TestParseCompileFilesRealDocuments 在链接 anydoc 的构建中校验真实 DOCX / PDF 样本解析结果。
func TestParseCompileFilesRealDocuments(t *testing.T) {
	svc := &Service{}
	ctx := p2cCtx()
	docx, err := os.ReadFile(filepath.Join("testdata", "compile_manual.docx"))
	require.NoError(t, err)
	pdf, err := os.ReadFile(filepath.Join("testdata", "compile_material.pdf"))
	require.NoError(t, err)

	resp, err := svc.ParseCompileFiles(ctx, []*types.CompileUploadFile{
		{Name: "compile_manual.docx", Content: docx},
		{Name: "compile_material.pdf", Content: pdf},
	})
	require.NoError(t, err)
	require.Len(t, resp.Files, 2)

	require.Empty(t, resp.Files[0].Error)
	require.Equal(t, "text", resp.Files[0].Kind)
	require.Contains(t, resp.Files[0].Text, "Fixture Document")
	require.Contains(t, resp.Files[0].Text, "Plain paragraph")

	require.Empty(t, resp.Files[1].Error)
	require.Equal(t, "text", resp.Files[1].Kind)
	require.Contains(t, resp.Files[1].Text, "Compile material")
	require.Contains(t, resp.Files[1].Text, "Product A price 100 CNY")
}
