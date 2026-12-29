// Package container implements dependency injection container setup
// Provides centralized configuration for services, repositories, and handlers
// This package is responsible for wiring up all dependencies and ensuring proper lifecycle management
package container

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"

	sqlite_vec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	_ "github.com/duckdb/duckdb-go/v2"
	esv7 "github.com/elastic/go-elasticsearch/v7"
	"github.com/elastic/go-elasticsearch/v8"
	_ "github.com/go-sql-driver/mysql" // 给 Doris (database/sql) 注册 MySQL 协议驱动
	"github.com/milvus-io/milvus/client/v2/milvusclient"
	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/panjf2000/ants/v2"
	"github.com/qdrant/go-client/qdrant"
	"github.com/redis/go-redis/v9"
	"go.uber.org/dig"
	"google.golang.org/grpc"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/adapters/asrsupervisor"
	"github.com/Tencent/WeKnora/internal/adapters/hostsensevoice"
	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/hitl"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	dorisRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/doris"
	elasticsearchRepoV7 "github.com/Tencent/WeKnora/internal/application/repository/retriever/elasticsearch/v7"
	elasticsearchRepoV8 "github.com/Tencent/WeKnora/internal/application/repository/retriever/elasticsearch/v8"
	milvusRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/milvus"
	neo4jRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/neo4j"
	openSearchRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/opensearch"
	postgresRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	qdrantRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/qdrant"
	sqliteRetrieverRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/sqlite"
	tencentVectorDBRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/tencentvectordb"
	weaviateRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/weaviate"
	"github.com/Tencent/WeKnora/internal/application/service"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	compilesvc "github.com/Tencent/WeKnora/internal/application/service/compile"
	"github.com/Tencent/WeKnora/internal/application/service/credential"
	docassistant "github.com/Tencent/WeKnora/internal/application/service/doc_assistant"
	"github.com/Tencent/WeKnora/internal/application/service/file"
	insightsvc "github.com/Tencent/WeKnora/internal/application/service/insight"
	meetingrecordingsvc "github.com/Tencent/WeKnora/internal/application/service/meetingrecording"
	"github.com/Tencent/WeKnora/internal/application/service/memory"
	profilesvc "github.com/Tencent/WeKnora/internal/application/service/profile"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/application/service/sandboxalloc"
	sop "github.com/Tencent/WeKnora/internal/application/service/sop"
	sopengine "github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	sopexecutor "github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	sopcli "github.com/Tencent/WeKnora/internal/application/service/sop/executor/cli"
	summaryservice "github.com/Tencent/WeKnora/internal/application/service/summary"
	workbenchservice "github.com/Tencent/WeKnora/internal/application/service/workbench"
	"github.com/Tencent/WeKnora/internal/approvalnotice"
	"github.com/Tencent/WeKnora/internal/browserskill"
	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/datasource"
	confluenceConnector "github.com/Tencent/WeKnora/internal/datasource/connector/confluence"
	dingtalkConnector "github.com/Tencent/WeKnora/internal/datasource/connector/dingtalk"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/drive"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/wiki"
	gitlabConnector "github.com/Tencent/WeKnora/internal/datasource/connector/gitlab"
	imaConnector "github.com/Tencent/WeKnora/internal/datasource/connector/ima"
	nextcloudConnector "github.com/Tencent/WeKnora/internal/datasource/connector/nextcloud"
	notionConnector "github.com/Tencent/WeKnora/internal/datasource/connector/notion"
	rssConnector "github.com/Tencent/WeKnora/internal/datasource/connector/rss"
	seafileConnector "github.com/Tencent/WeKnora/internal/datasource/connector/seafile"
	topicsearchConnector "github.com/Tencent/WeKnora/internal/datasource/connector/topicsearch"
	yuqueConnector "github.com/Tencent/WeKnora/internal/datasource/connector/yuque"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/session"
	imPkg "github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/im/dingtalk"
	"github.com/Tencent/WeKnora/internal/im/feishu"
	"github.com/Tencent/WeKnora/internal/im/mattermost"
	"github.com/Tencent/WeKnora/internal/im/qqbot"
	"github.com/Tencent/WeKnora/internal/im/slack"
	"github.com/Tencent/WeKnora/internal/im/telegram"
	"github.com/Tencent/WeKnora/internal/im/wechat"
	"github.com/Tencent/WeKnora/internal/im/wecom"
	"github.com/Tencent/WeKnora/internal/im/yunzhijia"
	"github.com/Tencent/WeKnora/internal/infrastructure/docparser"
	infra_web_fetch "github.com/Tencent/WeKnora/internal/infrastructure/web_fetch"
	infra_web_search "github.com/Tencent/WeKnora/internal/infrastructure/web_search"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/mcp"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/limiter" // register built-in vendors
	"github.com/Tencent/WeKnora/internal/models/utils/ollama"
	"github.com/Tencent/WeKnora/internal/notificationprefs"
	"github.com/Tencent/WeKnora/internal/router"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/sandbox/admission"
	"github.com/Tencent/WeKnora/internal/scheduler"
	"github.com/Tencent/WeKnora/internal/storageallowlist"
	"github.com/Tencent/WeKnora/internal/stream"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/tencent/vectordatabase-sdk-go/tcvectordb"
	"github.com/weaviate/weaviate-go-client/v5/weaviate"
	"github.com/weaviate/weaviate-go-client/v5/weaviate/auth"
	wgrpc "github.com/weaviate/weaviate-go-client/v5/weaviate/grpc"
)

// meetingItemGuard 把工作台仓储的条目元数据读操作收窄成会议录音需要的
// 「只读归属校验」（R7/R8）。
//
// 只用 GetItemMeta、不调 UpdateItem：会议录音只需要确认 item_id 属于调用方，
// 任何写入都应该由用户在工作台里自己完成。错误原样上抛，由会议服务层
// 映射成 2400（不存在与越权同一个响应，避免探测他人条目）。
type meetingItemGuard struct {
	inner interfaces.WorkbenchRepository
}

// AssertOwned 校验条目属于 (tenantID, ownerID)。
func (g meetingItemGuard) AssertOwned(
	ctx context.Context, tenantID uint64, ownerID, itemID string,
) error {
	if g.inner == nil {
		return nil
	}
	if _, err := g.inner.GetItemMeta(ctx, tenantID, ownerID, itemID); err != nil {
		return err
	}
	return nil
}

// sopAgentProvider 把智能体服务收窄成 SOP AI 助手需要的「按 id 取智能体」。
type sopAgentProvider struct {
	inner interfaces.CustomAgentService
}

func (p sopAgentProvider) GetAgentByID(ctx context.Context, id string) (*types.CustomAgent, error) {
	if p.inner == nil {
		return nil, nil
	}
	return p.inner.GetAgentByID(ctx, id)
}

// sopPromptResolver 复用 config 的 system_prompt_id 模板解析。
type sopPromptResolver struct {
	inner *config.Config
}

func (p sopPromptResolver) ResolveCustomAgentPrompts(agent *types.CustomAgent) (string, string) {
	if p.inner == nil {
		return "", ""
	}
	return p.inner.ResolveCustomAgentPrompts(agent)
}

