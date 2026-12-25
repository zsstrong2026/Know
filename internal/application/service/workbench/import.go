package workbench

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/docparser"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 导入资料支持的格式：可转换为 Markdown 并在前端生成可在线编辑的墨匣文档。
var workbenchImportExtensions = map[string]struct{}{
	"docx":     {},
	"md":       {},
	"markdown": {},
	"txt":      {},
	"html":     {},
	"htm":      {},
	"pdf":      {},
}

// 文档里的图片引用在墨匣中无法解析成可访问的地址，解析时直接移除，避免正文出现坏链接。
var (
	markdownImagePattern = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	htmlImagePattern     = regexp.MustCompile(`(?i)<img[^>]*>`)
)

// WithDocReader 注入文档解析客户端，返回自身便于链式装配。
//
// 不注入时导入解析返回 503，与 WithAssetStore 的取舍一致：
// 其余端点不受影响。
func (s *Service) WithDocReader(reader interfaces.DocReader) *Service {
	s.docReader = reader
	return s
}

// ParseImportDocument 把上传的文件解析成 Markdown。
//
// 服务端只做「文件 → Markdown」这一步：Y.Doc 由前端按既有离屏会话生成，
// 遵守「服务端不生成 Y.Doc」的硬约束。
func (s *Service) ParseImportDocument(
	ctx context.Context, fileName string, data []byte,
) (*types.WorkbenchImportParseResult, error) {
	if _, _, err := callerScope(ctx); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(filepath.Base(strings.ReplaceAll(fileName, "\\", "/")))
	if name == "" || name == "." {
		return nil, apperrors.NewBadRequestError("file name is required")
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if _, ok := workbenchImportExtensions[ext]; !ok {
		return nil, apperrors.NewBadRequestError("unsupported file type: " + ext)
	}
	if len(data) == 0 {
		return nil, apperrors.NewBadRequestError("file is empty")
	}

	engine := types.DefaultParserEngine(ext)
	reader, err := docparser.NewReader(ctx, engine, ext, false, docparser.ReaderDeps{
		Remote: s.docReader,
	})
	if err != nil {
		logger.Warnf(ctx, "workbench import: no parser available for %q: %v", name, err)
		return nil, apperrors.NewServiceUnavailableError("document parsing service is not available")
	}
	if connected, ok := reader.(interface{ IsConnected() bool }); ok && !connected.IsConnected() {
		return nil, apperrors.NewServiceUnavailableError("document parsing service is not connected")
	}
	result, err := reader.Read(ctx, &types.ReadRequest{
		FileContent:  data,
		FileName:     name,
		FileType:     ext,
		ParserEngine: engine,
	})
	if err != nil {
		logger.Warnf(ctx, "workbench import: parse %q failed: %v", name, err)
		return nil, apperrors.NewBadRequestError("failed to parse document").WithDetails(err.Error())
	}
	markdown := ""
	if result != nil {
		markdown = strings.TrimSpace(result.MarkdownContent)
	}
	markdown = stripImportImages(markdown)
	if markdown == "" {
		return nil, apperrors.NewBadRequestError("no extractable text in file")
	}

	truncated := false
	if len(markdown) > types.WorkbenchImportMaxMarkdownBytes {
		markdown = truncateImportMarkdown(markdown, types.WorkbenchImportMaxMarkdownBytes)
		truncated = true
	}
	return &types.WorkbenchImportParseResult{
		Name:      name,
		Markdown:  markdown,
		Truncated: truncated,
	}, nil
}

// stripImportImages 移除 Markdown/HTML 图片引用并整理多余空行。
func stripImportImages(markdown string) string {
	if markdown == "" {
		return ""
	}
	cleaned := markdownImagePattern.ReplaceAllString(markdown, "")
	cleaned = htmlImagePattern.ReplaceAllString(cleaned, "")
	lines := strings.Split(cleaned, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t\r")
		if strings.TrimSpace(trimmed) == "" {
			blank++
			if blank > 1 {
				continue
			}
			out = append(out, "")
			continue
		}
		blank = 0
		out = append(out, trimmed)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// truncateImportMarkdown 按字节上限截断，优先切在换行处且不破坏 UTF-8 字符。
func truncateImportMarkdown(markdown string, maxBytes int) string {
	if len(markdown) <= maxBytes {
		return markdown
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(markdown[cut]) {
		cut--
	}
	head := markdown[:cut]
	// 尽量保留完整段落：切点落在后半段时回退到最后一个换行。
	if index := strings.LastIndex(head, "\n"); index > maxBytes/2 {
		head = head[:index]
	}
	return strings.TrimRight(head, "\n \t")
}
