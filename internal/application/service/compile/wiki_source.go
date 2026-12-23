package compile

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	wikiCompileChunkRunes = 800
	wikiCompileMaxChunks  = 40
)

// compileSourceDocRefFor 生成来源文档引用：Wiki 派生文档使用 slug + 版本引用，
// 便于追溯页面版本；普通文档保持 doc:<knowledgeID>|<title> 口径。
func compileSourceDocRefFor(doc *compileSourceDoc) string {
	if doc == nil {
		return ""
	}
	if doc.WikiPage != nil && doc.KB != nil {
		title := doc.WikiPage.Title
		if title == "" {
			title = doc.WikiPage.Slug
		}
		return fmt.Sprintf("wiki:%s:%s@v%d|%s", doc.KB.ID, doc.WikiPage.Slug, doc.WikiPage.Version, title)
	}
	if doc.Knowledge != nil {
		return compileSourceDocRef(doc.Knowledge)
	}
	return ""
}

// parseCompileWikiRef 解析 wiki:<kbID>:<slug>@v<version>|<title>。
func parseCompileWikiRef(ref string) (kbID, slug string, version int, ok bool) {
	if !strings.HasPrefix(ref, "wiki:") {
		return "", "", 0, false
	}
	rest := strings.TrimPrefix(ref, "wiki:")
	body := rest
	if i := strings.IndexByte(rest, '|'); i >= 0 {
		body = rest[:i]
	}
	sep := strings.IndexByte(body, ':')
	if sep <= 0 || sep == len(body)-1 {
		return "", "", 0, false
	}
	kbID = body[:sep]
	slugPart := body[sep+1:]
	at := strings.LastIndex(slugPart, "@v")
	if at <= 0 {
		return "", "", 0, false
	}
	version, err := strconv.Atoi(slugPart[at+2:])
	if err != nil {
		return "", "", 0, false
	}
	slug = slugPart[:at]
	if kbID == "" || slug == "" {
		return "", "", 0, false
	}
	return kbID, slug, version, true
}

// wikiPageMatchesScope 判断 Wiki 页面是否命中来源范围：支持精确 slug、slug 目录前缀、
// 以及分类目录路径（CategoryPath）精确匹配 / 前缀匹配。
func wikiPageMatchesScope(page *types.WikiPage, scopeID string) bool {
	if page == nil {
		return false
	}
	scope := strings.Trim(strings.TrimSpace(scopeID), "/")
	if scope == "" {
		return false
	}
	slug := strings.Trim(strings.TrimSpace(page.Slug), "/")
	if slug == scope || strings.HasPrefix(slug, scope+"/") {
		return true
	}
	if len(page.CategoryPath) > 0 {
		cat := strings.Join([]string(page.CategoryPath), "/")
		if cat == scope || strings.HasPrefix(cat, scope+"/") {
			return true
		}
	}
	return false
}

// buildWikiCompileChunks 把 Wiki 页面正文切分为确定性虚拟切片（wp-<pageID>-<n>），
// 作为编译抽取的段落级证据；页面无正文时退化为摘要 / 标题。
func buildWikiCompileChunks(page *types.WikiPage) []*types.Chunk {
	if page == nil {
		return nil
	}
	content := strings.TrimSpace(page.Content)
	if content == "" {
		content = strings.TrimSpace(page.Summary)
	}
	if content == "" {
		content = strings.TrimSpace(page.Title)
	}
	if content == "" {
		return nil
	}
	paragraphs := splitWikiCompileParagraphs(content, wikiCompileChunkRunes)
	syntheticID := "wiki:" + page.ID
	out := make([]*types.Chunk, 0, len(paragraphs))
	now := time.Now()
	for i, paragraph := range paragraphs {
		if i >= wikiCompileMaxChunks {
			break
		}
		out = append(out, &types.Chunk{
			ID:              fmt.Sprintf("wp-%s-%d", page.ID, i),
			TenantID:        page.TenantID,
			KnowledgeID:     syntheticID,
			KnowledgeBaseID: page.KnowledgeBaseID,
			Content:         paragraph,
			ChunkIndex:      i,
			ChunkType:       types.ChunkTypeWikiPage,
			IsEnabled:       true,
			CreatedAt:       now,
			UpdatedAt:       now,
		})
	}
	return out
}