// BuildContainer constructs the dependency injection container
// Registers all components, services, repositories and handlers needed by the application
// Creates a fully configured application container with proper dependency resolution
// Parameters:
//   - container: Base dig container to add dependencies to
//
// Returns:
//   - Configured container with all application dependencies registered
func BuildContainer(container *dig.Container) *dig.Container {
	// Deployment-level model catalog overlay (config/models.json, optional).
	// Register providers explicitly, then validate and publish one catalog generation.
	if err := modelruntime.Initialize(config.ConfigDir()); err != nil {
		logger.Warnf(context.Background(), "Load models catalog overlay failed: %v", err)
	}
	ctx := context.Background()
	logger.Debugf(ctx, "[Container] Starting container initialization...")

	// Register resource cleaner for proper cleanup of resources
	must(container.Provide(NewResourceCleaner, dig.As(new(interfaces.ResourceCleaner))))

	// Core infrastructure configuration
	logger.Debugf(ctx, "[Container] Registering core infrastructure...")
	must(container.Provide(config.LoadConfig))
	must(container.Provide(initLangfuse))
	must(container.Provide(initDatabase))
	must(container.Provide(initFileService))
	must(container.Provide(initRedisClient))
	must(container.Provide(initAntsPool))

	must(container.Invoke(registerLangfuseCleanup))

	// Register goroutine pool cleanup handler
	must(container.Invoke(registerPoolCleanup))

	// Initialize retrieval engine registry for search capabilities
	logger.Debugf(ctx, "[Container] Registering retrieval engine registry...")
	must(container.Provide(initRetrieveEngineRegistry))

	// External service clients
	logger.Debugf(ctx, "[Container] Registering external service clients...")
	must(container.Provide(initDocReaderClient))
	must(container.Provide(docparser.NewImageResolver))
	must(container.Provide(initOllamaService))
	must(container.Provide(initNeo4jClient))
	must(container.Provide(stream.NewStreamManager))
	logger.Debugf(ctx, "[Container] Initializing DuckDB...")
	must(container.Provide(NewDuckDB))
	logger.Debugf(ctx, "[Container] DuckDB registered")

	// Data repositories layer
	logger.Debugf(ctx, "[Container] Registering repositories...")
	must(container.Provide(repository.NewTenantRepository))
	must(container.Provide(repository.NewTenantAPIKeyRepository))
	must(container.Provide(repository.NewTenantMemberRepository))
	must(container.Provide(repository.NewTenantInvitationRepository))
	must(container.Provide(repository.NewAuditLogRepository))
	must(container.Provide(repository.NewKnowledgeBaseRepository))
	must(container.Provide(repository.NewKnowledgeRepository))
	must(container.Provide(repository.NewKnowledgeSpanRepository))
	must(container.Provide(repository.NewChunkRepository))
	must(container.Provide(repository.NewKnowledgeTagRepository))
	must(container.Provide(repository.NewSessionRepository))
	must(container.Provide(repository.NewMessageRepository))
	must(container.Provide(repository.NewMessageSuggestionRepository))
	must(container.Provide(repository.NewModelRepository))
	must(container.Provide(repository.NewUserRepository))
	must(container.Provide(repository.NewAuthTokenRepository))
	must(container.Provide(repository.NewSystemSettingRepository))
	must(container.Provide(repository.NewModelCatalogRepository))
	must(container.Provide(neo4jRepo.NewNeo4jRepository))
	must(container.Provide(neo4jRepo.NewGraphSearchRepository))
	must(container.Provide(neo4jRepo.NewCompileGraphSyncRepository))
	must(container.Provide(repository.NewGraphSearchEvidenceRepository))
	must(container.Provide(repository.NewMCPServiceRepository))
	must(container.Provide(repository.NewMCPToolApprovalRepository))
	must(container.Provide(repository.NewAgentPromptRepository))
	// SOP 工作台仓储（T1–T6）：项目/事项/澄清与活动/模板/运行/凭据/触发器。
	must(container.Provide(func(db *gorm.DB) interfaces.SopProjectRepository {
		return repository.NewSopProjectRepo(db)
	}))
	// 知识库删除后的 SOP 引用清理（项目/事项解绑 + 产物退回未入库）。
	must(container.Provide(func(db *gorm.DB) interfaces.SopKBRefCleaner {
		return repository.NewSopKBRefRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopItemRepository {
		return repository.NewSopItemRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopItemExtraRepository {
		return repository.NewSopItemExtraRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopTemplateRepository {
		return repository.NewSopTemplateRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopRunRepository {
		return repository.NewSopRunRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopCredentialRepository {
		return repository.NewSopCredentialRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopTriggerRepository {
		return repository.NewSopTriggerRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopConnectionCredentialRepository {
		return repository.NewSopConnectionCredentialRepo(db)
	}))
	must(container.Provide(func(db *gorm.DB) interfaces.SopProjectNoteRepository {
		return repository.NewSopProjectNoteRepo(db)
	}))
	must(container.Provide(repository.NewAgentGrantRepository))
	must(container.Provide(repository.NewCredentialVaultRepository))
	must(container.Provide(repository.NewAgentRunSuspensionRepository))
	must(container.Provide(repository.NewMCPOAuthRepository))
	must(container.Provide(repository.NewTenantSandboxConfigRepository))
	must(container.Provide(repository.NewTenantSkillRepository))
	must(container.Provide(repository.NewCustomAgentRepository))
	must(container.Provide(repository.NewMeetingRoomRepository))
	must(container.Provide(repository.NewMeetingParticipantRepository))
	must(container.Provide(repository.NewMeetingMessageRepository))
	must(container.Provide(repository.NewMeetingAgendaRepository))
	must(container.Provide(repository.NewMeetingEventRepository))
	must(container.Provide(repository.NewMeetingArtifactRepository))
	must(container.Provide(repository.NewMeetingItemDraftRepository))
	must(container.Provide(repository.NewAgentEvalRepository))
	must(container.Provide(repository.NewOrganizationRepository))
	must(container.Provide(repository.NewKBShareRepository))
	must(container.Provide(repository.NewAgentShareRepository))
	must(container.Provide(repository.NewEmbedChannelRepository))
	must(container.Provide(repository.NewMCPEndpointRepository))
	must(container.Provide(repository.NewTenantDisabledSharedAgentRepository))
	must(container.Provide(repository.NewUserResourceFavoriteRepository))
	must(container.Provide(service.NewWebSearchStateService))
	must(container.Provide(repository.NewDataSourceRepository))
	must(container.Provide(repository.NewSyncLogRepository))
	must(container.Provide(repository.NewWikiPageRepository))
	must(container.Provide(repository.NewWikiPageEmbeddingRepository))
	must(container.Provide(repository.NewCompileMetricsRepository))
	must(container.Provide(repository.NewCompileRepository))
	must(container.Provide(repository.NewMemoryRepository))
	// 工作台条目仓储（P0-4b spike：仅条目内容读写）
	must(container.Provide(repository.NewWorkbenchRepository))
	// IM 待办三表仓储（子项目 B / Task 3）：候选、镜像、待应用变更。
	// 三张表都由 tenant_id + owner_id 隔离，仓储方法按调用者身份取数，
	// 容器这里不做额外包装。
	must(container.Provide(repository.NewWorkbenchTodoRepository))
	// 会议录音仓储（Task 5）：录音元数据 + 边录边传分片，按 tenant+owner 隔离。
	must(container.Provide(repository.NewMeetingRecordingRepository))
	// 回音壁文章仓储：一条回声一行，重新生成覆盖。
	must(container.Provide(repository.NewMeetingEchoArticleRepository))
	// 会议录音服务：上传/列表/详情/删除 + asynq worker。
	// ItemGuard 用窄适配器包住工作台仓储的 GetItemMeta，会议包因此不 import
	// workbench 服务；chat 模型用 ModelService（纪要生成）；回音壁用智能体服务
	// 读取配置、用 SessionService 的 AgentQA 通道执行（两者都已在容器内）。
	must(container.Provide(func(
		repo interfaces.MeetingRecordingRepository,
		echoRepo interfaces.MeetingEchoArticleRepository,
		files interfaces.FileService,
		queue interfaces.TaskEnqueuer,
		cfgp *config.Config,
		itemRepo interfaces.WorkbenchRepository,
		models interfaces.ModelService,
		agents interfaces.CustomAgentService,
		sessions interfaces.SessionService,
	) *meetingrecordingsvc.Service {
		mc := cfgp.MeetingRecording()
		var client *asrclient.Client
		if mc.ASRSidecarEnabled && mc.ASRSidecarAddr != "" {
			client = asrclient.New(asrclient.Config{
				Addr:    mc.ASRSidecarAddr,
				Timeout: mc.ASRSidecarTimeout,
			})
		}
		svc := meetingrecordingsvc.NewService(repo, files, queue, client, mc).
			WithChatModels(models).
			WithEchoArticle(echoRepo, agents, sessions)
		// 一键启动 ASR sidecar：app 容器挂了 docker socket 才有这个能力；
		// 没有 socket 的部署保持 nil，接口返回「不支持」，前端退回复制命令。
		if supervisor, err := asrsupervisor.New(os.Getenv("ASR_SIDECAR_CONTAINER")); err == nil {
			svc = svc.WithSidecar(supervisor)
		}
		// 宿主机本地 ASR（SenseVoiceASR）由 tools/engine_supervisor.py 托管：
		// 回声页一键启动/关闭 sidecar 时一并拉起/停掉，新对话语音输入才同时可用。
		svc = svc.WithHostASR(hostsensevoice.NewFromEnv())
		if itemRepo != nil {
			svc = svc.WithItemGuard(meetingItemGuard{inner: itemRepo})
		}
		return svc
	}))
	// 本地 ASR sidecar 的可注入包装（语音对话在厂商 ASR 缺失/失败时回退到它）。
	// 未启用 sidecar 时内部为 nil，但包装对象非 nil，dig 注入不受影响。
	must(container.Provide(func(cfgp *config.Config) *asrclient.Local {
		mc := cfgp.MeetingRecording()
		if !mc.ASRSidecarEnabled || mc.ASRSidecarAddr == "" {
			return asrclient.NewLocal(nil)
		}
		return asrclient.NewLocal(asrclient.New(asrclient.Config{
			Addr:    mc.ASRSidecarAddr,
			Timeout: mc.ASRSidecarTimeout,
		}))
	}))
	// 洞察仓储：主题/运行/证据/报告/自我洞悉，全部按 tenant_id + owner_id 隔离。
	must(container.Provide(repository.NewInsightRepository))
	// 工作台服务：归档写路径依赖知识库与知识服务，用显式构造注入，
	// 避免 knowledgeService 反查 workbench 形成循环依赖。
	// 注意：docAssistant 不能写进下面的构造参数。docAssistant 的构造链是
	// SessionService → … → TenantMemberService → workbench.Service，
	// 直接声明会让 dig 判定为循环依赖，改由文件末尾的 Invoke 回填。
	must(container.Provide(func(
		repo interfaces.WorkbenchRepository,
		kbService interfaces.KnowledgeBaseService,
		knowledgeService interfaces.KnowledgeService,
		fileService interfaces.FileService,
		docReader interfaces.DocumentReader,
		cfg *config.Config,
	) *workbenchservice.Service {
		// WithDocTasks 只用到 ListTasks，用来统计“章节文档”数量与离开预览。
		// WithFeatures 把发布门禁随 bootstrap 下发，前端据此隐藏入口（§9.1）。
		// WithAssetStore 复用现有 FileService，不新造存储（§12.1）。
		features := types.WorkbenchFeatureToggles{}
		if cfg != nil && cfg.Workbench != nil {
			features = types.WorkbenchFeatureToggles{
				Templates: cfg.Workbench.TemplatesEnabled,
				Journals:  cfg.Workbench.JournalsEnabled,
				AI:        cfg.Workbench.AIEnabled,
				DualMode:  cfg.Workbench.DualModeEnabled,
				Meetings:  cfg.Workbench.MeetingsEnabled,
				// 总结依赖 AI 与模板两套能力，任一关闭都不下发入口。
				Summaries: cfg.Workbench.AIEnabled && cfg.Workbench.TemplatesEnabled,
				// 显式双链默认开启（跟随总开关），可单独关闭。
				Links: cfg.Workbench.Enabled && cfg.Workbench.IsLinksEnabled(),
			}
		}
		svc := workbenchservice.NewService(repo).
			WithArchiveServices(kbService, knowledgeService).
			WithDocReader(docReader).
			WithFeatures(features).
			WithLinksEnabled(features.Links)
		if fileService != nil {
			svc = svc.WithAssetStore(workbenchservice.NewFileServiceAssetStore(fileService))
		}
		return svc
	}))
	// 工作台内联 AI：只复用模型与智能体的提示词/生成参数，不接工具与检索（§11.2）。
	// 问答车道额外注入会话检索与知识库服务，检索范围由服务层强制为工作 KB。
	// 技能只作为「改写风格」的文本来源注入：不启动沙箱、不执行脚本。
	//
	// 待办仓储在这里只接 WithTodoRepo（识别/反馈/HTTP 车道都要它）。到期提醒的
	// 其余依赖里有一条 *im.PushService，而 PushService 需要 *im.Service、*im.Service
	// 又要从这里挂回识别/反馈适配器——直接写进本 provider 会形成 dig 环。因此
	// WithTodoReminder 放到 registerIMService 里补（那时 im.Service 已构造），
	// 本 provider 保持只依赖「不会反向要 im」的东西。
	must(container.Provide(provideWorkbenchAIService))
	// 洞察服务：工作 KB + 知识/分块仓储 + 模型服务，全部用窄接口使用。
	must(container.Provide(func(
		repo interfaces.InsightRepository,
		kbService interfaces.KnowledgeBaseService,
		knowledgeRepo interfaces.KnowledgeRepository,
		chunkRepo interfaces.ChunkRepository,
		modelService interfaces.ModelService,
		webSearch interfaces.WebSearchService,
		webProviders interfaces.WebSearchProviderRepository,
	) *insightsvc.Service {
		// 个性探索复用租户默认搜索 provider；未配置时服务层自动降级为「未联网」。
		return insightsvc.NewService(repo, kbService, knowledgeRepo, chunkRepo, modelService).
			WithWebSearch(webSearch, webProviders)
	}))
	// 墨匣「总结」：只读工作台画布文档 + 模板正文，模型走 ModelService。
	must(container.Provide(summaryservice.NewService))
	must(container.Provide(repository.NewTaskPendingOpsRepository))
	must(container.Provide(repository.NewTaskDeadLetterRepository))
	must(container.Provide(repository.NewDocTemplateRepository))
	must(container.Provide(repository.NewDocTaskRepository))
	must(container.Provide(repository.NewDocDocumentRepository))
	// PM 工作站仓储（Task 12）
	must(container.Provide(repository.NewPMProjectRepository))
	must(container.Provide(repository.NewPMRequirementRepository))
	must(container.Provide(repository.NewPMRequirementAttachmentRepository))
	must(container.Provide(repository.NewPMVersionRepository))
	must(container.Provide(repository.NewPMFeatureRepository))
	must(container.Provide(repository.NewPMMaterialRepository))
	must(container.Provide(repository.NewPMPlanBatchRepository))
	must(container.Provide(repository.NewPMTaskRepository))
	must(container.Provide(repository.NewSandboxAllocationRepository))

	// MCP manager for managing MCP client connections
	logger.Debugf(ctx, "[Container] Registering MCP manager...")
	must(container.Provide(mcp.NewMCPManager))
	must(container.Invoke(registerMCPCleanup))
	must(container.Provide(mcp.NewOAuthManager))

	// Sandbox manager fallback is disabled; executable backends are resolved
	// from named workspace configurations. Lite additionally provides a host
	// manager that resolveSandboxForExecution uses only when the process is
	// Lite and the session has no named remote config. Web never gets one.
	logger.Debugf(ctx, "[Container] Registering sandbox manager...")
	must(container.Provide(newSandboxManager))
	must(container.Provide(provideHostApprovalModeLoader))
	must(container.Provide(provideHostProjectDirsLoader))
	must(container.Provide(provideHostApprovalModes))
	must(container.Provide(hostProjectLookup))
	must(container.Provide(hostModeLookup))
	must(container.Provide(provideHostSandboxManager))
	// Per-tenant sandbox backends: the resolver builds a manager per request
	// from the tenant's own configuration, falling back to the singleton above
	// for tenants that configured nothing.
	must(container.Provide(service.NewTenantSandboxConfigLoader))
	must(container.Provide(service.NewForkBootstrapperFromRepos))
	must(container.Provide(func(b *service.ForkBootstrapper) sandbox.SessionBootstrapper {
		if b == nil {
			return nil
		}
		return b
	}))
	must(container.Provide(newAdmissionRegistry))
	must(container.Provide(newSessionBindingStore))
	must(container.Provide(newTenantSandboxResolver))
	// The resolver admits user-mode sessions, so the allocation service has to
	// exist before the first Invoke that builds a TenantSandboxResolver
	// (the chat pipeline plugins construct SessionService, which does).
	must(container.Provide(func(
		repo interfaces.SandboxAllocationRepository,
		configs repository.TenantSandboxConfigRepository,
		sessions interfaces.SessionRepository,
	) *sandboxalloc.Service {
		return sandboxalloc.New(repo, configs, sessions, sandboxRedisNamespace())
	}))
	must(container.Provide(newBackgroundActivityRegistry))
	must(container.Provide(newBackgroundNoticeInbox))
	must(container.Provide(service.NewBackgroundWork))

	// Business service layer
	logger.Debugf(ctx, "[Container] Registering business services...")
	must(container.Provide(service.NewTenantService))
	must(container.Provide(service.NewTenantAPIKeyService))
	// 成员服务需要挂工作台生命周期钩子（30 天保留标记 + 站内通知，§5.5）。
	// 钩子用窄接口注入，避免 service 包反向 import workbench 包。
	must(container.Provide(func(
		repo interfaces.TenantMemberRepository,
		audit interfaces.AuditLogService,
		userRepo interfaces.UserRepository,
		tokenRepo interfaces.AuthTokenRepository,
		hooks *workbenchservice.Service,
	) interfaces.TenantMemberService {
		return service.NewTenantMemberServiceWithLifecycle(repo, audit, userRepo, tokenRepo, hooks)
	}))
	must(container.Provide(service.NewTenantInvitationService))
	must(container.Provide(service.NewAuditLogService))
	must(container.Provide(service.NewAuditLogRetentionRunner))
	must(container.Provide(service.NewKnowledgeBaseService))
	must(container.Provide(service.NewGraphSearchService))
	must(container.Provide(service.NewOrganizationService))
	must(
		container.Provide(service.NewKBShareService),
	) // KBShareService must be registered before KnowledgeService and KnowledgeTagService
	must(container.Provide(service.NewAgentShareService))
	must(container.Provide(service.NewKnowledgeService))
	must(container.Provide(service.NewSpanTracker))
	must(container.Provide(service.NewChunkService))
	must(container.Provide(service.NewKnowledgeTagService))
	must(container.Provide(embedding.NewBatchEmbedder))
	must(container.Provide(service.NewModelService))
	must(container.Provide(service.NewDatasetService))
	must(container.Provide(service.NewEvaluationService))
	must(container.Provide(service.NewUserService))
	must(container.Provide(service.NewSystemSettingService))
	must(container.Provide(service.NewModelCatalogService))
	must(container.Provide(func(
		repo repository.TenantSandboxConfigRepository,
		agents interfaces.CustomAgentRepository,
		skills repository.TenantSkillRepository,
		files interfaces.StorageBackendResolver,
	) *service.TenantSandboxConfigService {
		return service.NewTenantSandboxConfigService(repo, agents, buildGlobalSandboxConfig(), skills, files)
	}))
	must(container.Provide(func(s *service.TenantSandboxConfigService) service.WorkspaceSandboxPolicy {
		return s
	}))
	must(container.Provide(service.NewWeKnoraCloudService))

	// Extract services - register individual extracters with names
	must(container.Provide(service.NewChunkExtractService, dig.Name("chunkExtractor")))
	must(container.Provide(service.NewDataTableSummaryService, dig.Name("dataTableSummary")))
	must(container.Provide(service.NewImageMultimodalService, dig.Name("imageMultimodal")))
	must(container.Provide(service.NewKnowledgePostProcessService, dig.Name("knowledgePostProcess")))
	must(container.Provide(service.NewKnowledgeAutoTagService, dig.Name("knowledgeAutoTag")))
	must(container.Provide(service.NewKnowledgeBaseProfileService))
	must(container.Provide(func(s *service.KnowledgeBaseProfileService) interfaces.KnowledgeBaseProfileService {
		return s
	}))
	must(container.Provide(func(s *service.KnowledgeBaseProfileService) interfaces.TaskHandler { return s },
		dig.Name("knowledgeBaseProfile")))

	must(container.Provide(service.NewMessageService))
	must(container.Provide(service.NewMessageSuggestionService))
	must(container.Provide(service.NewMCPServiceService))
	must(container.Provide(service.NewMCPToolApprovalService))
	must(container.Provide(service.NewCustomAgentService))
	must(container.Provide(service.NewMeetingEngine))
	must(container.Provide(service.NewMeetingService))
	must(container.Provide(service.NewAgentEvalService))
	must(container.Provide(service.NewUserResourceFavoriteService))
	must(container.Provide(service.NewWikiPageService))
	must(container.Provide(compilesvc.NewService))
	must(container.Provide(service.NewWikiIngestService, dig.Name("wikiIngest")))
	must(container.Provide(service.NewWikiLintService))
	must(container.Provide(service.NewEmbedChannelService))
	must(container.Provide(docassistant.NewDocAssistantService, dig.As(new(interfaces.DocAssistantService))))
	must(container.Provide(service.NewMCPEndpointService))

	// PM 工作站服务（Task 12）：构造函数含未导出窄接口的，在组合根用函数包装适配；
	// KBDir 与 DraftPolisher 属可选能力，这里注入空实现（nil 表示不启用）。
	must(container.Provide(func() interfaces.PMKBDirService {
		return service.NewPMKBDirService(nil)
	}))
	must(container.Provide(func(
		repo interfaces.PMProjectRepository,
		kb interfaces.KnowledgeBaseService,
		session interfaces.SessionService,
		dir interfaces.PMKBDirService,
		models interfaces.ModelService,
	) interfaces.PMProjectService {
		return service.NewPMProjectService(repo, kb, session, dir, models)
	}))
	must(container.Provide(func(
		repo interfaces.PMRequirementRepository,
		session interfaces.SessionService,
		batchRepo interfaces.PMPlanBatchRepository,
		projectRepo interfaces.PMProjectRepository,
		attachmentRepo interfaces.PMRequirementAttachmentRepository,
		materialRepo interfaces.PMMaterialRepository,
	) interfaces.PMRequirementService {
		return service.NewPMRequirementService(repo, session, batchRepo, projectRepo, attachmentRepo, materialRepo)
	}))
	must(container.Provide(func(
		repo interfaces.PMVersionRepository,
		requirementRepo interfaces.PMRequirementRepository,
		projectRepo interfaces.PMProjectRepository,
		taskRepo interfaces.PMTaskRepository,
		knowledge interfaces.KnowledgeService,
		featureSvc interfaces.PMFeatureService,
		enqueuer interfaces.TaskEnqueuer,
		models interfaces.ModelService,
		attachmentRepo interfaces.PMRequirementAttachmentRepository,
	) interfaces.PMVersionService {
		return service.NewPMVersionServiceWithDeps(service.PMVersionDeps{
			Repo:            repo,
			RequirementRepo: requirementRepo,
			ProjectRepo:     projectRepo,
			TaskRepo:        taskRepo,
			Knowledge:       knowledge,
			FeatureSvc:      featureSvc,
			Enqueuer:        enqueuer,
			Models:          models,
			Attachments:     attachmentRepo,
		})
	}))
	// 版本产物生成能力适配：PMVersionService 方法集是 runner 的超集，直接赋值即可
	must(container.Provide(func(svc interfaces.PMVersionService) interfaces.PMVersionArtifactRunner {
		return svc
	}))
	must(container.Provide(service.NewPMFeatureService))
	// 任务服务注入资料服务作为正文回写能力（资料生成完成后写回 pm_materials.content），
	// 并注入版本产物 runner：PRD/原型任务走逐章生成，其余任务保持模板渲染
	must(container.Provide(func(
		repo interfaces.PMTaskRepository,
		materialSvc interfaces.PMMaterialService,
		artifactRunner interfaces.PMVersionArtifactRunner,
	) interfaces.PMTaskService {
		return service.NewPMTaskServiceWithRunner(repo, nil, materialSvc, artifactRunner)
	}))
	// 项目资料：生成走 asynq（Redis 模式）或 SyncTaskExecutor（Lite 模式）
	must(container.Provide(func(
		repo interfaces.PMMaterialRepository,
		versionRepo interfaces.PMVersionRepository,
		taskRepo interfaces.PMTaskRepository,
		enqueuer interfaces.TaskEnqueuer,
		projectRepo interfaces.PMProjectRepository,
		knowledge interfaces.KnowledgeService,
		kbDir interfaces.PMKBDirService,
	) interfaces.PMMaterialService {
		return service.NewPMMaterialService(service.PMMaterialDeps{
			Repo:        repo,
			VersionRepo: versionRepo,
			TaskRepo:    taskRepo,
			Enqueuer:    enqueuer,
			ProjectRepo: projectRepo,
			Knowledge:   knowledge,
			KBDir:       kbDir,
		})
	}))
	must(container.Provide(func(
		projectRepo interfaces.PMProjectRepository,
		batchRepo interfaces.PMPlanBatchRepository,
		taskRepo interfaces.PMTaskRepository,
		knowledge interfaces.KnowledgeService,
		featureSvc interfaces.PMFeatureService,
		kbDir interfaces.PMKBDirService,
		session interfaces.SessionService,
	) interfaces.PMRoadmapService {
		return service.NewPMRoadmapService(service.PMRoadmapDeps{
			ProjectRepo: projectRepo,
			BatchRepo:   batchRepo,
			TaskRepo:    taskRepo,
			Knowledge:   knowledge,
			FeatureSvc:  featureSvc,
			KBDir:       kbDir,
			SessionSvc:  session,
		})
	}))

	must(container.Provide(mcpserver.NewServer))

	// Web search service (needed by AgentService)
	logger.Debugf(ctx, "[Container] Registering web search registry and providers...")
	must(container.Provide(infra_web_search.NewRegistry))
	must(container.Invoke(registerWebSearchProviders))
	must(container.Provide(repository.NewWebSearchProviderRepository))
	must(container.Provide(repository.NewVectorStoreRepository))
	must(container.Provide(repository.NewStorageBackendRepository))
	must(container.Provide(repository.NewResourceRepository))
	must(container.Provide(repository.NewTemporaryDocumentRepository))
	must(container.Provide(service.NewResourceCatalogWithStorage))
	// TenantStoreOwnership adapter used by the retriever factory functions
	// to verify that a resolved VectorStore belongs to the caller's tenant.
	must(container.Provide(retriever.NewVectorStoreRepoOwnership))
	must(container.Provide(service.NewWebSearchService))
	must(container.Provide(service.NewWebSearchProviderService))
	must(container.Provide(NewEngineFactory))
	// StoreRegistry: same instance as RetrieveEngineRegistry, exposed as StoreRegistry interface.
	// NewRetrieveEngineRegistry always returns *retriever.RetrieveEngineRegistry which implements both.
	must(container.Provide(func(r interfaces.RetrieveEngineRegistry) (interfaces.StoreRegistry, error) {
		sr, ok := r.(*retriever.RetrieveEngineRegistry)
		if !ok {
			return nil, fmt.Errorf("registry does not implement StoreRegistry")
		}
		return sr, nil
	}))
	must(container.Provide(service.NewVectorStoreService))
	must(container.Provide(service.NewStorageBackendServiceWithResources))
	must(container.Provide(func(s *service.StorageBackendService) interfaces.StorageBackendService { return s }))
	must(container.Provide(func(s *service.StorageBackendService) interfaces.StorageBackendResolver { return s }))
	// Config deletion drains in-flight creates on the same admission registry
	// the resolver injects into managers, then drops that config's machines.
	must(container.Invoke(func(
		svc *service.TenantSandboxConfigService,
		repo interfaces.SandboxAllocationRepository,
		reg admission.Registry,
	) {
		svc.WithAllocationRepo(repo).WithAdmission(reg)
	}))

	// Agent service layer (requires event bus, web search service)
	// SessionService is passed as parameter to CreateAgentEngine method when creating AgentService
	logger.Debugf(ctx, "[Container] Registering event bus and agent service...")
	must(container.Provide(event.NewEventBus))
	must(container.Provide(service.NewSessionSandboxPinner))
	must(container.Provide(func(
		cfg *config.Config,
		prompts interfaces.AgentPromptRepository,
		suspensions interfaces.AgentRunSuspensionRepository,
		rdb *redis.Client,
	) *hitl.Broker {
		opts := []hitl.Option{hitl.WithSuspensionStore(suspensions)}
		if cfg != nil && cfg.Agent != nil {
			opts = append(opts, hitl.WithSuspendExpiry(cfg.Agent.PromptExpiry()))
		}
		return hitl.NewBroker(prompts, rdb, opts...)
	}))
	must(container.Provide(service.NewSuspendedRunService))
	must(container.Provide(func(
		cfg *config.Config, s interfaces.MCPToolApprovalService, broker *hitl.Broker,
		grants interfaces.AgentGrantRepository,
	) *approval.Gate {
		return approval.NewGate(cfg, &approval.Adapter{Svc: s}, broker).WithGrants(grants)
	}))
	// Expose Gate as MCPApproval interface so AgentService and others can depend on the abstraction.
	must(container.Provide(func(g *approval.Gate) approval.MCPApproval { return g }))
	must(container.Provide(credential.NewVault))
	must(container.Provide(credential.NewHandleStore))
	must(container.Provide(func(
		g *approval.Gate, v *credential.Vault, h *credential.HandleStore,
	) *credential.Submitter {
		return credential.NewSubmitter(g, v, h)
	}))
	must(container.Provide(func(cleaner interfaces.ResourceCleaner, db *gorm.DB) (*browserskill.Manager, error) {
		manager := browserskill.NewManager(browserskill.NewStore(db))
		if err := manager.ValidateConfiguration(); err != nil {
			return nil, err
		}
		cleaner.RegisterWithName("BrowserSkill", func() error { manager.Close(); return nil })
		return manager, nil
	}))
	// Agent catalog operations dispatch into the router, which is built later
	// and binds itself to this dispatcher.
	must(container.Provide(operations.NewHandlerDispatcher))
	// Collaboration workers bind SessionService after the dependency graph is built.
	must(container.Provide(service.NewAgentCollaboration))
	must(container.Provide(service.NewNotificationService))
	must(container.Provide(service.NewAutomationService))
	// 主题网络搜索的 AI 范围解析服务（调用工作区默认 LLM）
	must(container.Provide(service.NewTopicScopeService))
	must(container.Provide(service.NewAgentService))

	// Session service (depends on agent service)
	// SessionService is created after AgentService and passes itself to AgentService.CreateAgentEngine when needed
	logger.Debugf(ctx, "[Container] Registering memory service...")
	must(container.Provide(memory.NewMemoryService))
	// 用户画像：仓储 + 来源适配器 + 服务（增量刷新）。
	must(container.Provide(repository.NewUserProfileRepository))
	must(container.Provide(func(
		profileRepo interfaces.UserProfileRepository,
		memRepo interfaces.MemoryRepository,
		insightRepo interfaces.InsightRepository,
		todoRepo interfaces.WorkbenchTodoRepository,
		runs interfaces.SopRunRepository,
		modelService interfaces.ModelService,
		db *gorm.DB,
		cfg *config.Config,
	) *profilesvc.Service {
		var minInterval time.Duration
		var pending, discard float64
		if cfg != nil && cfg.Workbench != nil {
			if cfg.Workbench.ProfileMinIntervalMinutes > 0 {
				minInterval = time.Duration(cfg.Workbench.ProfileMinIntervalMinutes) * time.Minute
			}
			pending = cfg.Workbench.ProfilePendingThreshold
			discard = cfg.Workbench.ProfileDiscardThreshold
		}
		return profilesvc.NewService(profilesvc.Deps{
			Repo: profileRepo,
			Sources: profilesvc.NewRepoSources(profilesvc.SourcesDeps{
				Memory: memRepo, Insights: insightRepo, Todo: todoRepo, Runs: runs,
			}),
			ModelFor: func(tenantID uint64) profilesvc.ChatModel {
				return profilesvc.NewTenantModel(modelService, tenantID)
			},
			Tomb:             profilesvc.NewTombstoneRecorder(db),
			MinInterval:      minInterval,
			PendingThreshold: pending,
			DiscardThreshold: discard,
		})
	}))

	logger.Debugf(ctx, "[Container] Registering session service...")
	must(container.Provide(service.NewSessionService))
	must(container.Provide(service.NewTenantSkillService))
	// The member-facing half of env vars is its own service because its
	// authority is different in kind: it derives the identity from the context
	// and touches only that identity's rows.
	must(container.Provide(service.NewUserEnvService))

	// ArtifactCollector drains skill-generated files from the sandbox on
	// each agent turn. The factory returns nil when the sandbox backend does
	// not support per-session file inspection; downstream code guards on nil.
	must(container.Provide(service.NewArtifactCollectorFromSandboxManager))

	// WorkspaceCheckpointer commits the sandbox /workspace after each agent
	// turn so session fork can roll a forked sandbox back to a given message.
	// The process-wide Manager is DisabledManager, so the runner and ID lookup
	// go through the session pin + per-tenant resolver — the same path
	// ArtifactCollector already uses. Direct Manager type-asserts still win
	// when a deployment injects a SessionBoundManager as the process default.
	must(container.Provide(func(
		pinner *service.SessionSandboxPinner,
		host service.HostSandboxManager,
	) *service.HostSessionResolver {
		return service.NewHostSessionResolver(pinner, host.Manager, host.Desktop)
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		resolver sandbox.TenantSandboxResolver,
		pinner *service.SessionSandboxPinner,
		host *service.HostSessionResolver,
	) *service.PinnedSessionSandbox {
		return service.NewPinnedSessionSandbox(pinner, resolver, mgr, host)
	}))
	must(container.Provide(newShellJobService))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
		activity interfaces.ActivityRegistry,
	) *service.WorkspaceCheckpointer {
		if runner, ok := mgr.(service.SandboxShellRunner); ok {
			return service.NewWorkspaceCheckpointer(runner).WithActivityRegistry(activity)
		}
		return service.NewWorkspaceCheckpointer(pinned).WithActivityRegistry(activity)
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
	) session.SandboxIDLookup {
		if lookup, ok := mgr.(session.SandboxIDLookup); ok {
			return lookup
		}
		if pinned == nil {
			return nil
		}
		return pinned
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
	) service.SessionForkSandboxPort {
		if port, ok := mgr.(service.SessionForkSandboxPort); ok {
			return port
		}
		if pinned == nil {
			return nil
		}
		return pinned
	}))
	must(container.Provide(service.NewSessionForkServiceFromRepos))
	must(container.Invoke(func(f *service.SessionForkService, a *sandboxalloc.Service) {
		f.WithAllocations(a)
	}))
	must(container.Provide(func(
		mgr sandbox.Manager,
		pinned *service.PinnedSessionSandbox,
	) service.SessionRewindSandboxPort {
		if port, ok := mgr.(service.SessionRewindSandboxPort); ok {
			return port
		}
		if pinned == nil {
			return nil
		}
		return pinned
	}))
	must(container.Provide(service.NewSessionBusyGate))
	must(container.Provide(service.NewSessionRewindServiceFromRepos))

	// SandboxTerminalService opens interactive PTYs on session sandboxes for
	// the frontend terminal panel. First-use provisioning takes a sandbox
	// config ID already resolved by the WebSocket handler (own or shared agent).
	must(container.Provide(service.NewSandboxTerminalService))
	// One-shot desktop handshake tickets. Falls back to an in-process store
	// when Redis is absent (Lite mode), same as the binding store.
	must(container.Provide(service.NewSandboxDesktopTicketStore))
	must(container.Provide(service.NewSandboxDesktopLastStore))
	// Desktop relay. It rides SandboxTerminalService's resolution path so the
	// desktop always lands on the session's existing sandbox.
	must(container.Provide(service.NewSandboxDesktopService))

	logger.Debugf(ctx, "[Container] Registering task enqueuer...")
	redisAvailable := os.Getenv("REDIS_ADDR") != ""
	if redisAvailable {
		must(container.Provide(router.NewAsyncqClient, dig.As(new(interfaces.TaskEnqueuer))))
		// Dedicated pools guarantee capacity for each stage. The shared pool
		// additionally subscribes to core/enrichment queues to provide elastic
		// borrowing while post-process and maintenance remain hard-isolated.
		must(container.Provide(router.NewCoreAsynqServer, dig.Name("coreAsynqServer")))
		must(container.Provide(router.NewPostProcessAsynqServer, dig.Name("postProcessAsynqServer")))
		must(container.Provide(router.NewEnrichmentAsynqServer, dig.Name("enrichmentAsynqServer")))
		must(container.Provide(router.NewMaintenanceAsynqServer, dig.Name("maintenanceAsynqServer")))
		must(container.Provide(router.NewSharedAsynqServer, dig.Name("sharedAsynqServer")))
		must(container.Provide(router.NewWikiAsynqServer, dig.Name("wikiAsynqServer")))
		// Asynq inspector for cancel-by-knowledge-id (best-effort
		// dequeue of pending/scheduled/retry tasks + active-task cancel).
		must(container.Provide(router.NewAsynqInspector))
		must(container.Provide(router.NewAsynqTaskInspector))
		// Install the distributed per-model chat concurrency governor. Only
		// available with Redis (the shared semaphore backend); Lite mode is
		// single-process and low-volume, so it runs ungated.
		must(container.Invoke(registerModelConcurrencyLimiter))
	} else {
		syncExec := router.NewSyncTaskExecutor()
		must(container.Provide(func() interfaces.TaskEnqueuer { return syncExec }))
		must(container.Provide(func() *router.SyncTaskExecutor { return syncExec }))
		// Lite mode: no Redis means no asynq inspector. SyncTaskExecutor
		// dispatches inline goroutines that the checkpoint-based abort
		// already handles.
		must(container.Provide(router.NewNoopTaskInspector))
		// Even without Redis, background ingestion/enrichment can burst the
		// worker pool against one provider, so install an in-process governor.
		must(container.Invoke(registerLiteModelConcurrencyLimiter))
	}
	must(container.Provide(service.NewTemporaryDocumentService))
	must(container.Invoke(startTemporaryDocumentCleanup))

	// Chat pipeline components for processing chat requests
	logger.Debugf(ctx, "[Container] Registering chat pipeline plugins...")

	// Data source sync framework
	logger.Debugf(ctx, "[Container] Registering data source sync framework...")
	must(container.Provide(initConnectorRegistry))
	must(container.Provide(datasource.NewScheduler))
	must(container.Provide(service.NewDataSourceService))
	must(container.Invoke(startDataSourceScheduler))
	must(container.Invoke(startCompileContinuousSync))
	logger.Debugf(ctx, "[Container] Data source sync framework registered")
	must(container.Invoke(startAuditLogRetention))
	logger.Debugf(ctx, "[Container] Audit log retention runner registered")
	must(container.Provide(service.NewHousekeepingService))
	must(container.Invoke(startHousekeepingService))
	logger.Debugf(ctx, "[Container] Knowledge housekeeping runner registered")
	must(container.Provide(chatpipeline.NewEventManager))
	must(container.Invoke(chatpipeline.NewPluginSearch))
	must(container.Invoke(chatpipeline.NewPluginRerank))
	must(container.Invoke(chatpipeline.NewPluginWebFetch))
	must(container.Invoke(chatpipeline.NewPluginMerge))
	must(container.Invoke(chatpipeline.NewPluginDataAnalysis))
	must(container.Invoke(chatpipeline.NewPluginIntoChatMessage))
	must(container.Invoke(chatpipeline.NewPluginChatCompletion))
	must(container.Invoke(chatpipeline.NewPluginChatCompletionStream))
	must(container.Invoke(chatpipeline.NewPluginFilterTopK))
	must(container.Invoke(chatpipeline.NewPluginQueryUnderstand))
	must(container.Invoke(chatpipeline.NewPluginLoadHistory))
	must(container.Invoke(chatpipeline.NewPluginMemoryRecall))
	must(container.Invoke(chatpipeline.NewPluginExtractEntity))
	must(container.Invoke(chatpipeline.NewPluginSearchEntity))
	must(container.Invoke(chatpipeline.NewPluginSearchParallel))
	must(container.Invoke(chatpipeline.NewPluginWikiBoost))
	must(container.Invoke(chatpipeline.NewPluginCompileGraphBoost))
	must(container.Invoke(chatpipeline.NewPluginMemoryAffinity))
	logger.Debugf(ctx, "[Container] Chat pipeline plugins registered")

	// TenantSkillService is provided next to SessionService (handlers need
	// it), but Invoke constructs the whole chain. SessionService needs
	// *chatpipeline.EventManager, which only exists after the pipeline
	// block above — starting the reaper any earlier panics.
	// The allocation service itself is provided before the resolver: the
	// pipeline Invokes above construct SessionService, which needs it.
	must(container.Invoke(func(
		p *service.SessionSandboxPinner, skills *service.TenantSkillService, a *sandboxalloc.Service,
	) {
		p.WithPlacer(a)
		skills.WithPlacer(a)
	}))
	// Tombstones are allocation rows. Wire the cleaner only where a remote
	// sandbox config can be resolved. Lite and host stay unwired, so a delete
	// there does not write one.
	must(container.Provide(sandboxalloc.NewWorkspaceCleaner))
	must(container.Invoke(func(
		s interfaces.SessionService,
		c *sandboxalloc.WorkspaceCleaner,
		resolver sandbox.TenantSandboxResolver,
	) {
		if handler.Edition == "lite" || resolver == nil {
			return
		}
		if svc, ok := s.(interface {
			WithWorkspaceCleaner(*sandboxalloc.WorkspaceCleaner)
		}); ok {
			svc.WithWorkspaceCleaner(c)
		}
	}))
	// Deleting a Web account retires that account's sessions before the user
	// row goes. Lite and host stay unwired, same as session deletion, so a
	// delete there does not write allocation rows.
	must(container.Invoke(func(
		u interfaces.UserService,
		c *sandboxalloc.WorkspaceCleaner,
		resolver sandbox.TenantSandboxResolver,
	) {
		if handler.Edition == "lite" || resolver == nil {
			return
		}
		if svc, ok := u.(interface {
			WithSandboxReleaser(service.SandboxOwnerReleaser)
		}); ok {
			svc.WithSandboxReleaser(c)
		}
	}))
	// Admin release uses the same cleaner. Lite and host stay unwired, so
	// those editions do not gain a path that writes allocation rows.
	must(container.Invoke(func(
		cfgSvc *service.TenantSandboxConfigService,
		cleaner *sandboxalloc.WorkspaceCleaner,
		resolver sandbox.TenantSandboxResolver,
	) {
		if handler.Edition == "lite" || resolver == nil {
			return
		}
		cfgSvc.WithUserMachineReleaser(cleaner)
	}))
	must(container.Invoke(startTenantSkillReaper))
	logger.Debugf(ctx, "[Container] Tenant skill reaper registered")
	must(
		container.Invoke(
			func(r *service.AgentCollaboration, s interfaces.SessionService, cleaner interfaces.ResourceCleaner) {
				r.Bind(s)
				cleaner.RegisterWithName("AgentCollaboration", func() error {
					ctx, cancel := context.WithTimeout(context.Background(), cleanupStepTimeout)
					defer cancel()
					return r.Runtime.Stop(ctx)
				})
			},
		),
	)
	must(container.Provide(func(
		sessions interfaces.SessionRepository,
		resolver sandbox.TenantSandboxResolver,
		mgr sandbox.Manager,
	) *service.ForkSnapshotReaper {
		return service.NewForkSnapshotReaperFromRepos(
			sessions, service.NewResolverForkSnapshotDeleter(resolver, mgr),
		)
	}))
	must(container.Invoke(startForkSnapshotReaper))
	logger.Debugf(ctx, "[Container] Fork snapshot reaper registered")
	must(container.Provide(func(
		svc *sandboxalloc.Service, cleaner *sandboxalloc.WorkspaceCleaner,
		configs repository.TenantSandboxConfigRepository, redisClient *redis.Client,
	) *sandboxalloc.UserMachineGC {
		var client redis.UniversalClient
		if redisClient != nil {
			client = redisClient
		}
		return sandboxalloc.NewUserMachineGC(svc, cleaner, configs, client)
	}))
	must(container.Invoke(startUserMachineGC))
	logger.Debugf(ctx, "[Container] User machine GC registered")

	// HTTP handlers layer
	logger.Debugf(ctx, "[Container] Registering HTTP handlers...")
	must(container.Provide(handler.NewTenantHandler))
	must(container.Provide(handler.NewTenantMemberHandler))
	must(container.Provide(handler.NewTenantInvitationHandler))
	must(container.Provide(handler.NewAuditLogHandler))
	must(container.Provide(handler.NewKnowledgeBaseHandler))
	must(container.Provide(handler.NewGraphSearchHandler))
	must(container.Provide(handler.NewKnowledgeHandler))
	must(container.Provide(handler.NewChunkHandler))
	must(container.Provide(handler.NewFAQHandler))
	must(container.Provide(handler.NewTagHandler))
	must(container.Provide(session.NewHandler))
	must(container.Provide(handler.NewMessageHandler))
	must(container.Provide(handler.NewMessageSuggestionHandler))
	must(container.Provide(handler.NewModelHandler))
	must(container.Provide(handler.NewSandboxConfigHandler))
	must(container.Provide(func(
		s *service.TenantSkillService, streams interfaces.StreamManager,
	) *handler.SandboxSkillHandler {
		return handler.NewSandboxSkillHandler(s, streams)
	}))
	must(container.Provide(handler.NewMeEnvVarHandler))
	must(container.Provide(handler.NewEvaluationHandler))
	must(container.Provide(handler.NewInitializationHandler))
	must(container.Provide(handler.NewAuthHandler))
	must(container.Provide(service.NewDocumentProgressService))
	must(container.Provide(handler.NewSystemHandler))
	// Dig resolves exact types; adapt the registered service to the handler's
	// narrower SharedAgentLookup interface at the composition boundary.
	must(container.Provide(func(
		mcpService interfaces.MCPServiceService,
		toolApprovals interfaces.MCPToolApprovalService,
		gate *approval.Gate,
		models interfaces.ModelService,
		agents interfaces.AgentShareService,
		grants interfaces.AgentGrantRepository,
		secureForms *credential.Submitter,
	) *handler.MCPServiceHandler {
		return handler.NewMCPServiceHandler(mcpService, toolApprovals, gate, models, agents).
			WithGrants(grants).WithSecureForms(secureForms)
	}))
	must(container.Provide(handler.NewCredentialVaultHandler))
	must(container.Invoke(func(agents interfaces.AgentService, handles *credential.HandleStore) {
		if handles == nil {
			return
		}
		if s, ok := agents.(interface{ SetSecretHandles(tools.SecretHandles) }); ok {
			s.SetSecretHandles(handles)
		}
	}))
	must(container.Invoke(func(
		sessions *session.Handler, mcp *handler.MCPServiceHandler,
		broker *hitl.Broker, runs *service.SuspendedRunService, rewind *service.SessionRewindService,
		collaboration *service.AgentCollaboration, automations *service.AutomationService,
		sessionService interfaces.SessionService,
		messages *handler.MessageHandler, gate *approval.Gate, streams interfaces.StreamManager,
		localASR *asrclient.Local,
	) {
		rewind.SetSuspendedRuns(runs)
		sessions.SetSuspendedRuns(broker, runs)
		sessions.SetCollaborationStopper(collaboration.Stop)
		sessions.SetLocalASR(localASR)
		// Automation runs resume under their automation, delegated ones
		// through the collaboration scheduler; neither as an ordinary chat.
		sessions.SetDelegatedPromptRouter(func(ctx context.Context, p *types.AgentPrompt) bool {
			return automations.HandlesPrompt(ctx, p) || collaboration.HandlesPrompt(ctx, p)
		})
		messages.DelegatedPrompts = collaboration.PendingPrompts
		messages.CollaborationStatuses = collaboration.HistoryStatuses
		collaboration.BindRecovery(broker, gate, streams)
		collaboration.ParentEvents = sessions.CollaborationEvents
		collaboration.ChildEvents = sessions.CollaborationEvents
		collaboration.ParentSteer = sessions.CollaborationSteer
		runs.RecoverAnswered = func(ctx context.Context, p *types.AgentPrompt) (bool, error) {
			if ok, err := automations.RecoverAnswered(ctx, p); ok || err != nil {
				return ok, err
			}
			return collaboration.RecoverAnswered(ctx, p)
		}
		automations.Bind(sessionService, broker, runs, streams)
		automations.Events = sessions.CollaborationEvents
		automations.StopDelegation = collaboration.StopOwned
		broker.SetRunHooks(runs.Hooks())
		runs.StopDelegation = func(ctx context.Context, p *types.AgentPrompt) error {
			return collaboration.StopPrompt(ctx, p)
		}
		mcp.SetRunResumer(sessions)
		mcp.SetScheduledPromptRouter(automations.HandlesPrompt)
		collaboration.Runtime.Start(context.Background())
		automations.Start(context.Background())
	}))
	// Start only after the delegation close hook is installed.
	must(container.Invoke(startAgentPromptReaper))
	must(container.Provide(handler.NewMCPCredentialsHandler))
	must(container.Provide(handler.NewMCPOAuthHandler))
	must(container.Provide(handler.NewModelCredentialsHandler))
	must(container.Provide(handler.NewWebSearchProviderCredentialsHandler))
	must(container.Provide(handler.NewDataSourceCredentialsHandler))
	must(container.Provide(handler.NewWebSearchHandler))
	must(container.Provide(handler.NewWebSearchProviderHandler))
	must(container.Provide(handler.NewVectorStoreHandler))
	must(container.Provide(handler.NewStorageBackendHandler))
	must(container.Provide(handler.NewCustomAgentHandler))
	must(container.Provide(handler.NewMeetingHandler))
	must(container.Provide(handler.NewAgentEvalHandler))
	must(container.Provide(handler.NewUserResourceFavoriteHandler))
	must(container.Provide(func(
		s *service.TenantSkillService, agents interfaces.AgentShareService,
	) *handler.SkillHandler {
		return handler.NewSkillHandler(s, s, agents)
	}))
	must(container.Provide(handler.NewOrganizationHandler))
	must(container.Provide(handler.NewMemoryHandler))
	// 工作台条目内容 handler（P0-4b spike）
	must(container.Provide(handler.NewWorkbenchItemHandler))
	must(container.Provide(handler.NewWorkbenchFolderHandler))
	must(container.Provide(handler.NewWorkbenchArchiveHandler))
	must(container.Provide(handler.NewWorkbenchJournalHandler))
	must(container.Provide(handler.NewWorkbenchNoticeHandler))
	must(container.Provide(handler.NewWorkbenchAIHandler))
	must(container.Provide(handler.NewWorkbenchTemplateHandler))
	must(container.Provide(handler.NewWorkbenchAssetHandler))
	// 工作台洞察 handler：个人资源，全部 JWT-only。
	must(container.Provide(handler.NewWorkbenchInsightHandler))
	// 归档识别候选池 handler：归档先落候选，事项模块确认后才写表。
	must(container.Provide(handler.NewWorkbenchItemCandidateHandler))
	// 会议记录 handler：录音上传、边录边传、转写与纪要；受 flags.Meetings 控制。
	must(container.Provide(handler.NewWorkbenchMeetingHandler))
	// 墨匣「总结」：方案配置 + 范围预览 + SSE 生成。
	must(container.Provide(handler.NewWorkbenchSummaryHandler))
	// 待办 handler（子项目 B / Task 10）：候选确认 / 镜像同步 / 拉取并应用变更。
	// 路由在 router.go 里按非 nil 注册（Task 8 已就位），所以这个 provider
	// 一旦缺失就是 404 而不是编译错误——router_wiring_test 与工作台 todo 容器
	// 测试都断言它非 nil。
	must(container.Provide(func(
		svc *workbenchservice.AIService,
		pl *repository.PushLogRepository,
		runs interfaces.SopRunRepository,
		tpls interfaces.SopTemplateRepository,
		sopItems interfaces.SopItemRepository,
	) *handler.WorkbenchTodoHandler {
		reader := sopRunReaderAdapter{runs: runs, tpls: tpls, items: sopItems}
		return handler.NewWorkbenchTodoHandler(svc).WithPushLog(pl).WithSopRuns(reader)
	}))
	must(container.Provide(handler.NewUserProfileHandler))
	// 工作台清理器：回收站 30 天硬删、孤儿清理与 7 天预警、归档对账（§5.6）。
	must(container.Provide(workbenchservice.NewCleanupRunner))
	must(container.Invoke(startWorkbenchCleanup))
	// 会议音频保留期清理（Task 17）：与工作台清理同一节奏（24h / 10m 首延迟），
	// 但是独立的 runner —— 见 meeting_cleanup.go 里「为什么不挂进 workbench」。
	must(container.Invoke(startMeetingAudioCleanup))

	// 工作台章节文档列表延迟回填：workbench.Service 的构造参数里不能直接要
	// docAssistant（会形成 workbench ↔ docAssistant ↔ tenantMember 的环，
	// 见工作台 provider 处注释），必须等到 docAssistant 已注册后在这里补上。
	// 同一处顺带注入章节文档归档能力（§6.2/§6.9）：docAssistant 满足
	// workbench.DocArchiveSource 的窄接口，方向仍是 workbench -> docAssistant。
	must(container.Invoke(func(
		svc *workbenchservice.Service,
		aiSvc *workbenchservice.AIService,
		docAssistant interfaces.DocAssistantService,
		kbService interfaces.KnowledgeBaseService,
		knowledgeService interfaces.KnowledgeService,
		modelService interfaces.ModelService,
	) {
		svc.WithDocTasks(docAssistant)
		svc.WithDocArchive(docAssistant)
		// AI 模板聚合：墨匣模板列表统一展示人工 + AI 模板（AI 门禁关闭时不生效）。
		svc.WithDocTemplates(docAssistant)
		// 章节文档归档后的待办识别：识别服务也要能按任务 id 取到服务端渲染正文。
		if aiSvc != nil {
			aiSvc.WithDocArchive(docAssistant)
		}
		// 语义索引（§5.4/§7.8）：改绑 embedding 模型 + 复用 ReparseKnowledge 重建。
		svc.WithSemanticIndex(kbService, knowledgeService, modelService)
	}))

	// Doc assistant handler
	// 文档助手 handler 额外接工作台服务，用于给全局文档列表补归档徽标（P2-5）。
	// 用 Setter 注入窄接口，doc_assistant 包本身不依赖 workbench 包。
	must(container.Provide(func(
		docAssistant interfaces.DocAssistantService,
		wb *workbenchservice.Service,
	) *handler.DocAssistantHandler {
		h := handler.NewDocAssistantHandler(docAssistant)
		if wb != nil {
			h = h.WithDocArchiveFiller(wb)
		}
		return h
	}))
	must(container.Provide(handler.NewAutomationHandler))

	// Data source handler
	must(container.Provide(handler.NewDataSourceHandler))
	// AI 范围解析 handler（主题网络搜索）
	must(container.Provide(handler.NewDataSourceScopeHandler))
	// Wiki page handler
	must(container.Provide(handler.NewWikiPageHandler))
	must(container.Provide(handler.NewCompileHandler))
	// IM integration
	logger.Debugf(ctx, "[Container] Registering IM integration...")
	// Identity binding: repository → service (one-time codes, membership
	// re-checks) → web handler. Provided before im.Service so dig can resolve
	// the binding service injected by registerIMService.
	must(container.Provide(repository.NewIMBindingRepository))
	// iLink context_token 持久化：入站消息保存，主动推送带回（缺失会 prepare failed）。
	must(container.Provide(repository.NewIMContextTokenRepository))
	must(container.Provide(provideIMBindingService))
	must(container.Provide(imPkg.NewService))
	// Proactive push bridge: bindings decide whether an IM user has an inbox,
	// *im.Service supplies the live channel. Provided as a singleton so the
	// reminder tick and future SOP progress notices share one instance.
	//
	// 这里没有环：PushService 只依赖 (IMBindingRepository, *im.Service)，而
	// *im.Service 不依赖 PushService——识别/反馈适配器是在下面的 Invoke 里
	// 用 setter 补的，不是构造参数。
	must(container.Provide(func(
		bindings interfaces.IMBindingRepository,
		imService *imPkg.Service,
		audit *repository.PushLogRepository,
		cfg *config.Config,
		rdb *redis.Client,
		contextTokens interfaces.IMContextTokenStore,
	) *imPkg.PushService {
		quietHours, dailyLimit := "", 0
		if cfg != nil && cfg.IM != nil {
			quietHours, dailyLimit = cfg.IM.PushQuietHours, cfg.IM.PushDailyLimit
		}
		policy, err := imPkg.ParsePushPolicy(quietHours, dailyLimit)
		if err != nil {
			logger.Warnf(context.Background(), "[IM] 主动推送打扰策略配置非法，已回落默认：%v", err)
		}
		// Redis 让每日打扰预算在多副本间共享；未配置 Redis 时退化为进程内计数。
		return imPkg.NewPushService(bindings, imService).WithPolicy(policy).WithRedis(rdb).WithAudit(audit).
			WithContextTokenStore(contextTokens)
	}))
	// 推送审计仓储（实现 types.PushLogWriter）；同时供推送写入与记录页读取。
	must(container.Provide(repository.NewPushLogRepository))
	must(container.Invoke(registerIMService))
	must(container.Invoke(wireProfileHooks))
	// IM 主动触发：进程内周期任务调度，当前注册待办到期提醒（每 5 分钟一批）。
	must(container.Invoke(startBackgroundJobs))
	must(container.Provide(handler.NewIMHandler))
	must(container.Provide(handler.NewIMBindingHandler))
	must(container.Provide(handler.NewEmbedChannelHandler))
	must(container.Provide(handler.NewMCPEndpointHandler))
	must(container.Provide(handler.NewWeKnoraCloudHandler))
	// PM 工作站聚合 Handler（Task 12）
	must(container.Provide(handler.NewPMHandler))

	// ---- SOP 工作台装配（T21）----
	// 执行器注册表 → 引擎 → 审批服务 → HTTP 处理器；生命周期由 startSOPEngine 启动。
	// CLI 技能物化：把节点启用的技能按租户安装清单写进运行工作区，
	// 让本地 CLI 能直接读取 SKILL.md 与脚本（平台智能体走 skills.Manager）。
	must(container.Provide(func(
		skills repository.TenantSkillRepository, storage interfaces.StorageBackendResolver,
	) *sop.CLISkillStager {
		return sop.NewCLISkillStager(skills, sop.NewStorageSkillBundleLoader(storage))
	}))
	must(container.Provide(func(
		sessions interfaces.SessionService, messages interfaces.MessageService,
		agents interfaces.CustomAgentRepository, broker *hitl.Broker,
		skillStager *sop.CLISkillStager,
		sandboxMgr sandbox.Manager, sandboxResolver sandbox.TenantSandboxResolver,
		pinner *service.SessionSandboxPinner, policy service.WorkspaceSandboxPolicy,
		hostSandbox service.HostSandboxManager,
	) *sopexecutor.Registry {
		reg := sopexecutor.NewRegistry()
		reg.Register(sopexecutor.NewAgentProvider(sopexecutor.AgentDeps{
			Sessions:    sessions,
			Messages:    messages,
			QA:          sessions,
			Suspensions: sop.NewSuspensionBridge(broker),
			Agents:      agents,
			// 必须显式注入结果槽与登记表：二者为 nil 时执行器判定「未装配提交通道」，
			// 会跳过读取 submit_node_result，模型提交的门禁结论与 route 分支标签被整体忽略。
			Results: sopexecutor.DefaultResultSlots(),
			Submits: sopexecutor.DefaultSubmitBindings(),
			// 平台智能体跑在沙箱里，任务书里的宿主机工作区路径要靠这层桥映射，
			// 否则模型写不出产物（沙箱里没有 /sop-workspaces）。
			Sandbox: service.NewSOPSandboxBridge(
				sandboxMgr, sandboxResolver, pinner, policy, hostSandbox,
			),
		}))
		reg.Register(sopexecutor.NewScriptProvider())
		// 10 种本地 CLI 执行器（T29–T32 的适配器）：注册即出现在执行器清单里，
		// 节点选了对应 cli_kind 才真正被执行。
		for _, a := range []sopcli.Adapter{
			sopcli.ClaudeAdapter{}, sopcli.OpencodeAdapter{}, sopcli.CursorAdapter{}, sopcli.AgyAdapter{},
			sopcli.KimiAdapter{}, sopcli.PiAdapter{}, sopcli.DshAdapter{}, sopcli.ZcodeAdapter{},
			sopcli.CodebuddyAdapter{}, sopcli.CodexAdapter{},
		} {
			reg.Register(&sopcli.CLIProvider{A: a, Stager: skillStager})
		}
		return reg
	}))
	must(container.Provide(func(
		mcps interfaces.MCPServiceRepository, skills repository.TenantSkillRepository,
		agents interfaces.CustomAgentRepository,
	) *sop.RealInventory {
		// 注入角色仓储：清单会携带可用角色及其技能范围，用于按角色收窄技能选择。
		return sop.NewRealInventory(mcps, skills).WithRoles(agents)
	}))
	must(container.Provide(func(
		agents interfaces.CustomAgentRepository, projects interfaces.SopProjectRepository,
		items interfaces.SopItemRepository, mcps interfaces.MCPServiceRepository,
		skills repository.TenantSkillRepository,
		kbs interfaces.KnowledgeBaseRepository, creds interfaces.SopCredentialRepository,
	) *sop.ContextResolver {
		return sop.NewContextResolver(sop.ResolverDeps{
			Agents: agents, Projects: projects, Items: items, MCPs: mcps, Skills: skills,
			KBs: kbs, Credentials: creds,
		})
	}))
	must(container.Provide(func(
		templates interfaces.SopTemplateRepository, projects interfaces.SopProjectRepository,
		items interfaces.SopItemRepository, inv *sop.RealInventory,
	) *sop.TemplateService {
		// 注入事项仓储：删除模板前校验是否还有未闭环事项在用；
		// 注入真实清单：发布前拦截 AI 编造的技能/MCP 引用。
		return sop.NewTemplateService(templates, projects).WithItems(items).WithInventory(inv)
	}))
	must(container.Provide(func(
		templates interfaces.SopTemplateRepository, runs interfaces.SopRunRepository,
		projects interfaces.SopProjectRepository, items interfaces.SopItemRepository,
		itemSvc *sop.ItemService, inv *sop.RealInventory,
	) *sop.RunService {
		// 创建运行后回写事项的最近运行 id，并记一条「触发运行」业务活动；
		// 创建前按真实清单校验技能/MCP 是否存在。
		return sop.NewRunService(templates, runs, projects, items).
			WithLaunchLogger(itemSvc).WithInventory(inv)
	}))
	must(container.Provide(sop.NewEventHub))
	// AI 助手：问答复用 AgentQA 运行时（会话/消息/技能/MCP），事项读与澄清写用真实服务。
	must(container.Provide(func(
		sessions interfaces.SessionService, messages interfaces.MessageService,
		models interfaces.ModelService,
		agents interfaces.CustomAgentService, cfg *config.Config,
	) sop.Runner {
		return sop.NewQARunner(sop.QADeps{
			Sessions: sessions, Messages: messages, QA: sessions, Models: models,
			Agents:  sopAgentProvider{inner: agents},
			Prompts: sopPromptResolver{inner: cfg},
		})
	}))
	must(container.Provide(func(
		runner sop.Runner, items *sop.ItemService, extras interfaces.SopItemExtraRepository,
		templates interfaces.SopTemplateRepository,
	) *sop.AIService {
		// 分析结论回写事项 domain_data：分析入口不再「只开会话、结论留在对话页」。
		// templates 供拆解附带模板匹配结论与独立匹配端点使用。
		return sop.NewAIService(runner, items, extras).WithItemWriter(items).WithTemplates(templates)
	}))
	must(container.Provide(func(creds interfaces.SopCredentialRepository) *sop.CredentialService {
		return sop.NewCredentialService(creds)
	}))
	// 连接凭据与 action 节点执行器（阶段一通用自动化）。
	must(container.Provide(func(
		conns interfaces.SopConnectionCredentialRepository,
	) *sop.ConnectionCredentialService {
		return sop.NewConnectionCredentialService(conns)
	}))
	must(container.Provide(func(
		conns interfaces.SopConnectionCredentialRepository,
		notices *service.NotificationService, pushSvc *imPkg.PushService,
		bindings interfaces.IMBindingRepository, knowledge interfaces.KnowledgeService,
		items interfaces.SopItemRepository, projects interfaces.SopProjectRepository,
	) *sop.ActionService {
		return sop.NewActionService(sop.ActionDeps{
			Connections: conns, Notify: notices, Push: pushSvc, Bindings: bindings,
			Knowledge: knowledge, Items: items, Projects: projects,
		})
	}))
	must(container.Provide(func(
		triggers interfaces.SopTriggerRepository, items interfaces.SopItemRepository,
		runSvc *sop.RunService, templates interfaces.SopTemplateRepository,
	) *sop.TriggerService {
		return sop.NewTriggerService(sop.TriggerDeps{
			Triggers: triggers, Items: items, Runs: runSvc, Templates: templates,
		})
	}))
	must(container.Provide(func(
		eps interfaces.MCPEndpointRepository, runs interfaces.SopRunRepository,
	) *sop.MCPProvisioner {
		// MCP 地址读配置里的服务地址；未配置时用本地默认（8777 之外的 /mcp 路由同源）。
		return sop.NewMCPProvisioner(eps, mcpEndpointBaseURL()).WithRunLookup(runs)
	}))
	must(container.Provide(func(
		triggers interfaces.SopTriggerRepository, items interfaces.SopItemRepository,
		runSvc *sop.RunService, templates interfaces.SopTemplateRepository,
	) *sop.TriggerScheduler {
		return sop.NewTriggerScheduler(sop.TriggerDeps{
			Triggers: triggers, Items: items, Runs: runSvc, Templates: templates,
		})
	}))
	// 事项级定时（与项目级批量触发互斥的另一套语义）：准入、派发、连败止损都在这个服务里。
	// 调度循环、引擎的运行收口回调、HTTP 端点必须共用同一实例，故只 Provide 服务，
	// 调度器从它派生。
	must(container.Provide(func(
		items interfaces.SopItemRepository, projects interfaces.SopProjectRepository,
		runs interfaces.SopRunRepository, runSvc *sop.RunService,
		templates interfaces.SopTemplateRepository,
		notices *service.NotificationService, pushSvc *imPkg.PushService,
		bindings interfaces.IMBindingRepository,
	) *sop.ItemScheduleService {
		return sop.NewItemScheduleService(sop.ItemScheduleDeps{
			Items: items, Projects: projects, Runs: runs, RunSvc: runSvc, Templates: templates,
			// 收件人取事项负责人：定时运行的 CreatedBy 是 system，不能走引擎那套反查。
			Notify: func(ctx context.Context, tenantID uint64, userID, itemID, title, body string) {
				notices.Notify(ctx, &types.Notification{
					TenantID: tenantID, UserID: userID, Kind: "sop_schedule",
					Title: title, Body: body,
					SourceType: "sop_item", SourceID: itemID,
					Link: "/platform/sop/items/" + itemID,
				})
				sop.NotifyIM(ctx, pushSvc, bindings, sop.NotifyInput{
					TenantID: tenantID, CreatorID: userID, Kind: "sop_schedule",
					Title: title, Body: body, RefID: itemID,
				})
			},
		})
	}))
	must(container.Provide(func(svc *sop.ItemScheduleService) *sop.ItemScheduleScheduler {
		return sop.NewItemScheduleScheduler(svc)
	}))
	must(container.Provide(func(
		runs interfaces.SopRunRepository, items interfaces.SopItemRepository,
		projects interfaces.SopProjectRepository, knowledge interfaces.KnowledgeService,
	) *sop.ArchiveService {
		return sop.NewArchiveService(sop.ArchiveDeps{
			Runs: runs, Items: items, Projects: projects, Knowledge: knowledge,
		})
	}))
	must(container.Provide(func(
		projects interfaces.SopProjectRepository, items interfaces.SopItemRepository,
		extras interfaces.SopItemExtraRepository, runs interfaces.SopRunRepository,
		templates interfaces.SopTemplateRepository, db *gorm.DB,
	) *sop.ItemService {
		// 事项详情「会话」tab 需要按 description 前缀找分析会话/节点会话。
		// templates 用于校验 custom 模式下绑定的模板确实是已发布模板。
		return sop.NewItemService(projects, items, extras, runs).
			WithSessions(repository.NewSopSessionLister(db)).
			WithTemplates(templates)
	}))
	// 重开闭环事项时联动暂停定时。不能写进上面的 provider：ItemScheduleService 已依赖
	// RunService，而 RunService 依赖 ItemService，直接取会形成构造环，故等两者都建好后再注入。
	must(container.Invoke(func(itemSvc *sop.ItemService, sched *sop.ItemScheduleService) {
		itemSvc.WithSchedule(sched)
	}))
	// 会议室 → SOP 联动的窄接口适配：会议室只依赖 SOPItemWriter，不感知 SOP 仓储与引擎。
	must(container.Provide(func(items *sop.ItemService) service.SOPItemWriter { return items }))
	// 智能体直调 SOP 的窄门面（子项目 C / Task 6）：只依赖仓储 + Run/Item 服务，
	// 不持有引擎，所以能排在引擎之前构造。真正生效靠下面的 Invoke 把适配器塞进
	// agentService——绑定 IM 会话在每轮 RegisterSOPTools 时才拿到工具。
	must(container.Provide(func(
		projects interfaces.SopProjectRepository, templates interfaces.SopTemplateRepository,
		runs interfaces.SopRunRepository, runSvc *sop.RunService, itemSvc *sop.ItemService,
	) *sop.Assistant {
		return sop.NewAssistant(projects, templates, runs, runSvc, itemSvc)
	}))
	must(container.Invoke(wireSOPToolsToAgents))
	must(container.Invoke(wireProfileToolsToAgents))
	must(container.Invoke(wireMeetingProfile))
	// 项目黑板与简报（T59/T60/T61）：黑板是唯一事实来源，简报只是它的投影。
	// 依赖方向固定为 BriefService ← NotesService ← Engine.OnRunFinal，无环。
	must(container.Provide(func(
		projects interfaces.SopProjectRepository, notes interfaces.SopProjectNoteRepository,
		items *sop.ItemService, knowledge interfaces.KnowledgeService,
	) *sop.BriefService {
		return sop.NewBriefService(sop.BriefDeps{
			Projects: projects, Notes: notes, Items: items, Knowledge: knowledge,
		})
	}))
	must(container.Provide(func(
		projects interfaces.SopProjectRepository, notes interfaces.SopProjectNoteRepository,
		runs interfaces.SopRunRepository, items *sop.ItemService, brief *sop.BriefService,
	) *sop.NotesService {
		return sop.NewNotesService(sop.NoteDeps{
			Projects: projects, Notes: notes, Items: items, Runs: runs,
			OnRecord: brief.Trigger,
		})
	}))
	must(container.Provide(func(
		models interfaces.ModelService,
	) *sop.ContentJudgeService {
		return sop.NewContentJudgeService(sop.ContentJudgeDeps{Models: models})
	}))
	must(container.Provide(func(
		runs interfaces.SopRunRepository, templates interfaces.SopTemplateRepository,
		projects interfaces.SopProjectRepository, items interfaces.SopItemRepository,
		extras interfaces.SopItemExtraRepository, registry *sopexecutor.Registry,
		resolver *sop.ContextResolver, notices *service.NotificationService,
		broker *hitl.Broker, itemSvc *sop.ItemService, hub *sop.EventHub,
		archive *sop.ArchiveService, mcpProv *sop.MCPProvisioner, notesSvc *sop.NotesService,
		briefSvc *sop.BriefService, notesRepo interfaces.SopProjectNoteRepository,
		contentJudge *sop.ContentJudgeService, itemSchedule *sop.ItemScheduleService,
		// IM 回传（子项目 C）：终态/待审批在站内通知之后补一条 IM 消息。
		pushSvc *imPkg.PushService, bindings interfaces.IMBindingRepository,
		// action 节点执行器（HTTP / 通知 / 知识库写入）。
		actionExec *sop.ActionService,
		compileSvc interfaces.CompileService,
	) *sopengine.Engine {
		return sopengine.NewEngine(sopengine.Deps{
			Runs: runs, Templates: templates, Projects: projects, Items: items,
			Extras: extras, Registry: registry, Resolver: resolver,
			// 事项状态唯一写入口：引擎只经 ItemStatusUpdater 调 UpdateStatus。
			ItemStatus: itemSvc,
			// 工作区根目录：优先 SOP_WORKSPACES_DIR；容器部署内置了可写的
			// /sop-workspaces 挂载点时直接使用它，避免默认写到只读的 /config。
			WorkspaceRoot: sopWorkspaceRoot(),
			Notify: func(ctx context.Context, tenantID uint64, kind, title, body, refID string) {
				// 通知必须落到人身上（NotificationService 对空 UserID 直接丢弃）：
				// 收件人优先运行创建者；SOP 任务/定时派发的 system 占位回落事项归属人，
				// 仍读不到就跳过，绝不广播。
				run, err := runs.GetRun(ctx, tenantID, refID)
				if err != nil || run == nil {
					return
				}
				recipient := sop.RunOwnerUserID(ctx, items, run)
				if recipient == "" {
					return
				}
				notices.Notify(ctx, &types.Notification{
					TenantID: tenantID, UserID: recipient, Kind: kind, Title: title, Body: body,
					SourceType: "sop", SourceID: refID, Link: "/platform/sop/runs/" + refID,
				})
				// 站内通知之后补一条 IM 消息：收件人无 active 绑定时内部直接 no-op。
				sop.NotifyIM(ctx, pushSvc, bindings, sop.NotifyInput{
					TenantID: tenantID, CreatorID: recipient,
					Kind: kind, Title: title, Body: body, RefID: refID,
				})
			},
			// 指定审批人/超时提醒/升级通知：逐个收件人落站内通知并补 IM，空 id 跳过，绝不广播。
			NotifyUsers: func(
				ctx context.Context, tenantID uint64, userIDs []string, kind, title, body, refID string,
			) {
				seen := make(map[string]bool, len(userIDs))
				for _, raw := range userIDs {
					userID := strings.TrimSpace(raw)
					if userID == "" || seen[userID] {
						continue
					}
					seen[userID] = true
					notices.Notify(ctx, &types.Notification{
						TenantID: tenantID, UserID: userID, Kind: kind, Title: title, Body: body,
						SourceType: "sop", SourceID: refID, Link: "/platform/sop/runs/" + refID,
					})
					sop.NotifyIM(ctx, pushSvc, bindings, sop.NotifyInput{
						TenantID: tenantID, CreatorID: userID,
						Kind: kind, Title: title, Body: body, RefID: refID,
					})
				}
			},
			Prompts:           sop.NewPromptBridge(broker),
			SuspensionPrompts: sop.NewPromptBridge(broker),
			// 节点流事件与状态变更推到 SSE 订阅方（同一进程内的 EventHub）。
			EventSink: hub.Publish,
			// 产物自动归档（节点开 auto_ingest 且门禁通过时触发；失败只记日志）。
			AutoIngest: archive.IngestNodeArtifacts,
			// CLI 节点的受限 Know MCP 端点（检索 + 工作区读写）。
			MCP: mcpProv,
			// 运行收口（成功/失败/取消）后回收该运行签发的端点，避免表内只增不减。
			ReleaseMCP: mcpProv.ReleaseRun,
			// 模板节点声明 produces_child_items 时，门禁通过后建子事项（split_source=template）。
			CreateItems: func(ctx context.Context, run *types.SopRun, specs []types.SopChildItemSpec) error {
				_, err := itemSvc.CreateChildItems(ctx, run.TenantID, run.ItemID, specs, types.SopSplitSourceTemplate)
				return err
			},
			// 每个节点执行前注入「项目现状」块并把简报物化到 inputs/project-brief.md。
			BriefProvider: briefSvc,
			CompileRefs:   compileSvc,
			Notes:         notesRepo,
			// 交付物内容的 AI 校验：异常一律在引擎侧放行，不会卡住运行。
			ContentJudge: contentJudge.Judge,
			// action 节点：HTTP 请求 / 站内+IM 通知 / 知识库写入。
			Action: actionExec,
			// 运行收口后写一条项目黑板摘要（失败只记日志，不影响运行结论）。
			OnRunFinal: func(ctx context.Context, run *types.SopRun) {
				if err := notesSvc.RecordRunFinal(ctx, run); err != nil {
					log.Printf("[sop-container] 运行 %s 黑板摘要失败：%v", run.ID, err)
				}
				// 定时事项的成功次数 / 连败止损：只认 trigger_kind=item_schedule 的轮次。
				itemSchedule.RecordRunResult(ctx, run)
			},
		})
	}))
	must(container.Provide(func(
		eng *sopengine.Engine, extras interfaces.SopItemExtraRepository,
		runs interfaces.SopRunRepository, projects interfaces.SopProjectRepository,
		items interfaces.SopItemRepository, db *gorm.DB,
	) *sop.ApprovalService {
		return sop.NewApprovalService(eng, extras).WithAggregateSources(sop.AggregateDeps{
			Runs: runs, Projects: projects, Items: items,
			Prompts: sop.NewOpenPromptLister(db), Automations: sop.NewAutomationApprovalLister(db),
			DB: db,
		})
	}))
	// 审批中心待办巡检：事件推送漏发时按未发送审计补发微信提醒。
	must(container.Provide(func(
		db *gorm.DB, pushSvc *imPkg.PushService, pushLog *repository.PushLogRepository,
		items interfaces.SopItemRepository,
	) *sop.ApprovalReminderService {
		return sop.NewApprovalReminderService(sop.ApprovalReminderDeps{
			DB: db, Pusher: pushSvc, Sent: pushLog, Items: items,
		})
	}))
	must(container.Provide(func(
		projects interfaces.SopProjectRepository, runs interfaces.SopRunRepository,
		items *sop.ItemService, templates *sop.TemplateService,
		runSvc *sop.RunService, eng *sopengine.Engine, hub *sop.EventHub,
		ai *sop.AIService, aiRunner sop.Runner,
		approvals *sop.ApprovalService, triggers interfaces.SopTriggerRepository,
		creds interfaces.SopCredentialRepository, credSvc *sop.CredentialService,
		trigger *sop.TriggerService, itemSchedule *sop.ItemScheduleService,
		ingest *sop.ArchiveService, notes *sop.NotesService, brief *sop.BriefService,
		kbSvc interfaces.KnowledgeBaseService, modelSvc interfaces.ModelService,
		agentSvc interfaces.CustomAgentService, inv *sop.RealInventory,
		connCreds *sop.ConnectionCredentialService,
		compileSvc interfaces.CompileService,
	) *handler.SOPHandler {
		return handler.NewSOPHandler(handler.SOPHandlerDeps{
			Projects: projects, Runs: runs, Items: items, Templates: templates,
			RunSvc: runSvc, Engine: eng, Hub: hub, AIService: ai, AIRunner: aiRunner,
			Approvals: approvals, Triggers: triggers, Creds: creds, CredSvc: credSvc,
			Trigger: trigger, Schedule: itemSchedule, Ingest: ingest,
			ConnCreds: connCreds,
			Notes:     notes, Brief: brief, KBSvc: kbSvc, ModelSvc: modelSvc, Agents: agentSvc,
			CompileSvc: compileSvc,
			Inventory:  inv,
			CredDelete: func(ctx context.Context, tenantID uint64, id string) error {
				return creds.Delete(ctx, tenantID, id)
			},
		})
	}))
	logger.Debugf(ctx, "[Container] HTTP handlers registered")

	// SOP 侧启动动作必须排在全部 Provider 之后：dig 的 Invoke 依赖解析只认
	// 已登记的 Provider，放在 Engine/TriggerScheduler 的 Provide 之前会报
	// 「missing type: *engine.Engine」。
	//
	// 只有后台 worker 才推进 SOP。会议实例（WeKnora-meeting）与主应用共用同一
	// 业务库，运行租约是**库级**竞争、不由 asynq 队列隔离：只关 asynq 却留着
	// SOP 引擎，会议实例（没有安装任何 CLI）会抢到运行，把节点判成「未检测到 pi」。
	// 因此这里复用同一口径：不消费队列的进程也不推进 SOP。
	if sopEngineEnabled() {
		must(container.Invoke(startSOPEngine))
		must(container.Invoke(startSOPTriggerScheduler))
		must(container.Invoke(startSOPItemScheduleScheduler))
		must(container.Invoke(startSOPApprovalReminder))
		must(container.Invoke(startSOPMCPEndpointReaper))
	} else {
		logger.Infof(ctx,
			"[SOPEngine] disabled: this process does not consume background tasks; "+
				"runs will be advanced by the main worker instance")
	}
	// SOP 工具组：给 MCP 服务端注入模板/运行/引擎依赖（工具本身在 NewServer 已注册）。
	must(container.Invoke(func(
		srv *mcpserver.Server, templates interfaces.SopTemplateRepository,
		runs interfaces.SopRunRepository, runSvc *sop.RunService, eng *sopengine.Engine,
	) {
		if srv != nil {
			srv.RegisterSOPTools(mcpserver.SOPToolDeps{
				Templates: templates, Runs: runs, RunSvc: runSvc, Engine: eng,
			})
		}
	}))
	// 编译外部依赖：Skill 注册器与安装器、组织目录、Neo4j 同步器、Wiki 仓储，
	// 在容器装配完成后注入，避免构造期循环依赖。
	must(container.Invoke(func(
		compileSvc interfaces.CompileService,
		skillSvc *service.TenantSkillService,
		orgSvc interfaces.OrganizationService,
		graphSync interfaces.CompileGraphSyncRepository,
		wikiSvc interfaces.WikiPageService,
		metricsRepo interfaces.CompileMetricsRepository,
	) {
		if svc, ok := compileSvc.(*compilesvc.Service); ok {
			adapter := compileSkillRegistrar{svc: skillSvc}
			svc.SetSkillRegistrar(adapter)
			svc.SetSkillInstaller(adapter)
			svc.SetOrgDirectory(orgSvc)
			svc.SetGraphSyncer(graphSync)
			svc.SetWikiSourceRepository(wikiSvc)
			svc.SetSkillStatusProvider(adapter)
			svc.SetMetricsRepository(metricsRepo)
		}
	}))
	// Wiki 混合语义检索：注入模型服务与持久化向量索引仓储（为空时自动回退关键字检索）。
	must(container.Invoke(func(
		wikiSvc interfaces.WikiPageService,
		modelSvc interfaces.ModelService,
		wikiEmbeddingRepo interfaces.WikiPageEmbeddingRepository,
	) {
		service.SetWikiPageModelService(wikiSvc, modelSvc)
		service.SetWikiPageEmbeddingRepository(wikiSvc, wikiEmbeddingRepo)
	}))
	// MCP compile 工具组：给 MCP 服务端注入知识编译服务（工具本身在 NewServer 已注册）。
	must(container.Invoke(func(srv *mcpserver.Server, compileSvc interfaces.CompileService) {
		if srv != nil {
			srv.RegisterCompileTools(mcpserver.CompileToolDeps{Service: compileSvc})
		}
	}))
	// MCP web_search 工具：复用租户默认搜索服务商（供外部 MCP 客户端与 SOP CLI 节点使用）。
	must(container.Invoke(func(
		srv *mcpserver.Server, webSearch interfaces.WebSearchService,
		providers interfaces.WebSearchProviderRepository,
	) {
		if srv != nil {
			srv.RegisterWebSearchTools(mcpserver.WebSearchToolDeps{
				Service: webSearch, Providers: providers,
			})
		}
	}))

	// Wire the chat package's local image resolver so multimodal chat can read
	// local:// images that live under a tenant's configured storage PathPrefix
	// (which is not encoded in the local:// URL).
	must(container.Invoke(registerChatLocalImageResolver))

	// Router configuration
	logger.Debugf(ctx, "[Container] Registering router and starting task server...")
	must(container.Provide(router.NewRouter))
	if redisAvailable {
		// WEKNORA_ASYNQ_WORKER=false 时本进程只保留 asynq.Client（入队）与 HTTP，
		// 不注册 asynq 消费端，避免与主应用抢同一个队列（会议实例即用此模式）。
		// 注意不能靠去掉 REDIS_ADDR 实现：那会降级成 Lite 模式，既无法入队自己的
		// 转写/回音壁任务，又会在启动时按单机逻辑重置知识处理任务。
		if asynqWorkerEnabled() {
			must(container.Invoke(router.RunAsynqServer))
		}
	} else {
		must(container.Invoke(router.RegisterSyncHandlers))
	}
	// Wiki operation rows are durable, while their wake-up triggers may be
	// lost across a process restart (always in Lite mode, and in Redis mode if
	// persistence succeeded immediately before trigger enqueue failed). Re-arm
	// them only after the matching handlers are ready.
	must(container.Invoke(recoverPendingWikiTasks))
	must(container.Invoke(recoverOrphanAgentEvalRuns))

	// BrowserSkill is registered when its manager is constructed, which is
	// early, so reverse-order cleanup would run it last. Force the manager
	// to exist, then run that hook first so a slow cron stop cannot leave
	// the daemon alive until the process is killed.
	must(container.Invoke(func(cleaner interfaces.ResourceCleaner, _ *browserskill.Manager) {
		cleaner.Promote("BrowserSkill")
	}))
	must(container.Invoke(startShellJobSweeper))
	// Background shell jobs shut down before the database and streams: their
	// watchers write terminal state locally and must not race the cleanup that
	// follows. Cleanup runs in reverse, so promote runs them first. A missing
	// name is a no-op, so the web build can invoke this without a local hook.
	must(container.Invoke(func(cleaner interfaces.ResourceCleaner, _ *service.ShellJobService) {
		cleaner.Promote("LocalShellJobs")
	}))

	logger.Infof(ctx, "[Container] Container initialization completed successfully")
	return container
}

// registerChatLocalImageResolver wires the chat package's LocalImageResolver
// hook. Stored local:// URLs are relative to the resolved storage base dir and
// do NOT encode the owning tenant's configured PathPrefix, so resolving them to
// disk bytes requires rebuilding the FileService from that tenant's storage
// config. The owning tenant is parsed from the URL's first path segment, which
// correctly handles cross-tenant shared resources (e.g. shared KB images).
func registerChatLocalImageResolver(
	tenantRepo interfaces.TenantRepository,
	storageResolver interfaces.StorageBackendResolver,
	resourceCatalog interfaces.ResourceCatalog,
) {
	api.LocalImageResolver = func(storageURL string) ([]byte, bool) {
		// The object storage clients bound connection setup but leave the
		// transfer to this context, so give it a deadline: a chat turn must
		// not hang on one image whose download stalls.
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		physicalPath, resource, err := resourceCatalog.ResolvePath(ctx, storageURL)
		if err != nil {
			return nil, false
		}
		tenantID := secutils.ParseTenantIDFromStoragePath(physicalPath)
		if resource != nil {
			tenantID = resource.TenantID
		}
		if tenantID == 0 {
			return nil, false
		}
		tenant, err := tenantRepo.GetTenantByID(ctx, tenantID)
		if err != nil || tenant == nil {
			return nil, false
		}
		baseDir := strings.TrimSpace(os.Getenv("LOCAL_STORAGE_BASE_DIR"))
		backendID, inner, scoped := types.ParseStorageBackendPath(physicalPath)
		if resource != nil && resource.StorageBackendID != "" {
			backendID = resource.StorageBackendID
		}
		providerPath := physicalPath
		if scoped {
			providerPath = inner
		}
		provider := types.ParseProviderScheme(providerPath)
		if provider == "" {
			provider = "local"
		}
		fileSvc, _, err := storageResolver.ResolveFileService(ctx, tenant, backendID, provider, baseDir)
		if err != nil {
			return nil, false
		}
		rc, err := fileSvc.GetFile(ctx, physicalPath)
		if err != nil {
			return nil, false
		}
		defer rc.Close()
		data, err := io.ReadAll(rc)
		if err != nil {
			return nil, false
		}
		return data, true
	}
}

// must is a helper function for error handling
// Panics if the error is not nil, useful for configuration steps that must succeed
// Parameters:
//   - err: Error to check
func must(err error) {
	if err != nil {
		panic(err)
	}
}

// initLangfuse initializes the Langfuse ingestion client.
// Configuration is read from LANGFUSE_* environment variables (see
// website-docs/03-features/16-observability.md). Returns a disabled manager if credentials are absent —
// never an error — so deployments that don't use Langfuse are unaffected.
func initLangfuse() (*langfuse.Manager, error) {
	cfg := langfuse.LoadConfigFromEnv()
	return langfuse.Init(cfg)
}

// defaultModelMaxConcurrency is the per-model cap on concurrent background
// (ingestion/enrichment) chat calls when WEKNORA_MODEL_MAX_CONCURRENCY /
// model.max_concurrency is unset. summary / question / graph enrichment all
// share the same model, so this bounds their combined pressure on one provider
// across every replica. Interactive chat is never gated.
const defaultModelMaxConcurrency = 32

// resolveModelMaxConcurrency reads the per-model background concurrency limit
// from system settings / env, defaulting to defaultModelMaxConcurrency when
// unset. A configured value of 0 (or negative) is honoured and disables the
// governor — that is the supported way to turn throttling off via config/env.
func resolveModelMaxConcurrency(ss interfaces.SystemSettingService) int {
	if ss == nil {
		return defaultModelMaxConcurrency
	}
	return int(ss.GetInt(context.Background(), "model.max_concurrency",
		"WEKNORA_MODEL_MAX_CONCURRENCY", int64(defaultModelMaxConcurrency)))
}

// registerModelConcurrencyLimiter builds the Redis-backed per-model background
// concurrency governor (chat + vlm) and installs it. Only available with Redis
// (the shared semaphore backend); Lite mode uses registerLiteModelConcurrencyLimiter.
func registerModelConcurrencyLimiter(rdb *redis.Client, ss interfaces.SystemSettingService) {
	limit := resolveModelMaxConcurrency(ss)
	limiter.SetGovernor(limiter.NewRedisLimiter(rdb), limit)
	if limit <= 0 {
		logger.Infof(context.Background(),
			"[ModelLimiter] background concurrency governor DISABLED (model.max_concurrency<=0)")
		return
	}
	logger.Infof(context.Background(),
		"[ModelLimiter] background model concurrency governed per-model, limit=%d (distributed via redis)", limit)
}

// registerLiteModelConcurrencyLimiter installs an in-process per-model governor
// for Lite mode (no Redis). Lite runs a single process, so an in-process
// semaphore is sufficient to keep a background ingestion storm from bursting
// the whole worker pool against one provider.
func registerLiteModelConcurrencyLimiter(ss interfaces.SystemSettingService) {
	limit := resolveModelMaxConcurrency(ss)
	limiter.SetGovernor(limiter.NewLocalLimiter(), limit)
	if limit <= 0 {
		logger.Infof(context.Background(),
			"[ModelLimiter] background concurrency governor DISABLED (model.max_concurrency<=0)")
		return
	}
	logger.Infof(context.Background(),
		"[ModelLimiter] background model concurrency governed per-model, limit=%d (in-process, lite mode)", limit)
}

// asynqWorkerEnabled 报告本进程是否应消费 asynq 队列。
//
// 默认 true，只有显式设置 WEKNORA_ASYNQ_WORKER=false 才关闭。会议实例
// （WeKnora-meeting）会设置它：它和主应用共用同一 Redis 与业务库，如果两个
// 进程都消费 meeting 队列，同一条转写任务会随机落到任一实例上，日志与排障
// 都被割裂。关掉后它仍保留 asynq.Client 可以入队，只是不再抢任务。
//
// 刻意不复用「去掉 REDIS_ADDR」这条路径：那会把实例降级成 Lite 模式
// （进程内 SyncTaskExecutor），会议实例既无法入队自己的转写/回音壁任务，
// 又会在启动时按单机逻辑重置知识处理任务，误伤主应用正在执行的任务。
func asynqWorkerEnabled() bool {
	raw := strings.TrimSpace(os.Getenv("WEKNORA_ASYNQ_WORKER"))
	if raw == "" {
		return true
	}
	switch strings.ToLower(raw) {
	case "false", "0", "no", "off":
		logger.Infof(context.Background(),
			"[Asynq] worker disabled by WEKNORA_ASYNQ_WORKER=%s; this process only enqueues, never consumes", raw)
		return false
	default:
		return true
	}
}

// sopEngineEnabled 报告本进程是否应推进 SOP 运行。
//
// 与 asynqWorkerEnabled 同一口径：SOP 运行租约在业务库里按行抢占，不看队列，
// 所以「不消费队列的进程」也必须不推进 SOP，否则会议实例会抢到运行并用它自己
// 那套缺失的 CLI 环境去执行节点（表现为「未检测到 pi 命令」）。
func sopEngineEnabled() bool {
	return asynqWorkerEnabled()
}

func initRedisClient() (*redis.Client, error) {
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		logger.Infof(context.Background(), "[Redis] No REDIS_ADDR configured, Redis disabled (Lite mode)")
		return nil, nil
	}
	db, err := strconv.Atoi(os.Getenv("REDIS_DB"))
	if err != nil {
		db = 0
	}

	client := redis.NewClient(&redis.Options{
		Addr:      redisAddr,
		Username:  os.Getenv("REDIS_USERNAME"),
		Password:  os.Getenv("REDIS_PASSWORD"),
		DB:        db,
		TLSConfig: common.RedisTLSConfig(),
	})

	_, err = client.Ping(context.Background()).Result()
	if err != nil {
		return nil, fmt.Errorf("连接Redis失败: %w", err)
	}

	return client, nil
}

// initDatabase initializes database connection
// Creates and configures database connection based on environment configuration
// Supports multiple database backends (PostgreSQL)
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured database connection
//   - Error if connection fails
func initDatabase(cfg *config.Config) (*gorm.DB, error) {
	var dialector gorm.Dialector
	var migrateDSN string
	var sqliteDBPath string
	switch os.Getenv("DB_DRIVER") {
	case "postgres":
		// DSN for GORM (key-value format)
		// connect_timeout=5：容器内嵌 DNS（127.0.0.11）曾出现 UDP 解析超时，
		// 无超时限制会让新建连接长时间挂起，进而拖垮依赖 DB 的所有接口。
		gormDSN := fmt.Sprintf(
			"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s connect_timeout=5 TimeZone=UTC",
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_NAME"),
			"disable",
		)
		dialector = postgres.Open(gormDSN)

		// DSN for golang-migrate (URL format)
		// URL-encode password to handle special characters like !@#
		dbPassword := os.Getenv("DB_PASSWORD")
		encodedPassword := url.QueryEscape(dbPassword)

		// Check if postgres is in RETRIEVE_DRIVER to determine skip_embedding
		retrieveDriver := strings.Split(os.Getenv("RETRIEVE_DRIVER"), ",")
		skipEmbedding := "true"
		if slices.Contains(retrieveDriver, "postgres") {
			skipEmbedding = "false"
		}
		logger.Infof(context.Background(), "Skip embedding: %s", skipEmbedding)

		migrateDSN = fmt.Sprintf(
			"postgres://%s:%s@%s:%s/%s?sslmode=disable&connect_timeout=5&options=-c%%20app.skip_embedding=%s",
			os.Getenv("DB_USER"),
			encodedPassword, // Use encoded password
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_NAME"),
			skipEmbedding,
		)

		// Debug log (don't log password)
		logger.Infof(context.Background(), "DB Config: user=%s host=%s port=%s dbname=%s",
			os.Getenv("DB_USER"),
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_NAME"),
		)
	case "sqlite":
		dbPath := os.Getenv("DB_PATH")
		if dbPath == "" {
			dbPath = "./data/weknora.db"
		}
		if dir := filepath.Dir(dbPath); dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("failed to create SQLite data directory %s: %w", dir, err)
			}
		}
		sqlite_vec.Auto()
		dsn := dbPath + "?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on"
		dialector = sqlite.Open(dsn)
		sqliteDBPath = dbPath
		migrateDSN = "sqlite3://" + dbPath
		logger.Infof(context.Background(), "DB Config: driver=sqlite path=%s", dbPath)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", os.Getenv("DB_DRIVER"))
	}
	db, err := gorm.Open(dialector, &gorm.Config{
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
		Logger: newGormLogger(os.Stdout),
	})
	if err != nil {
		return nil, err
	}

	// Sanity check: dialect-specific code in services (notably the
	// vector_stores delete guard) compares Dialector.Name() to "postgres" /
	// "sqlite" string literals. A future driver swap that produces a
	// different name (e.g., a wrapper dialect for managed PG) would silently
	// fall back to the SQLite path, dropping the row-level X-lock. Catching
	// the mismatch at startup is loud and inexpensive.
	if name := db.Dialector.Name(); name != "postgres" && name != "sqlite" {
		return nil, fmt.Errorf(
			"unsupported gorm dialector %q; expected postgres or sqlite "+
				"(see vectorStoreService.isPostgres for impact)", name)
	}

	if os.Getenv("DB_DRIVER") == "sqlite" {
		sqlDB, err := db.DB()
		if err != nil {
			return nil, fmt.Errorf("failed to get underlying sql.DB: %w", err)
		}
		if err := sqlDB.Ping(); err != nil {
			return nil, fmt.Errorf("failed to ping SQLite database: %w", err)
		}
	}

	// Run database migrations automatically (optional, can be disabled via env var)
	// To disable auto-migration, set AUTO_MIGRATE=false
	// To enable auto-recovery from dirty state, set AUTO_RECOVER_DIRTY=true
	if os.Getenv("AUTO_MIGRATE") != "false" {
		logger.Infof(context.Background(), "Running database migrations...")

		autoRecover := os.Getenv("AUTO_RECOVER_DIRTY") != "false"
		migrationOpts := database.MigrationOptions{
			AutoRecoverDirty: autoRecover,
			SQLiteDBPath:     sqliteDBPath,
		}

		// Run base migrations (all versioned migrations including embeddings)
		// The embeddings migration will be conditionally executed based on skip_embedding parameter in DSN
		if err := database.RunMigrationsWithOptions(migrateDSN, migrationOpts); err != nil {
			// Log warning but don't fail startup - migrations might be handled externally
			logger.Warnf(context.Background(), "Database migration failed: %v", err)
			logger.Warnf(
				context.Background(),
				"Continuing with application startup. Please run migrations manually if needed.",
			)
		}

		// Post-migration: resolve __pending_env__ storage provider markers for historical KBs.
		// The SQL migration marks KBs that have documents but no provider with "__pending_env__";
		// we replace that with the actual STORAGE_TYPE from the environment.
		resolveStorageProviderPending(db)
		migrateLegacyStorageBackends(db)

		// Post-migration: declarative built-in models from config/builtin_models.yaml (optional).
		// The loader validates each row's catalog parameters through this hook;
		// the wiring lives here because internal/types cannot import the catalog.
		types.ValidateModelParameters = modelruntime.ValidateRow
		if err := types.LoadBuiltinModelsConfig(context.Background(), db, config.ConfigDir()); err != nil {
			logger.Warnf(context.Background(), "Load builtin models config failed: %v", err)
		}
	} else {
		logger.Infof(context.Background(), "Auto-migration is disabled (AUTO_MIGRATE=false)")
	}

	// Get underlying SQL DB object
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	// Configure connection pool parameters
	if os.Getenv("DB_DRIVER") == "sqlite" {
		// SQLite only supports one concurrent writer even in WAL mode.
		// Limiting to a single open connection serialises all DB access and
		// prevents "database is locked" errors from concurrent goroutines.
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxIdleConns(10)
		applyDBMaxOpenConns(context.Background(), sqlDB)
	}
	sqlDB.SetConnMaxLifetime(time.Duration(10) * time.Minute)

	return db, nil
}

// resolveStorageProviderPending replaces the "__pending_env__" sentinel in
// knowledge_bases.storage_provider_config with the actual STORAGE_TYPE from the environment.
// This runs once after SQL migrations to bind historical KBs to their real storage provider.
func resolveStorageProviderPending(db *gorm.DB) {
	storageType := strings.TrimSpace(os.Getenv("STORAGE_TYPE"))
	if storageType == "" {
		storageType = "local"
	}
	storageType = strings.ToLower(storageType)

	result := db.Exec(
		"UPDATE knowledge_bases SET storage_provider_config = ? WHERE "+
			"storage_provider_config IS NOT NULL AND storage_provider_config->>'provider' = "+
			"'__pending_env__'",
		fmt.Sprintf(`{"provider":"%s"}`, storageType),
	)
	if result.Error != nil {
		logger.Warnf(context.Background(), "Failed to resolve __pending_env__ storage providers: %v", result.Error)
	} else if result.RowsAffected > 0 {
		logger.Infof(context.Background(), "Resolved %d knowledge bases with __pending_env__ storage provider → %s", result.RowsAffected, storageType)
	}

	// Sync PostgreSQL sequences with actual MAX values to prevent duplicate key
	// errors. The old code assigned seq_id via SELECT MAX()+1 in application
	// code, which could push values past the DB sequence counter.
	syncSequences(db)

	// Reset any pending tasks left over from previous aborted runs (Lite App mode)
	resetPendingTasks(db)
}

// migrateLegacyStorageBackends backfills the storage_backends table from each
// workspace's legacy StorageEngineConfig (or environment defaults) and binds
// existing knowledge bases to the resulting backend.
//
// The table, columns and indexes are created by the SQL migrations
// (migrations/versioned/000068 for Postgres, migrations/sqlite/000000_init for
// SQLite); this step only handles data that cannot be expressed portably in
// SQL: environment snapshots, JSON→config mapping, AES-encrypted credentials,
// UUID generation and the per-startup refresh of env-backed aliases.
// The migration is idempotent: one legacy_alias row per tenant/provider.
func migrateLegacyStorageBackends(db *gorm.DB) {
	var tenants []*types.Tenant
	if err := db.Find(&tenants).Error; err != nil {
		logger.Warnf(context.Background(), "Failed to load workspaces for storage backend migration: %v", err)
		return
	}
	if len(tenants) == 0 {
		return
	}

	// Load every alias in a single query. Probing each tenant/provider pair with
	// First() makes GORM log "record not found" for every miss, which floods the
	// startup log with workspaces × providers lines on fresh installs.
	var aliases []*types.StorageBackend
	if err := db.Where("legacy_alias = ?", true).Find(&aliases).Error; err != nil {
		logger.Warnf(context.Background(), "Failed to load legacy storage aliases: %v", err)
		return
	}
	existingAliases := make(map[uint64]map[string]*types.StorageBackend, len(aliases))
	for _, alias := range aliases {
		byProvider := existingAliases[alias.TenantID]
		if byProvider == nil {
			byProvider = make(map[string]*types.StorageBackend)
			existingAliases[alias.TenantID] = byProvider
		}
		byProvider[alias.Provider] = alias
	}

	for _, tenant := range tenants {
		legacy := tenant.StorageEngineConfig
		defaultProvider := ""
		if legacy != nil {
			defaultProvider = strings.ToLower(strings.TrimSpace(legacy.DefaultProvider))
		}
		if defaultProvider == "" {
			defaultProvider = strings.ToLower(strings.TrimSpace(os.Getenv("STORAGE_TYPE")))
		}
		if defaultProvider == "" {
			defaultProvider = "local"
		}

		backendIDs := make(map[string]string)
		for _, provider := range storageallowlist.Supported() {
			if existing := existingAliases[tenant.ID][provider]; existing != nil {
				// Environment-backed aliases are snapshots, not user-owned config.
				// Refresh them at every startup so credential rotation does not
				// leave the persisted resolver on stale values. If the workspace
				// later gains an explicit legacy config, promote the alias to user
				// source and stop automatic refreshes.
				if existing.Source == types.StorageBackendSourceEnv {
					desired := types.StorageBackendFromLegacy(tenant.ID, provider, legacy)
					if desired == nil && provider == defaultProvider {
						desired = types.StorageBackendFromEnvironment(tenant.ID)
					}
					if desired != nil && desired.Provider == provider {
						_ = db.Model(&types.StorageBackend{}).
							Where("id = ?", existing.ID).
							Updates(map[string]interface{}{
								"name":       desired.Name,
								"config":     desired.Config,
								"source":     desired.Source,
								"status":     desired.Status,
								"updated_at": time.Now(),
							}).
							Error
					}
				}
				backendIDs[provider] = existing.ID
				continue
			}
			backend := types.StorageBackendFromLegacy(tenant.ID, provider, legacy)
			if backend == nil && provider == defaultProvider {
				backend = types.StorageBackendFromEnvironment(tenant.ID)
			}
			if backend == nil {
				continue
			}
			if err := db.Create(backend).Error; err != nil {
				logger.Warnf(
					context.Background(),
					"Failed to migrate %s storage for workspace %d: %v",
					provider,
					tenant.ID,
					err,
				)
				continue
			}
			backendIDs[provider] = backend.ID
		}
		if tenant.DefaultStorageBackendID == nil {
			if id := backendIDs[defaultProvider]; id != "" {
				if err := db.Model(&types.Tenant{}).Where("id = ?", tenant.ID).Update("default_storage_backend_id", id).Error; err != nil {
					logger.Warnf(
						context.Background(),
						"Failed to set default storage backend for workspace %d: %v",
						tenant.ID,
						err,
					)
				}
			}
		}

		var kbs []*types.KnowledgeBase
		if err := db.Where("tenant_id = ? AND storage_backend_id IS NULL", tenant.ID).Find(&kbs).Error; err != nil {
			continue
		}
		for _, kb := range kbs {
			provider := kb.GetStorageProvider()
			if provider == "" {
				provider = defaultProvider
			}
			if id := backendIDs[provider]; id != "" {
				_ = db.Model(&types.KnowledgeBase{}).
					Where("id = ? AND storage_backend_id IS NULL", kb.ID).
					Update("storage_backend_id", id).
					Error
			}
		}
	}
}

// syncSequences ensures PostgreSQL sequences for auto-increment columns (seq_id)
// are at least as high as the current MAX value in each table. This is needed
// because older code assigned seq_id via application-level MAX()+1, which could
// advance values past the DB sequence counter and cause duplicate key errors.
func syncSequences(db *gorm.DB) {
	if db.Dialector.Name() != "postgres" {
		return
	}
	pairs := [][2]string{
		{"chunks", "chunks_seq_id_seq"},
		{"knowledge_tags", "knowledge_tags_seq_id_seq"},
	}
	for _, p := range pairs {
		table, seq := p[0], p[1]
		sql := fmt.Sprintf(
			`SELECT setval('%s', GREATEST(nextval('%s'), (SELECT COALESCE(MAX(seq_id), 0) FROM %s)))`,
			seq, seq, table,
		)
		if err := db.Exec(sql).Error; err != nil {
			logger.Warnf(context.Background(), "Failed to sync sequence %s: %v", seq, err)
		} else {
			logger.Infof(context.Background(), "Synced sequence %s with table %s", seq, table)
		}
	}
}

// initFileService initializes file storage service
// Creates the appropriate file storage service based on configuration
// Supports multiple storage backends (MinIO, COS, local filesystem)
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured file service implementation
//   - Error if initialization fails
func initFileService(cfg *config.Config, catalog interfaces.ResourceCatalog) (interfaces.FileService, error) {
	inner, err := initRawFileService(cfg)
	if err != nil {
		return nil, err
	}
	if _, dummy := inner.(*file.DummyFileService); dummy {
		return file.NewResourceCatalogFileService(inner, catalog), nil
	}
	return file.NewGlobalResourceCatalogFileService(inner, catalog), nil
}

func initRawFileService(_ *config.Config) (interfaces.FileService, error) {
	storageType := strings.TrimSpace(os.Getenv("STORAGE_TYPE"))
	if storageType == "" {
		storageType = "local"
	}
	switch storageType {
	case "minio":
		if os.Getenv("MINIO_ENDPOINT") == "" ||
			os.Getenv("MINIO_ACCESS_KEY_ID") == "" ||
			os.Getenv("MINIO_SECRET_ACCESS_KEY") == "" ||
			os.Getenv("MINIO_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing MinIO configuration")
		}
		return file.NewMinioFileService(
			os.Getenv("MINIO_ENDPOINT"),
			os.Getenv("MINIO_ACCESS_KEY_ID"),
			os.Getenv("MINIO_SECRET_ACCESS_KEY"),
			os.Getenv("MINIO_BUCKET_NAME"),
			strings.EqualFold(os.Getenv("MINIO_USE_SSL"), "true"),
		)
	case "cos":
		if os.Getenv("COS_BUCKET_NAME") == "" ||
			os.Getenv("COS_REGION") == "" ||
			os.Getenv("COS_SECRET_ID") == "" ||
			os.Getenv("COS_SECRET_KEY") == "" ||
			os.Getenv("COS_PATH_PREFIX") == "" {
			return nil, fmt.Errorf("missing COS configuration")
		}
		return file.NewCosFileServiceWithTempBucket(
			os.Getenv("COS_BUCKET_NAME"),
			os.Getenv("COS_REGION"),
			os.Getenv("COS_SECRET_ID"),
			os.Getenv("COS_SECRET_KEY"),
			os.Getenv("COS_PATH_PREFIX"),
			os.Getenv("COS_TEMP_BUCKET_NAME"),
			os.Getenv("COS_TEMP_REGION"),
		)
	case "tos":
		if os.Getenv("TOS_ENDPOINT") == "" ||
			os.Getenv("TOS_REGION") == "" ||
			os.Getenv("TOS_ACCESS_KEY") == "" ||
			os.Getenv("TOS_SECRET_KEY") == "" ||
			os.Getenv("TOS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing TOS configuration")
		}
		return file.NewTosFileServiceWithTempBucket(
			os.Getenv("TOS_ENDPOINT"),
			os.Getenv("TOS_REGION"),
			os.Getenv("TOS_ACCESS_KEY"),
			os.Getenv("TOS_SECRET_KEY"),
			os.Getenv("TOS_BUCKET_NAME"),
			os.Getenv("TOS_PATH_PREFIX"),
			os.Getenv("TOS_TEMP_BUCKET_NAME"), // 可选：临时桶名称（桶需配置生命周期规则自动过期）
			os.Getenv("TOS_TEMP_REGION"),      // 可选：临时桶 region，默认与主桶相同
		)
	case "s3":
		accessKey, secretKey := os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY")
		if os.Getenv("S3_REGION") == "" ||
			os.Getenv("S3_BUCKET_NAME") == "" ||
			(accessKey == "") != (secretKey == "") {
			return nil, fmt.Errorf("missing S3 configuration")
		}
		pathPrefix := os.Getenv("S3_PATH_PREFIX")
		if pathPrefix == "" {
			pathPrefix = "weknora/"
		}
		return file.NewS3FileService(
			os.Getenv("S3_ENDPOINT"),
			accessKey,
			secretKey,
			os.Getenv("S3_BUCKET_NAME"),
			os.Getenv("S3_REGION"),
			pathPrefix,
		)
	case "obs":
		if os.Getenv("OBS_ENDPOINT") == "" ||
			os.Getenv("OBS_ACCESS_KEY") == "" ||
			os.Getenv("OBS_SECRET_KEY") == "" ||
			os.Getenv("OBS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing OBS configuration")
		}
		obsRegion := os.Getenv("OBS_REGION")
		obsPathPrefix := os.Getenv("OBS_PATH_PREFIX")
		if obsPathPrefix == "" {
			obsPathPrefix = "weknora/"
		}
		return file.NewObsFileService(
			os.Getenv("OBS_ENDPOINT"),
			obsRegion,
			os.Getenv("OBS_ACCESS_KEY"),
			os.Getenv("OBS_SECRET_KEY"),
			os.Getenv("OBS_BUCKET_NAME"),
			obsPathPrefix,
		)
	case "oss":
		if os.Getenv("OSS_ENDPOINT") == "" ||
			os.Getenv("OSS_REGION") == "" ||
			os.Getenv("OSS_ACCESS_KEY") == "" ||
			os.Getenv("OSS_SECRET_KEY") == "" ||
			os.Getenv("OSS_BUCKET_NAME") == "" {
			return nil, fmt.Errorf("missing OSS configuration")
		}
		pathPrefix := os.Getenv("OSS_PATH_PREFIX")
		if pathPrefix == "" {
			pathPrefix = "weknora/"
		}
		return file.NewOssFileServiceWithTempBucket(
			os.Getenv("OSS_ENDPOINT"),
			os.Getenv("OSS_REGION"),
			os.Getenv("OSS_ACCESS_KEY"),
			os.Getenv("OSS_SECRET_KEY"),
			os.Getenv("OSS_BUCKET_NAME"),
			pathPrefix,
			os.Getenv("OSS_TEMP_BUCKET_NAME"),
			os.Getenv("OSS_TEMP_REGION"),
		)
	case "local":
		baseDir := os.Getenv("LOCAL_STORAGE_BASE_DIR")
		if baseDir == "" {
			baseDir = "/data/files"
		}
		externalURL := strings.TrimSpace(os.Getenv("APP_EXTERNAL_URL"))
		return file.NewLocalFileService(baseDir, externalURL), nil
	case "dummy":
		return file.NewDummyFileService(), nil
	default:
		return nil, fmt.Errorf("unsupported storage type: %s", storageType)
	}
}

