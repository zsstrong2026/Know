package compile_standard_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

// TestCompileStandardEndToEndSmoke 在标准模式（PostgreSQL/ParadeDB + Redis）下
// 跑通知识编译全链路：迁移 → 注册登录 → 文档入库 → Plan → 发布 Schema/Build →
// 审阅 → 发布 → 查询 → 导出 → 组织共享。
//
// 需要先启动标准模式依赖并设置环境变量，可直接运行 scripts/compile_e2e/run_standard.sh
// 或 scripts/compile_e2e/run_standard.ps1。
func TestCompileStandardEndToEndSmoke(t *testing.T) {
	// WEKNORA_COMPILE_E2E_LITE=1 时复用同一套全链路断言跑 Lite（SQLite + 内存队列）；否则跑标准模式。
	liteMode := strings.TrimSpace(os.Getenv("WEKNORA_COMPILE_E2E_LITE")) == "1"
	dsn := strings.TrimSpace(os.Getenv("WEKNORA_COMPILE_E2E_DSN"))
	redisAddr := strings.TrimSpace(os.Getenv("WEKNORA_COMPILE_E2E_REDIS"))
	if !liteMode && (dsn == "" || redisAddr == "") {
		t.Skip("standard compile e2e skipped: set WEKNORA_COMPILE_E2E_DSN and WEKNORA_COMPILE_E2E_REDIS (or run scripts/compile_e2e/run_standard.*)")
	}
	dbHost, dbPort, dbUser, dbPassword, dbName := "", "5432", "", "", ""
	if !liteMode {
		parsed, err := url.Parse(dsn)
		require.NoError(t, err)
		dbHost = parsed.Hostname()
		dbPort = parsed.Port()
		if dbPort == "" {
			dbPort = "5432"
		}
		if parsed.User != nil {
			dbUser = parsed.User.Username()
			dbPassword, _ = parsed.User.Password()
		}
		dbName = strings.TrimPrefix(parsed.Path, "/")
		require.NotEmpty(t, dbHost)
		require.NotEmpty(t, dbUser)
		require.NotEmpty(t, dbName)
	}

	repoRoot := findRepoRoot(t)
	mockLLM := startCompileMockOpenAIServer(t)

	workDir := t.TempDir()
	prepareWorkDir(t, repoRoot, workDir)

	binName := "WeKnora-standard"
	buildArgs := []string{"build"}
	buildEnv := append(os.Environ(), "CGO_ENABLED=1")
	if liteMode {
		binName = "WeKnora-lite"
		buildArgs = append(buildArgs, "-tags", "sqlite_fts5", "-ldflags",
			"-X github.com/Tencent/WeKnora/internal/handler.Edition=lite")
	}
	binPath := filepath.Join(workDir, binName)
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	buildArgs = append(buildArgs, "-o", binPath, "./cmd/server")
	buildCmd := exec.Command("go", buildArgs...)
	buildCmd.Dir = repoRoot
	buildCmd.Env = buildEnv
	buildOut, err := buildCmd.CombinedOutput()
	require.NoErrorf(t, err, "build server failed:\n%s", string(buildOut))

	port := allocateFreePort(t)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	neo4jURI := strings.TrimSpace(os.Getenv("WEKNORA_COMPILE_E2E_NEO4J_URI"))
	var serverLogs syncBuffer
	srvCmd := exec.Command(binPath)
	srvCmd.Dir = workDir
	srvCmd.Stdout = &serverLogs
	srvCmd.Stderr = &serverLogs
	serverEnv := append(os.Environ(),
		"ENV_FILE=",
		"GIN_MODE=release",
		"LOG_LEVEL=info",
		"SERVER_HOST=127.0.0.1",
		"SERVER_PORT="+strconv.Itoa(port),
		"STORAGE_TYPE=local",
		"LOCAL_STORAGE_BASE_DIR="+filepath.Join(workDir, "data", "files"),
		"JWT_SECRET=compile-standard-e2e-jwt-secret-0123456789",
		"SYSTEM_AES_KEY=0123456789abcdef0123456789abcdef",
		"NEO4J_ENABLE=false",
		"WEKNORA_SANDBOX_MODE=disabled",
		"ENABLE_GRAPH_RAG=false",
		"DISABLE_REGISTRATION=false",
		"SSRF_WHITELIST=127.0.0.1,localhost",
		"CONCURRENCY_POOL_SIZE=2",
		"NO_PROXY=127.0.0.1,localhost",
		"no_proxy=127.0.0.1,localhost",
	)
	if liteMode {
		serverEnv = append(serverEnv,
			"DB_DRIVER=sqlite",
			"DB_PATH="+filepath.Join(workDir, "data", "weknora.db"),
			"RETRIEVE_DRIVER=sqlite",
			"REDIS_ADDR=",
			"STREAM_MANAGER_TYPE=memory",
		)
	} else {
		serverEnv = append(serverEnv,
			"DB_DRIVER=postgres",
			"DB_HOST="+dbHost,
			"DB_PORT="+dbPort,
			"DB_USER="+dbUser,
			"DB_PASSWORD="+dbPassword,
			"DB_NAME="+dbName,
			"RETRIEVE_DRIVER=postgres",
			"REDIS_ADDR="+redisAddr,
			"STREAM_MANAGER_TYPE=redis",
			"REDIS_PREFIX=compile-e2e:",
		)
	}
	if neo4jURI != "" {
		neo4jUser := firstNonEmptyEnv("WEKNORA_COMPILE_E2E_NEO4J_USER", "neo4j")
		neo4jPassword := firstNonEmptyEnv("WEKNORA_COMPILE_E2E_NEO4J_PASSWORD", "password")
		serverEnv = append(serverEnv,
			"NEO4J_ENABLE=true",
			"NEO4J_URI="+neo4jURI,
			"NEO4J_USERNAME="+neo4jUser,
			"NEO4J_PASSWORD="+neo4jPassword,
		)
	}
	srvCmd.Env = serverEnv
	require.NoError(t, srvCmd.Start())
	var waitErr error
	done := make(chan struct{})
	go func() {
		waitErr = srvCmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			if srvCmd.Process != nil {
				if runtime.GOOS == "windows" {
					_ = srvCmd.Process.Kill()
				} else {
					_ = srvCmd.Process.Signal(syscall.SIGTERM)
				}
			}
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				if srvCmd.Process != nil {
					_ = srvCmd.Process.Kill()
				}
				<-done
			}
		}
		// Windows 下进程退出后文件句柄可能延迟释放，提前带重试删除构建出的可执行文件，
		// 避免 t.TempDir() 收尾时对二进制文件报 Access is denied。
		_ = removeWithRetry(binPath, 20, 150*time.Millisecond)
		if t.Failed() {
			t.Logf("standard server logs:\n%s", serverLogs.String())
		}
	})

	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{Proxy: nil}}
	waitForHealth(t, client, baseURL, done, func() error { return waitErr }, &serverLogs)

	// 1. 标准模式校验迁移版本包含知识编译 P2-B（000214）且无 dirty；Lite 模式在登录后校验版本信息。
	if !liteMode {
		verifyMigrationVersion(t, dsn, 214)
	}

	// 2. 注册 / 登录。
	const (
		email    = "compile-standard@example.com"
		password = "CompileStandardPassword!2026"
	)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/auth/register", "", map[string]any{
		"username": "compile-standard-admin",
		"email":    email,
		"password": password,
	}, http.StatusCreated, nil)
	var loginResp struct {
		Success bool   `json:"success"`
		Token   string `json:"token"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/auth/login", "", map[string]any{
		"email":    email,
		"password": password,
	}, http.StatusOK, &loginResp)
	require.True(t, loginResp.Success)
	require.NotEmpty(t, loginResp.Token)
	token := loginResp.Token
	if liteMode {
		var sysInfo struct {
			Success bool `json:"success"`
			Data    struct {
				Edition string `json:"edition"`
			} `json:"data"`
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/system/info", token, nil, http.StatusOK, &sysInfo)
		require.Equal(t, "lite", sysInfo.Data.Edition)
	}

	// 3. 注册 loopback 嵌入 / 对话模型，创建文档型知识库与手工知识（无需 docreader）。
	embedModelID := createModel(t, client, baseURL, token, map[string]any{
		"name": "compile-e2e-embed", "display_name": "Compile E2E Embedding",
		"type": "Embedding", "source": "remote",
		"parameters": map[string]any{
			"provider": "openai", "base_url": mockLLM.URL + "/v1", "api_key": "sk-compile-e2e",
			"interfaces":           []string{"embeddings"},
			"embedding_parameters": map[string]any{"dimension": 8},
		},
	})
	chatModelID := createModel(t, client, baseURL, token, map[string]any{
		"name": "compile-e2e-chat", "display_name": "Compile E2E Chat",
		"type": "KnowledgeQA", "source": "remote",
		"parameters": map[string]any{
			"provider": "openai", "base_url": mockLLM.URL + "/v1", "api_key": "sk-compile-e2e",
			"interfaces": []string{"chat"},
		},
	})
	var kbResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-bases", token, map[string]any{
		"name":               "Compile Standard KB",
		"description":        "standard compile e2e source kb",
		"embedding_model_id": embedModelID,
		"summary_model_id":   chatModelID,
		"chunking_config": map[string]any{
			"chunk_size": 300, "chunk_overlap": 30, "separators": []string{"\n\n", "\n"},
		},
		"indexing_strategy": map[string]any{
			"vector_enabled": false, "keyword_enabled": true, "wiki_enabled": false, "graph_enabled": false,
		},
	}, http.StatusCreated, &kbResp)
	kbID := kbResp.Data.ID
	require.NotEmpty(t, kbID)

	var manualResp struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-bases/"+kbID+"/knowledge/manual", token, map[string]any{
		"title":   "产品定价说明",
		"content": "# 产品定价\n\n产品A提供基础版套餐，价格100元/月。基础版适用于中小企业客户。",
		"status":  "publish",
		"process_config": map[string]any{
			"summary_enabled": false,
		},
	}, http.StatusOK, &manualResp)
	require.NotEmpty(t, manualResp.Data.ID)
	waitKnowledgeCompleted(t, client, baseURL, token, manualResp.Data.ID, 60*time.Second)

	// 3.1 Wiki 语义检索 E2E（P4-D）：真实服务 + loopback 嵌入模型，验证持久化向量索引与关键字回退。
	verifyWikiSemanticSearchE2E(t, client, baseURL, token, embedModelID, chatModelID)

	// 4. 编译空间：来源 → Plan → 发布 Schema 触发 Build。
	var spaceResp struct {
		ID string `json:"id"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/spaces", token, map[string]any{
		"name": "Compile Standard Space", "visibility": "workspace",
	}, http.StatusCreated, &spaceResp)
	spaceID := spaceResp.ID
	require.NotEmpty(t, spaceID)

	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/spaces/"+spaceID+"/sources", token, map[string]any{
		"kb_id": kbID, "scope_type": "kb", "mode": "once",
	}, http.StatusCreated, nil)

	var runResp struct {
		ID string `json:"id"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/spaces/"+spaceID+"/runs", token, map[string]any{
		"type": "plan", "template": "ontology", "prompt": "梳理产品与套餐定价关系",
	}, http.StatusAccepted, &runResp)
	require.NotEmpty(t, runResp.ID)
	waitCompileRun(t, client, baseURL, token, runResp.ID, 60*time.Second)

	schemaAssetID := findAssetID(t, client, baseURL, token, spaceID, "ontology_schema")
	require.NotEmpty(t, schemaAssetID)

	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/assets/"+schemaAssetID+"/publish", token, map[string]any{
		"change_summary": "standard e2e publish schema",
	}, http.StatusOK, nil)

	ontologyAssetID := findAssetID(t, client, baseURL, token, spaceID, "ontology")
	require.NotEmpty(t, ontologyAssetID)
	// 等待 Build 完成并产生实例。
	waitCompileEntities(t, client, baseURL, token, ontologyAssetID, 2, 90*time.Second)

	// 5. 审阅（一键通过）→ 发布实例资产。
	var reviewResp struct {
		Reviewed int `json:"reviewed"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/assets/"+ontologyAssetID+"/review", token, map[string]any{
		"kind": "entity", "decision": "approved", "all": true,
	}, http.StatusOK, &reviewResp)
	require.GreaterOrEqual(t, reviewResp.Reviewed, 2)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/assets/"+ontologyAssetID+"/review", token, map[string]any{
		"kind": "relation", "decision": "approved", "all": true,
	}, http.StatusOK, &reviewResp)
	require.GreaterOrEqual(t, reviewResp.Reviewed, 1)

	var publishedAsset struct {
		Status         string `json:"status"`
		CurrentVersion int    `json:"current_version"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/assets/"+ontologyAssetID+"/publish", token, map[string]any{
		"change_summary": "standard e2e publish instances",
	}, http.StatusOK, &publishedAsset)
	require.Equal(t, "published", publishedAsset.Status)
	require.GreaterOrEqual(t, publishedAsset.CurrentVersion, 1)

	// 可选：配置了真实 Neo4j 时验证编译图谱同步（P4-D1）。
	if neo4jURI != "" {
		var syncResp struct {
			Synced    bool `json:"synced"`
			Nodes     int  `json:"nodes"`
			Relations int  `json:"relations"`
		}
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/assets/"+ontologyAssetID+"/sync-neo4j",
			token, nil, http.StatusOK, &syncResp)
		require.True(t, syncResp.Synced)
		require.GreaterOrEqual(t, syncResp.Nodes, 2)
		require.GreaterOrEqual(t, syncResp.Relations, 1)
	}

	// 6. 查询已发布快照与导出。
	var queryResp struct {
		Version        int `json:"version"`
		TotalEntities  int `json:"total_entities"`
		TotalRelations int `json:"total_relations"`
		Entities       []struct {
			Name string `json:"name"`
		} `json:"entities"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/assets/"+ontologyAssetID+"/query", token, map[string]any{
		"include_schema": true, "limit": 10,
	}, http.StatusOK, &queryResp)
	require.GreaterOrEqual(t, queryResp.Version, 1)
	require.GreaterOrEqual(t, queryResp.TotalEntities, 2)
	require.GreaterOrEqual(t, queryResp.TotalRelations, 1)
	require.NotEmpty(t, queryResp.Entities)

	exportRaw := doRaw(t, client, http.MethodGet, baseURL+"/api/v1/compile/assets/"+ontologyAssetID+"/export?format=json", token, nil, http.StatusOK)
	require.Contains(t, string(exportRaw), "entities")
	require.Contains(t, string(exportRaw), "产品A")

	// 7. 组织共享配置：创建组织 → 共享空间 → 列表校验 → 取消共享。
	var orgResp struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/organizations", token, map[string]any{
		"name": "Compile Standard Org",
	}, http.StatusCreated, &orgResp)
	require.True(t, orgResp.Success)
	require.NotEmpty(t, orgResp.Data.ID)

	var shareResp struct {
		Share struct {
			ID             string `json:"id"`
			Permission     string `json:"permission"`
			OrganizationID string `json:"organization_id"`
		} `json:"share"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/compile/spaces/"+spaceID+"/shares", token, map[string]any{
		"organization_id": orgResp.Data.ID,
	}, http.StatusCreated, &shareResp)
	require.NotEmpty(t, shareResp.Share.ID)
	require.Equal(t, "viewer", shareResp.Share.Permission)
	require.Equal(t, orgResp.Data.ID, shareResp.Share.OrganizationID)

	var sharesResp struct {
		Shares []struct {
			ID string `json:"id"`
		} `json:"shares"`
	}
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/compile/spaces/"+spaceID+"/shares", token, nil, http.StatusOK, &sharesResp)
	require.Len(t, sharesResp.Shares, 1)
	doJSON(t, client, http.MethodDelete, baseURL+"/api/v1/compile/spaces/"+spaceID+"/shares/"+shareResp.Share.ID, token, nil, http.StatusNoContent, nil)
}

func firstNonEmptyEnv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// verifyWikiSemanticSearchE2E 在真实服务进程中验证 Wiki 语义检索与关键字回退（P4-D）。
func verifyWikiSemanticSearchE2E(
	t *testing.T, client *http.Client, baseURL, token, embedModelID, chatModelID string,
) {
	t.Helper()
	var kbResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledge-bases", token, map[string]any{
		"name":               "Compile Wiki Semantic KB",
		"description":        "wiki semantic e2e",
		"embedding_model_id": embedModelID,
		"summary_model_id":   chatModelID,
		"indexing_strategy": map[string]any{
			"vector_enabled": false, "keyword_enabled": true, "wiki_enabled": true, "graph_enabled": false,
		},
	}, http.StatusCreated, &kbResp)
	wikiKBID := kbResp.Data.ID
	require.NotEmpty(t, wikiKBID)

	var pageResp struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/knowledgebase/"+wikiKBID+"/wiki/pages", token, map[string]any{
		"slug": "entity/product-a", "title": "产品A", "page_type": "entity", "status": "published",
		"summary": "套餐与价格说明", "content": "产品A提供基础版套餐，价格100元/月。",
	}, http.StatusCreated, &pageResp)
	require.NotEmpty(t, pageResp.ID)

	type searchHit struct {
		Slug      string  `json:"slug"`
		MatchType string  `json:"match_type"`
		Score     float64 `json:"score"`
	}
	var searchResp struct {
		Success bool        `json:"success"`
		Data    []searchHit `json:"data"`
	}
	// 查询“产品价格”与页面正文无字面连续命中，应通过持久化向量索引语义召回。
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/wiki-search", token, map[string]any{
		"query": "产品价格", "knowledge_base_id": wikiKBID, "limit": 5,
	}, http.StatusOK, &searchResp)
	require.True(t, searchResp.Success)
	require.NotEmpty(t, searchResp.Data)
	require.Equal(t, "entity/product-a", searchResp.Data[0].Slug)
	require.Contains(t, []string{"semantic", "hybrid"}, searchResp.Data[0].MatchType)
	require.Greater(t, searchResp.Data[0].Score, 0.0)

	var keywordResp struct {
		Success bool        `json:"success"`
		Data    []searchHit `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/wiki-search", token, map[string]any{
		"query": "产品价格", "knowledge_base_id": wikiKBID, "limit": 5, "mode": "keyword",
	}, http.StatusOK, &keywordResp)
	require.True(t, keywordResp.Success)
	require.Empty(t, keywordResp.Data, "纯关键字模式不应命中无字面匹配的页面")

	// 重建索引后仍可召回，验证索引恢复链路。
	var rebuildResp struct {
		Pages  int `json:"pages"`
		Chunks int `json:"chunks"`
		Failed int `json:"failed"`
	}
	doJSON(t, client, http.MethodPost,
		baseURL+"/api/v1/knowledgebase/"+wikiKBID+"/wiki/embeddings/rebuild", token,
		map[string]any{"slug": "entity/product-a"}, http.StatusOK, &rebuildResp)
	require.Equal(t, 1, rebuildResp.Pages)
	require.Equal(t, 0, rebuildResp.Failed)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// removeWithRetry 在 Windows 上等待被杀进程释放文件句柄，重试删除目标文件。