func splitWikiCompileParagraphs(content string, maxRunes int) []string {
	var out []string
	var current strings.Builder
	flush := func() {
		text := strings.TrimSpace(current.String())
		if text != "" {
			out = append(out, text)
		}
		current.Reset()
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if current.Len() > 0 && len([]rune(current.String()))+len([]rune(line))+1 > maxRunes {
			flush()
		}
		if current.Len() > 0 {
			current.WriteString("\n")
		}
		current.WriteString(line)
	}
	flush()
	return out
}

// newWikiCompileSourceDoc 构造 Wiki 派生来源文档：保留合成 Knowledge 以复用 Plan / Build 流程，
// 同时携带页面与虚拟切片，证据引用指向页面 slug 与版本。
func newWikiCompileSourceDoc(kb *types.KnowledgeBase, page *types.WikiPage) *compileSourceDoc {
	knowledge := &types.Knowledge{
		ID:              "wiki:" + page.ID,
		TenantID:        page.TenantID,
		KnowledgeBaseID: kb.ID,
		Type:            "wiki_page",
		Title:           page.Title,
		FileName:        page.Slug,
		CreatedAt:       page.CreatedAt,
		UpdatedAt:       page.UpdatedAt,
	}
	return &compileSourceDoc{
		Knowledge:  knowledge,
		KB:         kb,
		WikiPage:   page,
		WikiChunks: buildWikiCompileChunks(page),
	}
}

// resolveWikiSourceDocs 解析 wiki 来源范围（slug / 目录）对应的 Wiki 页面。
func (s *Service) resolveWikiSourceDocs(
	ctx context.Context, kb *types.KnowledgeBase, source *types.CompileSource,
	seen map[string]struct{},
) ([]*compileSourceDoc, error) {
	if s.wikiRepo == nil || kb == nil || source == nil {
		return nil, nil
	}
	if !kb.IsWikiEnabled() {
		return nil, nil
	}
	pages, err := s.wikiRepo.ListAllPages(ctx, kb.ID)
	if err != nil {
		return nil, err
	}
	scopes := make([]string, 0, len(source.ScopeIDs))
	for _, id := range source.ScopeIDs {
		if id = strings.TrimSpace(id); id != "" {
			scopes = append(scopes, id)
		}
	}
	out := make([]*compileSourceDoc, 0)
	for _, page := range pages {
		if page == nil || page.ID == "" || page.Status == types.WikiPageStatusArchived {
			continue
		}
		matched := false
		for _, scope := range scopes {
			if wikiPageMatchesScope(page, scope) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		syntheticID := "wiki:" + page.ID
		if _, ok := seen[syntheticID]; ok {
			continue
		}
		seen[syntheticID] = struct{}{}
		out = append(out, newWikiCompileSourceDoc(kb, page))
		if len(out) >= compileMaxSourceDocs {
			break
		}
	}
	return out, nil
}

// loadSourceDocChunks 加载来源文档切片：Wiki 派生文档直接使用虚拟段落切片，普通文档读取知识库切片。
func (s *Service) loadSourceDocChunks(ctx context.Context, doc *compileSourceDoc) ([]*types.Chunk, error) {
	if doc == nil {
		return nil, nil
	}
	if doc.WikiPage != nil {
		if len(doc.WikiChunks) > 0 {
			return doc.WikiChunks, nil
		}
		return buildWikiCompileChunks(doc.WikiPage), nil
	}
	if doc.Knowledge == nil {
		return nil, nil
	}
	return s.loadDocChunks(ctx, doc.Knowledge.ID)
}