// initRetrieveEngineRegistry initializes the retrieval engine registry
// Sets up and configures various search engine backends based on configuration
// Supports multiple retrieval engines (PostgreSQL, ElasticsearchV7, ElasticsearchV8)
// Parameters:
//   - db: Database connection
//   - cfg: Application configuration
//
// Returns:
//   - Configured retrieval engine registry
//   - Error if initialization fails
//
// newEnvQdrantClient builds the env-configured qdrant client, refusing a host
// whitelist-only mode does not admit before the client exists.
//
// These two clients are the one outbound path the dial-time guard cannot
// cover: gRPC resolves its own target through its dns resolver before calling
// any dialer, so by the time a dialer sees the address the name is gone and
// the query has already happened. Judging the configured name here is what
// keeps a non-whitelisted vector store host from ever being resolved (#3378).
func newEnvQdrantClient(host string, port int, apiKey string, useTLS bool) (*qdrant.Client, error) {
	if err := secutils.CheckSSRFWhitelistOnly(host); err != nil {
		return nil, err
	}
	return qdrant.NewClient(&qdrant.Config{Host: host, Port: port, APIKey: apiKey, UseTLS: useTLS})
}

// newEnvMilvusClient is newEnvQdrantClient's twin for the env-configured
// milvus client; its address carries the port, which the whitelist never
// matches on.
func newEnvMilvusClient(ctx context.Context, cfg *milvusclient.ClientConfig) (*milvusclient.Client, error) {
	host := cfg.Address
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if err := secutils.CheckSSRFWhitelistOnly(host); err != nil {
		return nil, err
	}
	return milvusclient.New(ctx, cfg)
}