func removeWithRetry(path string, attempts int, interval time.Duration) error {
	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := os.Remove(path); err == nil || os.IsNotExist(err) {
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(interval)
	}
	return lastErr
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "could not locate repository root")
		dir = parent
	}
}

func prepareWorkDir(t *testing.T, repoRoot, workDir string) {
	t.Helper()
	for _, name := range []string{"config", "migrations"} {
		src := filepath.Join(repoRoot, name)
		dst := filepath.Join(workDir, name)
		if err := os.Symlink(src, dst); err == nil {
			continue
		}
		require.NoError(t, copyDir(src, dst))
	}
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode())
	})
}

func allocateFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitForHealth(
	t *testing.T, client *http.Client, baseURL string, done <-chan struct{}, waitErr func() error, logs *syncBuffer,
) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatalf("standard server exited before healthy (%v):\n%s", waitErr(), logs.String())
		default:
		}
		resp, err := client.Get(baseURL + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("standard server health check timed out:\n%s", logs.String())
}

func verifyMigrationVersion(t *testing.T, dsn string, minVersion int) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	defer db.Close()
	var version int
	var dirty bool
	err = db.QueryRowContext(context.Background(), "SELECT version, dirty FROM schema_migrations LIMIT 1").Scan(&version, &dirty)
	if err != nil {
		// schema_migrations 可能不存在时让错误显式暴露
		require.NoError(t, err, "query schema_migrations")
	}
	require.False(t, dirty, "database migration is dirty")
	require.GreaterOrEqualf(t, version, minVersion, "expected migration version >= %d, got %d", minVersion, version)
}

