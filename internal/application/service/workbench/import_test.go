package workbench

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type stubImportReader struct {
	result *types.ReadResult
	err    error
}

func (s *stubImportReader) Read(_ context.Context, _ *types.ReadRequest) (*types.ReadResult, error) {
	return s.result, s.err
}

func TestParseImportDocumentMarkdownPassthrough(t *testing.T) {
	svc := NewService(newStubRepo())
	result, err := svc.ParseImportDocument(newTestContext(), "方案.md", []byte("# 标题\n\n正文"))
	require.NoError(t, err)
	require.Equal(t, "方案.md", result.Name)
	require.Equal(t, "# 标题\n\n正文", result.Markdown)
	require.False(t, result.Truncated)
}

func TestParseImportDocumentRejectsUnsupportedAndEmpty(t *testing.T) {
	svc := NewService(newStubRepo())
	_, err := svc.ParseImportDocument(newTestContext(), "表格.xlsx", []byte("x"))
	require.Error(t, err)
	_, err = svc.ParseImportDocument(newTestContext(), "空.md", nil)
	require.Error(t, err)
}

func TestParseImportDocumentStripsImagesAndTruncates(t *testing.T) {
	svc := NewService(newStubRepo()).WithDocReader(&stubImportReader{
		result: &types.ReadResult{MarkdownContent: "# 标题\n![图](images/a.png)\n\n段落\n\n\n\n结尾"},
	})
	result, err := svc.ParseImportDocument(newTestContext(), "页面.html", []byte("<html></html>"))
	require.NoError(t, err)
	require.Equal(t, "# 标题\n\n段落\n\n结尾", result.Markdown)

	long := strings.Repeat("中", types.WorkbenchImportMaxMarkdownBytes/2)
	svc = NewService(newStubRepo()).WithDocReader(&stubImportReader{
		result: &types.ReadResult{MarkdownContent: long},
	})
	result, err = svc.ParseImportDocument(newTestContext(), "长文.html", []byte("<html></html>"))
	require.NoError(t, err)
	require.True(t, result.Truncated)
	require.LessOrEqual(t, len(result.Markdown), types.WorkbenchImportMaxMarkdownBytes)
	require.True(t, strings.HasPrefix(long, result.Markdown))
}