func initRetrieveEngineRegistry(
	db *gorm.DB, cfg *config.Config, auditSvc interfaces.AuditLogService,
	storeRepo interfaces.VectorStoreRepository, engineFactory interfaces.EngineFactory,
) (interfaces.RetrieveEngineRegistry, error) {
	// storeRepo and engineFactory let the registry rebuild a store engine that
	// is absent from this process, which happens when startup skipped it after
	// a construction failure or when another instance registered it.
	registry := retriever.NewRetrieveEngineRegistry(storeRepo, engineFactory)
	retrieveDriver := strings.Split(os.Getenv("RETRIEVE_DRIVER"), ",")
	log := logger.GetLogger(context.Background())
	// Audit sink for OpenSearch driver events (index created / reindex). Driver
	// events fire under a tenant-scoped ctx at indexing time; the env-path
	// registration ctx below has no tenant, so those emits self-skip.
	auditSink := newAuditSinkAdapter(auditSvc)

	if slices.Contains(retrieveDriver, "postgres") {
		postgresRepo := postgresRepo.NewPostgresRetrieveEngineRepository(db)
		if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(postgresRepo, types.PostgresRetrieverEngineType),
		); err != nil {
			log.Errorf("Register postgres retrieve engine failed: %v", err)
		} else {
			log.Infof("Register postgres retrieve engine success")
		}
	}
	if slices.Contains(retrieveDriver, "sqlite") {
		sqliteRepo := sqliteRetrieverRepo.NewSQLiteRetrieveEngineRepository(db)
		if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(sqliteRepo, types.SQLiteRetrieverEngineType),
		); err != nil {
			log.Errorf("Register sqlite retrieve engine failed: %v", err)
		} else {
			log.Infof("Register sqlite retrieve engine success")
		}
	}
	if slices.Contains(retrieveDriver, "elasticsearch_v8") {
		client, err := elasticsearch.NewTypedClient(elasticsearch.Config{
			Addresses: []string{os.Getenv("ELASTICSEARCH_ADDR")},
			Username:  os.Getenv("ELASTICSEARCH_USERNAME"),
			Password:  os.Getenv("ELASTICSEARCH_PASSWORD"),
		})
		if err != nil {
			log.Errorf("Create elasticsearch_v8 client failed: %v", err)
		} else {
			elasticsearchRepo := elasticsearchRepoV8.NewElasticsearchEngineRepository(client, cfg, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					elasticsearchRepo, types.ElasticsearchRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register elasticsearch_v8 retrieve engine failed: %v", err)
			} else {
				log.Infof("Register elasticsearch_v8 retrieve engine success")
			}
		}
	}

	if slices.Contains(retrieveDriver, "elasticsearch_v7") {
		client, err := esv7.NewClient(esv7.Config{
			Addresses: []string{os.Getenv("ELASTICSEARCH_ADDR")},
			Username:  os.Getenv("ELASTICSEARCH_USERNAME"),
			Password:  os.Getenv("ELASTICSEARCH_PASSWORD"),
		})
		if err != nil {
			log.Errorf("Create elasticsearch_v7 client failed: %v", err)
		} else {
			elasticsearchRepo := elasticsearchRepoV7.NewElasticsearchEngineRepository(client, cfg, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					elasticsearchRepo, types.ElasticsearchRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register elasticsearch_v7 retrieve engine failed: %v", err)
			} else {
				log.Infof("Register elasticsearch_v7 retrieve engine success")
			}
		}
	}

	if slices.Contains(retrieveDriver, "opensearch") {
		cc := &types.ConnectionConfig{
			Addr:               os.Getenv("OPENSEARCH_ADDR"),
			Username:           os.Getenv("OPENSEARCH_USERNAME"),
			Password:           os.Getenv("OPENSEARCH_PASSWORD"),
			InsecureSkipVerify: strings.EqualFold(os.Getenv("OPENSEARCH_INSECURE_SKIP_VERIFY"), "true"),
		}
		client, err := openSearchRepo.NewOpenSearchClient(cc)
		if err != nil {
			log.Errorf("Create opensearch client failed: %v", err)
		} else if repo, err := openSearchRepo.NewRepository(
			context.Background(), client, "", nil, openSearchRepo.WithAuditSink(auditSink),
		); err != nil {
			log.Errorf("Create opensearch repository failed: %v", err)
		} else if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(repo, types.OpenSearchRetrieverEngineType),
		); err != nil {
			log.Errorf("Register opensearch retrieve engine failed: %v", err)
		} else {
			log.Infof("Register opensearch retrieve engine success")
		}
	}

	if slices.Contains(retrieveDriver, "qdrant") {
		store := types.FindEnvVectorStore("qdrant", os.Getenv, "__env_qdrant__")
		cc := store.ConnectionConfig

		log.Infof("Connecting to Qdrant at %s:%d (TLS: %v)", cc.Host, cc.Port, cc.UseTLS)

		client, err := newEnvQdrantClient(cc.Host, cc.Port, cc.APIKey, cc.UseTLS)
		if err != nil {
			log.Errorf("Create qdrant client failed: %v", err)
		} else {
			qdrantRepository := qdrantRepo.NewQdrantRetrieveEngineRepository(client, &store.IndexConfig)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					qdrantRepository, types.QdrantRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register qdrant retrieve engine failed: %v", err)
			} else {
				log.Infof("Register qdrant retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "weaviate") {
		weaviateHost := os.Getenv("WEAVIATE_HOST")
		if weaviateHost == "" {
			// Docker compose default (service name inside network)
			weaviateHost = "weaviate:8080"
		}
		weaviateGrpcAddress := os.Getenv("WEAVIATE_GRPC_ADDRESS")
		if weaviateGrpcAddress == "" {
			weaviateGrpcAddress = "weaviate:50051"
		}
		weaviateScheme := os.Getenv("WEAVIATE_SCHEME")
		if weaviateScheme == "" {
			weaviateScheme = "http"
		}
		var authConfig auth.Config
		if strings.EqualFold(strings.TrimSpace(os.Getenv("WEAVIATE_AUTH_ENABLED")), "true") {
			if apiKey := strings.TrimSpace(os.Getenv("WEAVIATE_API_KEY")); apiKey != "" {
				authConfig = auth.ApiKey{Value: apiKey}
			}
		}
		weaviateClient, err := weaviate.NewClient(weaviate.Config{
			Host: weaviateHost,
			GrpcConfig: &wgrpc.Config{
				Host: weaviateGrpcAddress,
			},
			Scheme:     weaviateScheme,
			AuthConfig: authConfig,
		})
		if err != nil {
			log.Errorf("Create weaviate client failed: %v", err)
		} else {
			weaviateRepository := weaviateRepo.NewWeaviateRetrieveEngineRepository(weaviateClient, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					weaviateRepository, types.WeaviateRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register weaviate retrieve engine failed: %v", err)
			} else {
				log.Infof("Register weaviate retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "milvus") {
		milvusCfg := milvusclient.ClientConfig{
			DialOptions: []grpc.DialOption{grpc.WithTimeout(5 * time.Second)},
		}
		milvusAddress := os.Getenv("MILVUS_ADDRESS")
		if milvusAddress == "" {
			milvusAddress = "localhost:19530"
		}
		milvusCfg.Address = milvusAddress
		milvusUsername := os.Getenv("MILVUS_USERNAME")
		if milvusUsername != "" {
			milvusCfg.Username = milvusUsername
		}
		milvusPassword := os.Getenv("MILVUS_PASSWORD")
		if milvusPassword != "" {
			milvusCfg.Password = milvusPassword
		}
		milvusDBName := os.Getenv("MILVUS_DB_NAME")
		if milvusDBName != "" {
			milvusCfg.DBName = milvusDBName
		}
		milvusCli, err := newEnvMilvusClient(context.Background(), &milvusCfg)
		if err != nil {
			log.Errorf("Create milvus client failed: %v", err)
		} else {
			milvusRepository := milvusRepo.NewMilvusRetrieveEngineRepository(milvusCli, nil)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					milvusRepository, types.MilvusRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register milvus retrieve engine failed: %v", err)
			} else {
				log.Infof("Register milvus retrieve engine success")
			}
		}
	}
	if slices.Contains(retrieveDriver, "doris") {
		dorisAddr := os.Getenv("DORIS_ADDR")
		if dorisAddr == "" {
			// docker-compose 默认服务名 + Doris FE MySQL 端口
			dorisAddr = "doris-fe:9030"
		}
		dorisDatabase := os.Getenv("DORIS_DATABASE")
		if dorisDatabase == "" {
			dorisDatabase = "weknora"
		}
		dorisUsername := os.Getenv("DORIS_USERNAME")
		if dorisUsername == "" {
			dorisUsername = "root"
		}
		dorisPassword := os.Getenv("DORIS_PASSWORD")
		dorisHTTPPort := 8030
		if portStr := os.Getenv("DORIS_HTTP_PORT"); portStr != "" {
			if port, err := strconv.Atoi(portStr); err == nil {
				dorisHTTPPort = port
			}
		}

		dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?charset=utf8mb4&parseTime=true&loc=Local&interpolateParams=true",
			dorisUsername, dorisPassword, dorisAddr, dorisDatabase)
		dorisDB, err := sql.Open("mysql", dsn)
		if err != nil {
			log.Errorf("Create doris client failed: %v", err)
		} else {
			dorisDB.SetMaxOpenConns(20)
			dorisDB.SetMaxIdleConns(5)
			dorisDB.SetConnMaxLifetime(time.Hour)

			httpBase := "http://" + hostFromAddr(dorisAddr) + ":" + strconv.Itoa(dorisHTTPPort)
			dorisRepository := dorisRepo.NewDorisRetrieveEngineRepository(
				dorisDB, httpBase, dorisUsername, dorisPassword, dorisDatabase, nil,
			)
			if err := registry.Register(
				retriever.NewKVHybridRetrieveEngine(
					dorisRepository, types.DorisRetrieverEngineType,
				),
			); err != nil {
				log.Errorf("Register doris retrieve engine failed: %v", err)
			} else {
				log.Infof("Register doris retrieve engine success: %s db=%s", dorisAddr, dorisDatabase)
			}
		}
	}
	if slices.Contains(retrieveDriver, "tencent_vectordb") {
		addr := os.Getenv("TENCENT_VECTORDB_ADDR")
		username := os.Getenv("TENCENT_VECTORDB_USERNAME")
		apiKey := os.Getenv("TENCENT_VECTORDB_API_KEY")
		if addr == "" || username == "" || apiKey == "" {
			log.Errorf("Missing Tencent VectorDB configuration")
		} else {
			client, err := tcvectordb.NewRpcClient(addr, username, apiKey, &tcvectordb.ClientOption{
				ReadConsistency: tcvectordb.EventualConsistency,
				Timeout:         10 * time.Second,
			})
			if err != nil {
				log.Errorf("Create tencent_vectordb client failed: %v", err)
			} else {
				tencentRepository := tencentVectorDBRepo.NewTencentVectorDBRetrieveEngineRepository(
					client,
					os.Getenv("TENCENT_VECTORDB_DATABASE"),
					nil,
				)
				if err := registry.Register(
					retriever.NewKVHybridRetrieveEngine(
						tencentRepository, types.TencentVectorDBRetrieverEngineType,
					),
				); err != nil {
					log.Errorf("Register tencent_vectordb retrieve engine failed: %v", err)
				} else {
					log.Infof("Register tencent_vectordb retrieve engine success")
				}
			}
		}
	}
	// ─── DB store registration (byStoreID) ───
	if storeReg, ok := registry.(*retriever.RetrieveEngineRegistry); ok {
		loadDBStoresIntoRegistry(storeReg, db, cfg, auditSink)
	}

	return registry, nil
}

// loadDBStoresIntoRegistry loads VectorStore records from DB and registers them
// in the registry's byStoreID map. Failures are logged and skipped (non-fatal).
func loadDBStoresIntoRegistry(
	storeRegistry interfaces.StoreRegistry, db *gorm.DB, cfg *config.Config, auditSink openSearchRepo.AuditSink,
) {
	ctx := context.Background()
	log := logger.GetLogger(ctx)

	var stores []types.VectorStore
	// GORM soft delete automatically adds "deleted_at IS NULL" condition
	if err := db.Find(&stores).Error; err != nil {
		log.Warnf("Failed to load vector stores from DB: %v", err)
		return
	}

	if len(stores) == 0 {
		return
	}

	log.Infof("Loading %d vector store(s) from database", len(stores))
	for _, store := range stores {
		svc, err := createEngineServiceFromStore(ctx, store, db, cfg, auditSink)
		if err != nil {
			log.Errorf("Failed to create engine for store %s (%s): %v", store.ID, store.Name, err)
			continue
		}
		storeRegistry.RegisterWithStoreID(store.ID, svc)
		log.Infof("Registered DB vector store: id=%s, name=%s, engine=%s", store.ID, store.Name, store.EngineType)
	}
}

// initAntsPool initializes the goroutine pool
// Creates a managed goroutine pool for concurrent task execution
// Parameters:
//   - cfg: Application configuration
//
// Returns:
//   - Configured goroutine pool
//   - Error if initialization fails
func initAntsPool(cfg *config.Config) (*ants.Pool, error) {
	// Default to 5 if not specified in config
	poolSize := os.Getenv("CONCURRENCY_POOL_SIZE")
	if poolSize == "" {
		poolSize = "5"
	}
	poolSizeInt, err := strconv.Atoi(poolSize)
	if err != nil {
		return nil, err
	}
	// Set up the pool with pre-allocation for better performance
	return ants.NewPool(poolSizeInt, ants.WithPreAlloc(true))
}

// registerPoolCleanup registers the goroutine pool for cleanup
// Ensures proper cleanup of the goroutine pool when application shuts down
// Parameters:
//   - pool: Goroutine pool
//   - cleaner: Resource cleaner
func registerPoolCleanup(pool *ants.Pool, cleaner interfaces.ResourceCleaner) {
	cleaner.RegisterWithName("AntsPool", func() error {
		pool.Release()
		return nil
	})
}

// registerLangfuseCleanup ensures buffered Langfuse events are flushed on
// shutdown. A 5-second timeout matches other external-service cleanups and
// balances data durability against a slow remote endpoint holding up exit.
func registerLangfuseCleanup(mgr *langfuse.Manager, cleaner interfaces.ResourceCleaner) {
	if mgr == nil {
		return
	}
	cleaner.RegisterWithName("Langfuse", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return mgr.Shutdown(ctx)
	})
}

// registerMCPCleanup closes MCP connections on shutdown, so remote servers see
// their sessions end instead of waiting for them to time out.
func registerMCPCleanup(mgr *mcp.MCPManager, cleaner interfaces.ResourceCleaner) {
	cleaner.RegisterWithName("MCPManager", func() error {
		mgr.Shutdown()
		return nil
	})
}

// initDocReaderClient initializes the DocumentReader client (lightweight API).
func initDocReaderClient(cfg *config.Config) (interfaces.DocumentReader, error) {
	addr := strings.TrimSpace(os.Getenv("DOCREADER_ADDR"))
	transport := strings.TrimSpace(os.Getenv("DOCREADER_TRANSPORT"))
	if transport == "" {
		transport = "grpc"
	}
	if addr == "" {
		logger.Infof(context.Background(), "[DocConverter] No DOCREADER_ADDR configured, starting disconnected")
	}
	transport = strings.ToLower(transport)
	switch transport {
	case "http", "https":
		if addr != "" && !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
			addr = "http://" + addr
		}
		return docparser.NewHTTPDocumentReader(addr)
	default:
		return docparser.NewGRPCDocumentReader(addr)
	}
}