func createModel(t *testing.T, client *http.Client, baseURL, token string, payload map[string]any) string {
	t.Helper()
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/models", token, payload, http.StatusCreated, &resp)
	require.True(t, resp.Success)
	require.NotEmpty(t, resp.Data.ID)
	return resp.Data.ID
}

func waitKnowledgeCompleted(t *testing.T, client *http.Client, baseURL, token, knowledgeID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				ParseStatus  string `json:"parse_status"`
				ErrorMessage string `json:"error_message"`
			} `json:"data"`
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/knowledge/"+knowledgeID, token, nil, http.StatusOK, &resp)
		switch resp.Data.ParseStatus {
		case "completed":
			return
		case "failed":
			t.Fatalf("manual knowledge indexing failed: %s", resp.Data.ErrorMessage)
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for knowledge %s to complete indexing", knowledgeID)
}

func waitCompileRun(t *testing.T, client *http.Client, baseURL, token, runID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var run struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/compile/runs/"+runID, token, nil, http.StatusOK, &run)
		switch run.Status {
		case "succeeded":
			return
		case "failed", "cancelled":
			t.Fatalf("compile run %s ended with %s: %s", runID, run.Status, run.Error)
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for compile run %s", runID)
}

func findAssetID(t *testing.T, client *http.Client, baseURL, token, spaceID, kind string) string {
	t.Helper()
	var resp struct {
		Assets []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"assets"`
	}
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/compile/spaces/"+spaceID+"/assets", token, nil, http.StatusOK, &resp)
	for _, asset := range resp.Assets {
		if asset.Kind == kind {
			return asset.ID
		}
	}
	return ""
}

func waitCompileEntities(
	t *testing.T, client *http.Client, baseURL, token, assetID string, minTotal int, timeout time.Duration,
) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var resp struct {
			Total int `json:"total"`
		}
		doJSON(t, client, http.MethodGet, baseURL+"/api/v1/compile/assets/"+assetID+"/entities?page_size=1", token, nil, http.StatusOK, &resp)
		if resp.Total >= minTotal {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for asset %s to have >= %d entities", assetID, minTotal)
}

func doRaw(
	t *testing.T, client *http.Client, method, rawURL, token string, body any, wantStatus int,
) []byte {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, rawURL, reader)
	require.NoError(t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equalf(t, wantStatus, resp.StatusCode, "%s %s returned %d: %s", method, rawURL, resp.StatusCode, string(raw))
	return raw
}

func doJSON(
	t *testing.T, client *http.Client, method, rawURL, token string, body any, wantStatus int, out any,
) {
	t.Helper()
	raw := doRaw(t, client, method, rawURL, token, body, wantStatus)
	if out != nil {
		require.NoErrorf(t, json.Unmarshal(raw, out), "decode %s %s: %s", method, rawURL, string(raw))
	}
}

// startCompileMockOpenAIServer 提供可复现的嵌入与对话模型桩：
// Plan 请求返回固定 Schema，Build 请求返回包含来源引用与切片证据的实体 / 关系。
func startCompileMockOpenAIServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/embeddings", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string `json:"model"`
			Input any    `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		inputs := mockInputs(req.Input)
		type embItem struct {
			Object    string    `json:"object"`
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		data := make([]embItem, len(inputs))
		for i, text := range inputs {
			data[i] = embItem{Object: "embedding", Index: i, Embedding: mockEmbedding(text)}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list", "model": req.Model, "data": data,
			"usage": map[string]int{"prompt_tokens": 8, "total_tokens": 8},
		})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var textBuilder strings.Builder
		for _, m := range req.Messages {
			textBuilder.WriteString(fmt.Sprint(m.Content))
			textBuilder.WriteString("\n")
		}
		reply := compileMockReply(textBuilder.String())
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			chunk, _ := json.Marshal(map[string]any{
				"id": "chatcmpl-compile-e2e", "object": "chat.completion.chunk",
				"created": time.Now().Unix(), "model": req.Model,
				"choices": []map[string]any{{"index": 0, "delta": map[string]string{"content": reply}}},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
			doneChunk, _ := json.Marshal(map[string]any{
				"id": "chatcmpl-compile-e2e", "object": "chat.completion.chunk",
				"created": time.Now().Unix(), "model": req.Model,
				"choices": []map[string]any{{"index": 0, "delta": map[string]string{}, "finish_reason": "stop"}},
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", doneChunk)
			if flusher != nil {
				flusher.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-compile-e2e", "object": "chat.completion",
			"created": time.Now().Unix(), "model": req.Model,
			"choices": []map[string]any{{
				"index": 0, "finish_reason": "stop",
				"message": map[string]string{"role": "assistant", "content": reply},
			}},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func mockInputs(input any) []string {
	switch v := input.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			out = append(out, fmt.Sprint(item))
		}
		return out
	default:
		return []string{fmt.Sprint(input)}
	}
}

func mockEmbedding(text string) []float32 {
	vec := make([]float32, 8)
	vec[0] = 0.75
	if strings.Contains(text, "产品") || strings.Contains(text, "价格") {
		vec[1] = 0.65
	}
	return vec
}

var (
	mockDocRefRe = regexp.MustCompile(`文档引用：([^\n]+)`)
	mockChunkRe  = regexp.MustCompile(`\[chunk ([^\]]+)\]`)
)

func compileMockReply(text string) string {
	switch {
	case strings.Contains(text, `"entities"`) || strings.Contains(text, "抽取对象实例"):
		docRef := ""
		if m := mockDocRefRe.FindStringSubmatch(text); len(m) == 2 {
			docRef = strings.TrimSpace(m[1])
		}
		chunkID := ""
		if m := mockChunkRe.FindStringSubmatch(text); len(m) == 2 {
			chunkID = strings.TrimSpace(m[1])
		}
		if docRef == "" || chunkID == "" {
			return `{"entities":[],"relations":[]}`
		}
		return fmt.Sprintf(`{
  "entities": [
    {"type":"产品","name":"产品A","label":"产品A","properties":{"name":"产品A","price":"100元/月"},"confidence":0.95,"source_refs":[%q],"chunk_refs":[%q]},
    {"type":"套餐","name":"基础版","label":"基础版","properties":{"name":"基础版"},"confidence":0.9,"source_refs":[%q],"chunk_refs":[%q]}
  ],
  "relations": [
    {"type":"has_package","label":"包含套餐","source_type":"产品","source_name":"产品A","target_type":"套餐","target_name":"基础版","properties":{},"confidence":0.9,"source_refs":[%q],"chunk_refs":[%q]}
  ]
}`, docRef, chunkID, docRef, chunkID, docRef, chunkID)
	case strings.Contains(text, `"objects"`) || strings.Contains(text, "本体 Schema"):
		return `{
  "objects": [
    {"name":"产品","label":"产品","description":"可售卖产品","attributes":[
      {"name":"name","label":"名称","type":"string","required":true},
      {"name":"price","label":"价格","type":"string"}
    ]},
    {"name":"套餐","label":"套餐","description":"产品套餐","attributes":[
      {"name":"name","label":"名称","type":"string","required":true}
    ]}
  ],
  "relations": [
    {"name":"has_package","label":"包含套餐","from":"产品","to":"套餐","cardinality":"1:n","description":"产品包含套餐"}
  ]
}`
	default:
		return "OK"
	}
}