// initOllamaService initializes the Ollama service client
// Creates a client for interacting with Ollama API for model inference
// Parameters:
//   - None
//
// Returns:
//   - Configured Ollama service client
//   - Error if initialization fails
func initOllamaService() (*ollama.OllamaService, error) {
	// Get Ollama service from existing factory function
	return ollama.GetOllamaService()
}

func initNeo4jClient() (neo4j.Driver, error) {
	ctx := context.Background()
	if strings.ToLower(os.Getenv("NEO4J_ENABLE")) != "true" {
		logger.Debugf(ctx, "NOT SUPPORT RETRIEVE GRAPH")
		return nil, nil
	}
	uri := os.Getenv("NEO4J_URI")
	username := os.Getenv("NEO4J_USERNAME")
	password := os.Getenv("NEO4J_PASSWORD")

	// Retry configuration
	maxRetries := 30                 // Max retry attempts
	retryInterval := 2 * time.Second // Wait between retries

	var driver neo4j.Driver
	var err error

	for attempt := 1; attempt <= maxRetries; attempt++ {
		driver, err = neo4j.NewDriver(uri, neo4j.BasicAuth(username, password, ""))
		if err != nil {
			logger.Warnf(ctx, "Failed to create Neo4j driver (attempt %d/%d): %v", attempt, maxRetries, err)
			time.Sleep(retryInterval)
			continue
		}

		err = driver.VerifyAuthentication(ctx, nil)
		if err == nil {
			if attempt > 1 {
				logger.Infof(ctx, "Successfully connected to Neo4j after %d attempts", attempt)
			}
			return driver, nil
		}

		logger.Warnf(ctx, "Failed to verify Neo4j authentication (attempt %d/%d): %v", attempt, maxRetries, err)
		driver.Close(ctx)
		time.Sleep(retryInterval)
	}

	return nil, fmt.Errorf("failed to connect to Neo4j after %d attempts: %w", maxRetries, err)
}

func NewDuckDB() (*sql.DB, error) {
	sqlDB, err := sql.Open("duckdb", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("failed to open duckdb: %w", err)
	}

	// Try to install and load required extensions unless explicitly disabled.
	//   - spatial: used for st_read_meta() to enumerate layer (sheet) names from .xlsx/.xls
	//   - excel:   used for read_xlsx() which gives proper type inference per sheet
	//
	// INSTALL hits extensions.duckdb.org (public internet). In locked-down
	// runtimes with no egress, set DUCKDB_SKIP_EXTENSION_LOAD=1 to avoid a
	// startup hang; xlsx/xls ingest may fail later without these extensions.
	if strings.EqualFold(os.Getenv("DUCKDB_SKIP_EXTENSION_LOAD"), "true") ||
		os.Getenv("DUCKDB_SKIP_EXTENSION_LOAD") == "1" {
		logger.Infof(context.Background(),
			"[DuckDB] Skipping spatial/excel extension install/load "+
				"(DUCKDB_SKIP_EXTENSION_LOAD is set; xlsx ingest may fail without them)")
	} else {
		bgCtx := context.Background()
		for _, ext := range []string{"spatial", "excel"} {
			if _, err := sqlDB.ExecContext(bgCtx, fmt.Sprintf("INSTALL %s;", ext)); err != nil {
				logger.Warnf(bgCtx, "[DuckDB] Failed to install %s extension: %v", ext, err)
			}
			if _, err := sqlDB.ExecContext(bgCtx, fmt.Sprintf("LOAD %s;", ext)); err != nil {
				logger.Warnf(bgCtx, "[DuckDB] Failed to load %s extension: %v", ext, err)
			}
		}
	}

	return sqlDB, nil
}

// registerWebSearchProviders registers all web search provider types to the registry.
// Each provider type is registered with its factory function that accepts parameters.
// Provider instances are created on-demand when tenants configure them.
func registerWebSearchProviders(registry *infra_web_search.Registry) {
	for _, spec := range []infra_web_search.Spec{
		{Type: "duckduckgo", Search: infra_web_search.NewDuckDuckGoProvider},
		{Type: "google", Search: infra_web_search.NewGoogleProvider},
		{Type: "bing", Search: infra_web_search.NewBingProvider},
		{Type: "tavily", Search: infra_web_search.NewTavilyProvider},
		{Type: "ollama", Search: infra_web_search.NewOllamaProvider},
		{Type: "baidu", Search: infra_web_search.NewBaiduProvider},
		{Type: "searxng", Search: infra_web_search.NewSearxngProvider},
		{Type: "keenable", Search: infra_web_search.NewKeenableProvider},
		{Type: "zhipu", Search: infra_web_search.NewZhipuProvider},
		{Type: "exa", Search: infra_web_search.NewExaProvider},
		{Type: "metaso", Search: infra_web_search.NewMetasoProvider},
		{Type: "bocha", Search: infra_web_search.NewBochaProvider},
	} {
		registry.Add(spec)
	}
	registry.Add(infra_web_search.Spec{Type: "brave", Filters: true, Search: infra_web_search.NewBraveProvider})
	registry.Add(infra_web_search.Spec{Type: "serply", Filters: true, Search: infra_web_search.NewSerplyProvider})
	registry.Add(infra_web_search.Spec{
		Type: "deepseek", Search: infra_web_search.NewDeepSeekProvider, Fetch: infra_web_search.NewDeepSeekFetch,
	})
	registry.Add(infra_web_search.Spec{Type: "searchapi", Filters: true, Search: infra_web_search.NewSearchAPIProvider})
}

// provideWorkbenchAIService builds the inline workbench AI service.
//
// 拆成具名 provider（而不是内联闭包）是为了让容器测试能只解析这一小块：
// 待办识别 / 反馈 / HTTP 三条车道都依赖它，缺一个 setter 在线上是「功能静默
// 不生效」而不是报错。
//
// 待办仓储是可选项（WithTodoRepo 未注入时识别直接返回 nil,nil）。到期提醒的
// 其余依赖需要 *im.PushService，见本函数上方调用点的注释：那部分由
// registerIMService 补齐，避免 dig 环。
func provideWorkbenchAIService(
	repo interfaces.WorkbenchRepository,
	models interfaces.ModelService,
	agents interfaces.CustomAgentService,
	cfg *config.Config,
	sessions interfaces.SessionService,
	kbService interfaces.KnowledgeBaseService,
	skillSvc *service.TenantSkillService,
	todoRepo interfaces.WorkbenchTodoRepository,
	compileSvc interfaces.CompileService,
) *workbenchservice.AIService {
	svc := workbenchservice.NewAIServiceWithDeps(repo, models, agents, cfg, sessions, kbService)
	if skillSvc != nil {
		svc = svc.WithSkills(skillSvc)
	}
	if todoRepo != nil {
		svc = svc.WithTodoRepo(todoRepo)
	}
	if compileSvc != nil {
		svc = svc.WithCompileService(compileSvc)
	}
	return svc
}

// provideIMBindingService builds the IM identity-binding service. Kept as a
// named provider (not an inline closure) so tests can resolve it directly and
// assert the resulting *imPkg.BindingService is non-nil.
//
// Tuning is fixed here rather than config-driven: a 10-minute one-time code
// with 6 digits and 5 attempts matches the spec's §5.1/§5.2 window.
func provideIMBindingService(
	repo interfaces.IMBindingRepository,
	members interfaces.TenantMemberService,
	users interfaces.UserService,
) *imPkg.BindingService {
	return imPkg.NewBindingService(repo, members, users, imPkg.BindingConfig{
		CodeTTL:     10 * time.Minute,
		MaxAttempts: 5,
		CodeDigits:  6,
	})
}

// registerIMService registers adapter factories, loads enabled channels, and
// wires the process-lifetime shutdown hook. Each platform's factory lives in
// its own subpackage to keep this file focused on wiring.
//
// 这里同时挂上工作台待办的两个方向（子项目 B / Task 10）：
//   - im → workbench：识别/反馈适配器，每轮绑定对话结束后在主回调之外跑一次；
//   - workbench → im：提醒调度的 TodoReminderDeps（含 PushService）。
//
// 为什么两件事都在这个 Invoke 里做：PushService 要 *im.Service，而 *im.Service
// 要靠这里的 setter 才能拿到工作台适配器。把任一边写进 provider 的构造参数都会
// 让 dig 判定为循环依赖；放到「im.Service 已构造之后」的 Invoke 里，两边都只
// 依赖已经存在的实例，没有环。
func registerIMService(
	imService *imPkg.Service,
	cleaner interfaces.ResourceCleaner,
	binding *imPkg.BindingService,
	mem interfaces.MemoryService,
	pushSvc *imPkg.PushService,
	aiSvc *workbenchservice.AIService,
	bindings interfaces.IMBindingRepository,
	todoRepo interfaces.WorkbenchTodoRepository,
	cfg *config.Config,
	automationSvc *service.AutomationService,
	broker *hitl.Broker,
	db *gorm.DB,
	contextTokens interfaces.IMContextTokenStore,
) {
	// Identity binding + memory extraction hooks. Both are optional at the
	// service level (nil-safe), but the container always supplies them.
	imService.WithBindingService(binding).WithMemoryService(mem).
		WithContextTokenStore(contextTokens)
	// 自动化待审批与智能体挂起接入微信审批推送。
	if automationSvc != nil && pushSvc != nil {
		automationSvc.WithApprovalPusher(pushSvc)
	}
	wireAgentPromptApprovalPush(broker, pushSvc, db)

	// 待办识别（T4/T5）与反馈（T7）的门面：适配器负责把工作的丰富签名收敛成
	// im 包的两个窄接口，im 包因此不 import workbench。
	//
	// 与 HTTP 车道一致地受 Workbench.Enabled 门控：工作台关闭时既不识别也不提醒，
	// 否则每个绑定用户的 IM 轮次都会白花一次模型调用、提醒照发，而 HTTP 入口却是 404。
	workbenchEnabled := cfg != nil && cfg.Workbench != nil && cfg.Workbench.Enabled
	if workbenchEnabled && aiSvc != nil {
		imService.
			WithTodoIdentifier(todoIdentifyAdapter{ai: aiSvc}).
			WithTodoFeedback(todoFeedbackAdapter{ai: aiSvc})
		// 提醒调度的三件依赖在 AIService 构造后补齐（那里只接了 WithTodoRepo）。
		if todoRepo != nil && bindings != nil && pushSvc != nil {
			aiSvc.WithTodoReminder(workbenchservice.TodoReminderDeps{
				Todo:          todoRepo,
				Bindings:      bindings,
				Pusher:        pushSvc,
				Notifications: notificationprefs.New(db),
			})
		}
	}

	imService.RegisterAdapterFactory("wecom", wecom.NewFactory())
	imService.RegisterAdapterFactory("feishu", feishu.NewFactory(feishu.RegionFeishu))
	// Lark is Feishu's international cloud: same adapter, different host/tenant.
	imService.RegisterAdapterFactory("lark", feishu.NewFactory(feishu.RegionLark))
	imService.RegisterAdapterFactory("slack", slack.NewFactory())
	imService.RegisterAdapterFactory("telegram", telegram.NewFactory())
	imService.RegisterAdapterFactory("dingtalk", dingtalk.NewFactory())
	imService.RegisterAdapterFactory("mattermost", mattermost.NewFactory())
	imService.RegisterAdapterFactory("wechat", wechat.NewFactory())
	imService.RegisterAdapterFactory("qqbot", qqbot.NewFactory())
	imService.RegisterAdapterFactory("yunzhijia", yunzhijia.NewFactory())

	// Load and start all enabled channels from database
	if err := imService.LoadAndStartChannels(); err != nil {
		logger.Warnf(context.Background(), "[IM] Failed to load channels from database: %v", err)
	}

	cleaner.RegisterWithName("IMService", func() error {
		imService.Stop()
		return nil
	})

	// 绑定码清理：过期码本身已不可用（Consume 会拒绝），这里只是回收表空间，
	// 周期扫一遍把 expires_at 已过的行删掉，避免一次性码表无限增长。
	if binding != nil {
		startBindingCodeSweeper(binding, cleaner)
	}
}

// startBindingCodeSweeper periodically deletes expired IM binding codes.
func startBindingCodeSweeper(binding *imPkg.BindingService, cleaner interfaces.ResourceCleaner) {
	const interval = 30 * time.Minute
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				func() {
					defer func() {
						if r := recover(); r != nil {
							logger.Warnf(context.Background(), "[IM] binding code sweep panicked: %v", r)
						}
					}()
					if n, err := binding.PurgeExpiredCodes(context.Background()); err != nil {
						logger.Warnf(context.Background(), "[IM] binding code sweep failed: %v", err)
					} else if n > 0 {
						logger.Infof(context.Background(), "[IM] purged %d expired binding code(s)", n)
					}
				}()
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("IMBindingCodeSweeper", func() error {
		close(stop)
		return nil
	})
}

// initConnectorRegistry creates and populates the connector registry with all available connectors.
// Aggregates registration errors via errors.Join so a misconfigured or duplicated connector fails
// container initialization loudly instead of silently disabling the feature at runtime.
//
// searchSvc/providerRepo are injected because the topic_search connector resolves a
// tenant's search provider and runs web searches during a sync.
func initConnectorRegistry(
	searchSvc interfaces.WebSearchService,
	providerRepo interfaces.WebSearchProviderRepository,
) (*datasource.ConnectorRegistry, error) {
	registry := datasource.NewConnectorRegistry()

	var errs error
	if err := registry.Register(wiki.NewConnector(core.RegionFeishu)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register feishu connector: %w", err))
	}
	// Lark is Feishu's international cloud: same connector, different host/tenant.
	if err := registry.Register(wiki.NewConnector(core.RegionLark)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register lark connector: %w", err))
	}
	// Feishu/Lark Drive (云盘) mode: different connector type so the registry
	// dispatches to the Drive connector. Shares core.Client/Region/export logic
	// with the wiki connector. See 飞书云盘数据源设计.md / ADR-0001.
	if err := registry.Register(drive.NewDriveConnector(core.RegionFeishuDrive)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register feishu_drive connector: %w", err))
	}
	if err := registry.Register(drive.NewDriveConnector(core.RegionLarkDrive)); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register lark_drive connector: %w", err))
	}
	if err := registry.Register(notionConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register notion connector: %w", err))
	}
	if err := registry.Register(confluenceConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register confluence connector: %w", err))
	}
	if err := registry.Register(yuqueConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register yuque connector: %w", err))
	}
	if err := registry.Register(dingtalkConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register dingtalk connector: %w", err))
	}
	if err := registry.Register(imaConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register ima connector: %w", err))
	}
	if err := registry.Register(rssConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register rss connector: %w", err))
	}
	if err := registry.Register(gitlabConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register gitlab connector: %w", err))
	}
	// Topic search: scheduled public-web search per configured topic, ingesting
	// the fetched pages. Needs the search service (queries) plus the provider
	// repository (resolving the tenant's default provider) and the SSRF-safe
	// web_fetch.Fetcher for page bodies.
	if err := registry.Register(
		topicsearchConnector.NewConnector(searchSvc, providerRepo, infra_web_fetch.NewFetcher()),
	); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register topic_search connector: %w", err))
	}
	if err := registry.Register(seafileConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register seafile connector: %w", err))
	}
	if err := registry.Register(nextcloudConnector.NewConnector()); err != nil {
		errs = errors.Join(errs, fmt.Errorf("register nextcloud connector: %w", err))
	}

	// Future connectors will be registered here:
	// if err := registry.Register(githubConnector.NewConnector()); err != nil { ... }

	if errs != nil {
		return nil, errs
	}
	return registry, nil
}

// startDataSourceScheduler starts the data source cron scheduler and registers cleanup.
// startCompileContinuousSync 启动知识编译持续导入水位扫描（每分钟一轮，只处理 continuous 来源）。
func startCompileContinuousSync(svc interfaces.CompileService, cleaner interfaces.ResourceCleaner) {
	if svc == nil {
		return
	}
	runner := scheduler.NewRunner(scheduler.NewJob("compile-continuous-sync", time.Minute,
		func(ctx context.Context, _ time.Time) error {
			triggered, err := svc.ScanContinuousSources(ctx)
			if err != nil {
				return err
			}
			if triggered > 0 {
				logger.Infof(ctx, "[CompileSync] triggered %d incremental builds", triggered)
			}
			return nil
		}))
	runner.Start(context.Background())
	cleaner.RegisterWithName("CompileContinuousSync", func() error {
		runner.Stop()
		return nil
	})
}

func startDataSourceScheduler(scheduler *datasource.Scheduler, cleaner interfaces.ResourceCleaner) {
	if err := scheduler.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] data source scheduler start failed: %v", err)
	}

	cleaner.RegisterWithName("DataSourceScheduler", func() error {
		scheduler.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startHousekeepingService starts the knowledge housekeeping cron and registers
// cleanup. This is the safety net that recovers any knowledge stuck in
// "processing" past a configurable threshold (see HousekeepingService for
// rationale). Best-effort: a startup error is logged but does NOT abort the
// container — the rest of the system stays usable.
func startHousekeepingService(svc *service.HousekeepingService, cleaner interfaces.ResourceCleaner) {
	if svc == nil {
		return
	}
	if err := svc.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] housekeeping start failed: %v", err)
	}
	cleaner.RegisterWithName("KnowledgeHousekeeping", func() error {
		svc.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startTenantSkillReaper starts the stuck-install / orphan-snapshot cron and
// registers cleanup. Best-effort: a startup error is logged but does NOT abort
// the container — the rest of the system stays usable.
func startTenantSkillReaper(svc *service.TenantSkillService, cleaner interfaces.ResourceCleaner) {
	if svc == nil {
		return
	}
	if err := svc.Start(context.Background()); err != nil {
		logger.Warnf(context.Background(), "[Container] tenant skill reaper start failed: %v", err)
	}
	cleaner.RegisterWithName("TenantSkillReaper", func() error {
		svc.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startForkSnapshotReaper collects snapshots of forks that were never opened.
// Best-effort: a wiring gap is logged but does NOT abort the container.
func startForkSnapshotReaper(reaper *service.ForkSnapshotReaper, cleaner interfaces.ResourceCleaner) {
	if reaper == nil {
		logger.Warnf(context.Background(), "[Container] fork snapshot reaper unavailable")
		return
	}
	if cleaner == nil {
		logger.Warnf(context.Background(), "[Container] fork snapshot reaper start failed: resource cleaner missing")
		return
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := reaper.ReapOnce(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[ForkSnapshotReaper] reap failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("ForkSnapshotReaper", func() error {
		close(stop)
		return nil
	})
}

// startAgentPromptReaper takes over prompts whose owner stopped renewing its
// lease and suspended prompts past their expiry, so a crash never leaves a
// prompt or its run open forever.
func startAgentPromptReaper(runs *service.SuspendedRunService, cleaner interfaces.ResourceCleaner) {
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if _, err := runs.Reap(context.Background(), time.Now()); err != nil {
					logger.Warnf(context.Background(), "[AgentPromptReaper] reap failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("AgentPromptReaper", func() error {
		close(stop)
		return nil
	})
}

// startSOPTriggerScheduler 启动任务触发调度（30s tick），停机时先停调度再退引擎。
func startSOPTriggerScheduler(sched *sop.TriggerScheduler, cleaner interfaces.ResourceCleaner) {
	if sched == nil {
		return
	}
	sched.Start(context.Background())
	cleaner.RegisterWithName("SOPTriggerScheduler", func() error {
		sched.Stop()
		return nil
	})
}

// startSOPItemScheduleScheduler 启动事项级定时派发（30s tick）。
// 与项目级 TriggerScheduler 并存但互斥：一个事项要么在定时清单里、要么由项目批量触发，不会两边都派。
func startSOPItemScheduleScheduler(sched *sop.ItemScheduleScheduler, cleaner interfaces.ResourceCleaner) {
	if sched == nil {
		return
	}
	sched.Start(context.Background())
	cleaner.RegisterWithName("SOPItemScheduleScheduler", func() error {
		sched.Stop()
		return nil
	})
}

// startSOPApprovalReminder 启动审批中心待办巡检（1 分钟一轮，按推送审计去重）。
func startSOPApprovalReminder(svc *sop.ApprovalReminderService, cleaner interfaces.ResourceCleaner) {
	if svc == nil {
		return
	}
	runner := scheduler.NewRunner(scheduler.NewJob("sop-approval-reminder", time.Minute, svc.RunOnce))
	runner.Start(context.Background())
	cleaner.RegisterWithName("SOPApprovalReminder", func() error {
		runner.Stop()
		return nil
	})
}

// startSOPMCPEndpointReaper 启动 SOP 内部 MCP 端点对账：启动时立即清一次，
// 之后每小时清理运行已不存在或已结束的孤儿 sop:<run>:<node> 端点。
func startSOPMCPEndpointReaper(prov *sop.MCPProvisioner, cleaner interfaces.ResourceCleaner) {
	if prov == nil {
		return
	}
	reap := func() {
		removed, err := prov.ReapOrphanEndpoints(context.Background())
		if err != nil {
			logger.Warnf(context.Background(), "[SOPMCPReaper] 清理孤儿端点失败：%v", err)
			return
		}
		if removed > 0 {
			logger.Infof(context.Background(), "[SOPMCPReaper] 已清理 %d 个孤儿 SOP MCP 端点", removed)
		}
	}
	stop := make(chan struct{})
	go func() {
		reap()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				reap()
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("SOPMCPReaper", func() error {
		close(stop)
		return nil
	})
}

// startSOPEngine 启动 SOP 推进引擎（ticker + 每条运行的推进协程），
// 并把 Stop 挂到资源清理器上：停机时先取消推进协程，残留运行由租约在下次启动时回收。
func startSOPEngine(eng *sopengine.Engine, cleaner interfaces.ResourceCleaner) {
	if eng == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := eng.Start(ctx); err != nil {
		logger.Warnf(context.Background(), "[SOPEngine] start failed: %v", err)
		cancel()
		return
	}
	cleaner.RegisterWithName("SOPEngine", func() error {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer stopCancel()
		err := eng.Stop(stopCtx)
		cancel()
		return err
	})
}

// startUserMachineGC reclaims empty user machines hourly. Every replica runs
// the ticker; the Redis lock inside RunOnce lets one of them scan.
func startUserMachineGC(gc *sandboxalloc.UserMachineGC, cleaner interfaces.ResourceCleaner) {
	if gc == nil || cleaner == nil {
		logger.Warnf(context.Background(), "[Container] user machine GC unavailable")
		return
	}
	stop := make(chan struct{})
	go func() {
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-timer.C:
				if _, err := gc.RunOnce(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[UserMachineGC] run failed: %v", err)
				}
				timer.Reset(sandboxalloc.UserMachineGCInterval)
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("UserMachineGC", func() error {
		close(stop)
		return nil
	})
}

// startTemporaryDocumentCleanup removes expired session attachments and their
// extracted images. The durable expiry timestamp is the source of truth; the
// ticker only controls how quickly storage is reclaimed.
func startTemporaryDocumentCleanup(svc interfaces.TemporaryDocumentService, cleaner interfaces.ResourceCleaner) {
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := svc.CleanupExpired(context.Background()); err != nil {
					logger.Warnf(context.Background(), "[TemporaryDocument] cleanup failed: %v", err)
				}
			case <-stop:
				return
			}
		}
	}()
	cleaner.RegisterWithName("TemporaryDocumentCleanup", func() error {
		close(stop)
		return nil
	})
}

const (
	// todoReminderJobName 是待办提醒在调度器里的标识，用于日志定位。
	todoReminderJobName = "workbench-todo-reminder"
	// todoReminderInterval 每 5 分钟一轮：提醒不是实时业务，轮次太密只会把
	// 模型/推送频控压满。
	todoReminderInterval = 5 * time.Minute
)

// wireAgentPromptApprovalPush 把智能体挂起提示（ask_user / 工具审批等）接入微信推送。
// 自动化会话与 SOP 节点会话的待办由各自链路推送，这里跳过避免重复打扰。
func wireAgentPromptApprovalPush(broker *hitl.Broker, pushSvc *imPkg.PushService, db *gorm.DB) {
	if broker == nil || pushSvc == nil {
		return
	}
	broker.SetPromptCreatedHook(func(ctx context.Context, prompt *types.AgentPrompt) {
		if prompt == nil {
			return
		}
		if principal, ok := types.PrincipalFromContext(ctx); ok &&
			strings.HasPrefix(strings.TrimSpace(principal.ActingVia), "automation:") {
			return
		}
		if db != nil && strings.TrimSpace(prompt.SessionID) != "" {
			var row struct {
				Kind        string `gorm:"column:kind"`
				Description string `gorm:"column:description"`
			}
			if err := db.WithContext(context.WithoutCancel(ctx)).Table("sessions").
				Select("kind, description").
				Where("id = ?", prompt.SessionID).Take(&row).Error; err == nil {
				if row.Kind == types.SessionKindAutomation ||
					strings.HasPrefix(strings.TrimSpace(row.Description), strings.TrimSpace(types.SOPSessionMarker)) {
					return
				}
			}
		}
		userID := approvalnotice.UserIDFromPrompt(prompt.UserID)
		if userID == "" {
			return
		}
		text := approvalnotice.AgentPromptApprovalText(prompt)
		ref := types.PushRef{SourceType: "agent_prompt", SourceID: prompt.ID}
		if err := pushSvc.PushApprovalToUser(ctx, prompt.TenantID, userID, text, ref); err != nil {
			logger.Warnf(ctx, "[IM] 智能体挂起微信通知失败：prompt=%s err=%v", prompt.ID, err)
		}
	})
}

// startBackgroundJobs 启动进程内周期任务调度（IM 主动触发的统一入口）。
//
// 待办到期提醒只是第一个 Job：后续主动服务（每日简报、会议准备巡检等）在此
// 追加一个 scheduler.NewJob 即可，不必再各自写一套 ticker + panic 恢复 + 停机
// 清理。首轮延迟一个周期由调度器保证：启动阶段 IM 通道可能还在建连，此时扫
// 到期行只会把「无可用通道」的静默跳过刷一遍日志。
func startBackgroundJobs(
	ai *workbenchservice.AIService,
	profileSvc *profilesvc.Service,
	pushLog *repository.PushLogRepository,
	cleaner interfaces.ResourceCleaner,
	cfg *config.Config,
) {
	if cleaner == nil {
		return
	}
	if cfg == nil || cfg.Workbench == nil || !cfg.Workbench.Enabled {
		return
	}
	var jobs []scheduler.Job
	if ai != nil {
		jobs = append(jobs, scheduler.NewJob(todoReminderJobName, todoReminderInterval, ai.RunTodoReminders))
	}
	// 画像增量刷新：证据变化驱动，15 分钟一轮；开关关时不注册。
	if profileSvc != nil && cfg.Workbench.ProfileEnabled {
		jobs = append(jobs,
			scheduler.NewJob("workbench-profile-refresh", 15*time.Minute, profileSvc.RunRefresh))
	}
	// 推送审计清理：每日一次，删 30 天前的行，避免无限增长。
	if pushLog != nil {
		jobs = append(jobs, scheduler.NewJob("im-push-log-purge", 24*time.Hour,
			func(ctx context.Context, now time.Time) error {
				_, err := pushLog.PurgeBefore(ctx, now.AddDate(0, 0, -30))
				return err
			}))
	}
	runner := scheduler.NewRunner(jobs...)
	runner.Start(context.Background())
	cleaner.RegisterWithName("BackgroundJobs", func() error {
		runner.Stop()
		return nil
	})
}

// startWorkbenchCleanup 启动工作台清理循环并注册停机清理（§5.6）。
//
// 与 AuditLogRetentionRunner 同构：容器初始化时起协程，ResourceCleaner 停机时
// 通知退出，避免 SIGTERM 卡在一轮长扫描上。runner 为空时静默跳过。
func startWorkbenchCleanup(runner *workbenchservice.CleanupRunner, cleaner interfaces.ResourceCleaner) {
	if runner == nil {
		return
	}
	runner.Start(context.Background())
	cleaner.RegisterWithName("WorkbenchCleanupRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// startAuditLogRetention spins up the daily audit_logs purge sweep
// and registers shutdown cleanup. Mirrors the data-source-scheduler
// pattern: container init kicks the goroutine, ResourceCleaner stops
// it during graceful shutdown so a SIGTERM during a sweep doesn't
// orphan the goroutine.
//
// retention_days <= 0 is the configured way to disable retention;
// the runner short-circuits Start() on that path so we don't need
// to gate the wiring here.
func startAuditLogRetention(
	runner *service.AuditLogRetentionRunner, cleaner interfaces.ResourceCleaner,
) {
	runner.Start(context.Background())
	cleaner.RegisterWithName("AuditLogRetentionRunner", func() error {
		runner.StopWithin(cleanupStepTimeout)
		return nil
	})
}

// mcpEndpointBaseURL 返回 Know MCP 服务的地址（CLI 执行器从这里拉知识库与工作区）。
//
// 默认与服务同源（:8080/mcp）：单机部署下 CLI 与平台在同机，跨机部署时改这个值。
func mcpEndpointBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("SOP_MCP_BASE_URL")); v != "" {
		return v
	}
	return "http://127.0.0.1:8080/mcp"
}

// sopWorkspaceRoot 解析 SOP 运行工作区根目录。
// 优先 SOP_WORKSPACES_DIR；容器内若存在可写的 /sop-workspaces 挂载点则直接使用，
// 避免回落到只读的 /config 导致 mkdir 失败。
func sopWorkspaceRoot() string {
	if v := strings.TrimSpace(os.Getenv("SOP_WORKSPACES_DIR")); v != "" {
		return v
	}
	if st, err := os.Stat("/sop-workspaces"); err == nil && st.IsDir() {
		return "/sop-workspaces"
	}
	return filepath.Join(config.ConfigDir(), "data", "sop-workspaces")
}

// wireProfileHooks 把画像接到三个写入来源（记忆/洞察/工作台）与工作台目标规划的读取，
// 让日常行为持续喂养画像，新建目标时又能用上画像。任一处未装配时不注入，行为不变。
func wireProfileHooks(
	profileSvc *profilesvc.Service,
	memSvc interfaces.MemoryService,
	insightSvc *insightsvc.Service,
	aiSvc *workbenchservice.AIService,
) {
	if profileSvc == nil {
		return
	}
	// memory.NewMemoryService 返回接口；WithProfileDirty 是具体实现上的方法，
	// 用类型断言取能力，避免把 setter 塞进庞大的 MemoryService 接口。
	if svc, ok := memSvc.(*memory.Service); ok && svc != nil {
		svc.WithProfileDirty(profileSvc)
	}
	if insightSvc != nil {
		insightSvc.WithProfileDirty(profileSvc)
		// 个性探索只读画像摘要，不回写画像。
		insightSvc.WithProfileReader(insightProfileAdapter{inner: profileSvc})
	}
	if aiSvc != nil {
		aiSvc.WithProfileDirty(profileSvc)
		// 新建目标时读取画像，作为追问与方案的背景；只读，不影响 dirty 触发。
		aiSvc.WithProfileReader(workbenchProfileAdapter{inner: profileSvc})
	}
}

// sopRunReaderAdapter 把 SopRunRepository 适配成 handler.sopRunReader：
// 按 created_by 过滤本人发起的运行，供记录页「运行」分类。
type sopRunReaderAdapter struct {
	runs interfaces.SopRunRepository
	// tpls / items 用于给记录页补齐可读信息（模板名、关联事项编号与标题）。
	// items 必须是 SOP 事项仓储：SopRun.ItemID 指向 sop_items，而不是工作台条目。
	tpls  interfaces.SopTemplateRepository
	items interfaces.SopItemRepository
}

func (a sopRunReaderAdapter) ListMyRuns(
	ctx context.Context, tenantID uint64, userID string, limit int,
) ([]handler.SopRunBrief, error) {
	if a.runs == nil {
		return nil, nil
	}
	list, err := a.runs.ListRuns(ctx, tenantID,
		types.SopRunFilter{CreatedBy: userID}, 1, limit)
	if err != nil {
		return nil, err
	}
	// 模板名按模板去重缓存，避免同模板多次查询
	tplNames := make(map[string]string, len(list))
	out := make([]handler.SopRunBrief, 0, len(list))
	for _, r := range list {
		brief := handler.SopRunBrief{
			ID: r.ID, Status: r.Status, ItemID: r.ItemID,
			TemplateID: r.TemplateID, TriggerKind: r.TriggerKind,
			CreatedAt: r.CreatedAt,
		}
		if r.TemplateID != "" && a.tpls != nil {
			if name, ok := tplNames[r.TemplateID]; ok {
				brief.TemplateName = name
			} else if tpl, tplErr := a.tpls.GetByID(ctx, tenantID, r.TemplateID); tplErr == nil && tpl != nil {
				brief.TemplateName = tpl.Name
				tplNames[r.TemplateID] = tpl.Name
			}
		}
		// 事项可能被删除，取不到就交给前端兜底
		if r.ItemID != "" && a.items != nil {
			if it, itemErr := a.items.GetByID(ctx, tenantID, r.ItemID); itemErr == nil && it != nil {
				brief.ItemNo = it.No
				brief.ItemTitle = it.Title
			}
		}
		out = append(out, brief)
	}
	return out, nil
}
