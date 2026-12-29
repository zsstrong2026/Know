package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
)

// WorkbenchFeatureFlags 是工作台子功能的发布门禁快照（§9.1）。
// 由 router 从 config 一次读出后传入，注册函数本身不读全局配置，便于测试。
//
// Enabled 是总开关（§15.3）：关闭时整组 /workbench 路由都不注册，
// 已写入的数据保留、表不回滚；子开关只在总开关打开时才有意义。
type WorkbenchFeatureFlags struct {
	Enabled   bool
	Templates bool
	Journals  bool
	AI        bool
	// Meetings 会议记录（录音转写 + 纪要）：默认关，需 ASR sidecar 就绪后才打开。
	Meetings bool
	// Summaries 墨匣「总结」：由 AI && Templates 派生，不单独提供环境变量。
	Summaries bool
	// Links 墨匣显式双链子开关：默认开启，可单独关闭；关闭时不注册链接解析端点。
	Links bool
}

// RegisterWorkbenchRoutes 注册工作台的条目、内容、版本与文件夹端点（JWT-only）。
//
// 工作台数据是“个人私有资源”：owner 由服务端从 ctx 取，路径与 query 里都没有
// owner 参数。这里刻意挂在裸 *gin.RouterGroup 上并显式 DenyAPIKeyPrincipal：
// API Key 一律拒绝，既能挡住任何有效 key，也避免它被 /api/v1 的 APIKeyGate
// 当成“未声明路由”而给出语义含糊的 403 提示。
//
// flags 是发布门禁（§9.1）：关闭的子功能不注册路由，已写入的数据仍可读。
func RegisterWorkbenchRoutes(
	r *gin.RouterGroup,
	itemHandler *handler.WorkbenchItemHandler,
	folderHandler *handler.WorkbenchFolderHandler,
	archiveHandler *handler.WorkbenchArchiveHandler,
	journalHandler *handler.WorkbenchJournalHandler,
	noticeHandler *handler.WorkbenchNoticeHandler,
	aiHandler *handler.WorkbenchAIHandler,
	templateHandler *handler.WorkbenchTemplateHandler,
	assetHandler *handler.WorkbenchAssetHandler,
	insightHandler *handler.WorkbenchInsightHandler,
	candidateHandler *handler.WorkbenchItemCandidateHandler,
	summaryHandler *handler.WorkbenchSummaryHandler,
	flags WorkbenchFeatureFlags,
	g *rbacGuards,
	meetingHandlers ...*handler.WorkbenchMeetingHandler,
) {
	// 会议记录 handler 用可选参数传入：路由注册的其它调用方（测试装配、
	// 未开该功能的部署）不必为了编译而多传一个 nil。它与 flags.Meetings
	// 同时为真才注册端点。
	var meetingHandler *handler.WorkbenchMeetingHandler
	if len(meetingHandlers) > 0 {
		meetingHandler = meetingHandlers[0]
	}
	// 总开关关闭：整组端点不注册，请求落到 gin 的 404，不返回 500，
	// 也不影响已有数据（§15.3「不显示菜单入口」由前端按同一配置判定）。
	if !flags.Enabled || itemHandler == nil {
		return
	}
	group := r.Group("/workbench", middleware.DenyAPIKeyPrincipal())
	{
		// 首屏聚合：确保工作知识库存在并返回计数与配额。
		group.GET("/bootstrap", g.Viewer(), itemHandler.Bootstrap)

		if flags.Links {
			// 显式双链：批量解析目标标题与标题锚点（编辑器渲染与 [[ 选择器共用）。
			group.POST("/links/resolve", g.Viewer(), itemHandler.ResolveLinks)
		}

		group.GET("/items", g.Viewer(), itemHandler.ListItems)
		group.POST("/items", g.Viewer(), itemHandler.CreateItem)
		// 导入资料：上传文件解析为 Markdown，前端再生成可在线编辑的文档条目。
		group.POST("/imports/parse", g.Viewer(), itemHandler.ParseImportDocument)
		group.GET("/items/:id", g.Viewer(), itemHandler.GetItem)
		group.PUT("/items/:id", g.Viewer(), itemHandler.UpdateItem)
		group.DELETE("/items/:id", g.Viewer(), itemHandler.DeleteItem)
		group.POST("/items/:id/restore", g.Viewer(), itemHandler.RestoreItem)
		// 一键清空回收站：硬删当前用户回收站内的全部条目。
		group.POST("/trash/empty", g.Viewer(), itemHandler.EmptyTrash)

		group.GET("/items/:id/content", g.Viewer(), itemHandler.GetContent)
		group.PUT("/items/:id/content", g.Viewer(), itemHandler.SaveContent)
		// 列表封面缩略图：PUT 传原始图片字节，GET 返回图片；版本号走 query。
		group.GET("/items/:id/thumbnail", g.Viewer(), itemHandler.GetThumbnail)
		group.PUT("/items/:id/thumbnail", g.Viewer(), itemHandler.SaveThumbnail)

		// 标签（P4-2）：个人资源，与条目同一套隔离；覆盖式设置条目标签
		group.GET("/tags", g.Viewer(), itemHandler.ListTags)
		group.POST("/tags", g.Viewer(), itemHandler.CreateTag)
		group.PUT("/tags/:id", g.Viewer(), itemHandler.UpdateTag)
		group.DELETE("/tags/:id", g.Viewer(), itemHandler.DeleteTag)
		group.GET("/items/:id/tags", g.Viewer(), itemHandler.ListItemTags)
		// 反向链接（P4-2）：谁在正文里提到过本条目
		group.GET("/items/:id/backlinks", g.Viewer(), itemHandler.GetBacklinks)
		group.PUT("/items/:id/tags", g.Viewer(), itemHandler.SetItemTags)

		group.GET("/items/:id/versions", g.Viewer(), itemHandler.ListVersions)
		group.POST("/items/:id/versions/:version/restore", g.Viewer(), itemHandler.RestoreVersion)

		// 语义索引（§7.8）：只重建当前用户的工作知识库，不接受 kb_id。
		group.POST("/kb/semantic-index", g.Viewer(), itemHandler.EnableSemanticIndex)
	}
	if folderHandler != nil {
		group.GET("/folders", g.Viewer(), folderHandler.ListFolders)
		group.POST("/folders", g.Viewer(), folderHandler.CreateFolder)
		group.PUT("/folders/:id", g.Viewer(), folderHandler.UpdateFolder)
		// 拖拽排序 / 跨层移动（P4-2）：只改 parent_id 与层内顺序
		group.PUT("/folders/:id/move", g.Viewer(), folderHandler.MoveFolder)
		group.DELETE("/folders/:id", g.Viewer(), folderHandler.DeleteFolder)
	}
	if archiveHandler != nil {
		group.GET("/archives/state", g.Viewer(), archiveHandler.GetArchiveState)
		group.POST("/archives", g.Viewer(), archiveHandler.Archive)
		group.POST("/archives/refresh", g.Viewer(), archiveHandler.RefreshArchive)
		// 删除不用 DELETE + body：网关可能丢弃 body 导致误删全部 part。
		group.POST("/archives/delete", g.Viewer(), archiveHandler.DeleteArchive)
	}
	if journalHandler != nil && flags.Journals {
		group.GET("/journals/month", g.Viewer(), journalHandler.GetMonth)
		group.GET("/journals/:date", g.Viewer(), journalHandler.GetDay)
	}
	if noticeHandler != nil {
		// 离开预览需要租户（统计当前 workspace 的数据），因此放在 /workbench 下。
		group.GET("/leave-preview", g.Viewer(), noticeHandler.LeavePreview)
	}
	if aiHandler != nil && flags.AI {
		// 内联 AI：只做文字进文字出，不挂工具、不检索（§11.1）。
		group.POST("/ai/inline", g.Viewer(), aiHandler.Inline)
		// 问答车道：只查当前用户的私有工作 KB，检索范围由服务端强制（§11.8）。
		group.POST("/ai/ask", g.Viewer(), aiHandler.Ask)
		// 数据库 AI（P3-5）：自然语言 → 补丁，前端预览确认后再写入（§11.7）。
		group.POST("/ai/database", g.Viewer(), aiHandler.Database)
		// 事项识别：文档正文 → 事项候选，前端确认后写入（归档自动抽取复用同一端点）。
		group.POST("/ai/items", g.Viewer(), aiHandler.ExtractItems)
		// AI 新建目标：困境 → 多轮追问 → 目标 + 子事项 + 决策记录（无状态多轮）。
		group.POST("/ai/plan", g.Viewer(), aiHandler.Plan)
		// 画布 AI（P2-6）：自然语言 → 分组/平移补丁，同样先预览后写入。
		group.POST("/ai/canvas", g.Viewer(), aiHandler.Canvas)
		// 画布智能关联：混合召回 + 模型精判，返回关联文档与双方原句，不写画布。
		group.POST("/ai/relations", g.Viewer(), aiHandler.Relations)
	}
	// 归档识别候选池：归档后先落候选，用户进事项模块确认后才写事项表。
	// 不放在 AI 门禁内：AI 关闭后已存在的候选仍要能被确认或忽略。
	if candidateHandler != nil {
		group.POST("/item-candidates", g.Viewer(), candidateHandler.Save)
		group.GET("/item-candidates", g.Viewer(), candidateHandler.List)
		group.GET("/item-candidates/count", g.Viewer(), candidateHandler.Count)
		group.POST("/item-candidates/consume", g.Viewer(), candidateHandler.Consume)
		group.POST("/item-candidates/dismiss", g.Viewer(), candidateHandler.Dismiss)
		group.POST("/item-candidates/reopen", g.Viewer(), candidateHandler.Reopen)
	}
	// 模板列表同时承载人工模板与 AI 模板：AI 门禁开启时即便人工模板关闭，
	// 也要能列出 AI 模板（人工部分由服务层按门禁裁剪）。
	if templateHandler != nil && (flags.Templates || flags.AI) {
		group.GET("/templates", g.Viewer(), templateHandler.ListTemplates)
	}
	if templateHandler != nil && flags.Templates {
		// 文档模板（§9.16）：个人资源，按 tenant_id + owner_id 隔离；
		// 没有 apply-template 端点——套用由客户端取快照后走普通保存链路。
		group.POST("/templates", g.Viewer(), templateHandler.CreateTemplate)
		group.PATCH("/templates/:id", g.Viewer(), templateHandler.UpdateTemplate)
		group.DELETE("/templates/:id", g.Viewer(), templateHandler.DeleteTemplate)
		group.GET("/templates/:id/content", g.Viewer(), templateHandler.GetTemplateContent)
		// 编辑模板正文：由模板管理页的编辑器提交快照（PUT 与 GET 同路径，语义是覆盖）。
		group.PUT("/templates/:id/content", g.Viewer(), templateHandler.UpdateTemplateContent)
	}
	if assetHandler != nil {
		// 资产（§12.1）：上传 multipart，下载只认 asset id。
		// touch 是引用上报，须在 /:asset_id 之前注册，避免被它当成 id 吞掉。
		group.POST("/items/:id/assets/touch", g.Viewer(), assetHandler.TouchItemAssets)
		group.POST("/items/:id/assets", g.Viewer(), assetHandler.UploadItemAsset)
		group.GET("/items/:id/assets", g.Viewer(), assetHandler.ListItemAssets)
		group.DELETE("/items/:id/assets/:asset_id", g.Viewer(), assetHandler.DeleteItemAsset)
		// 下载不带 item 前缀：BlockSuite 只知道 asset id，拼不出 item 路径。
		group.GET("/assets/:asset_id", g.Viewer(), assetHandler.DownloadAsset)
	}
	if insightHandler != nil {
		// 洞察（墨匣）：主题、两阶段分析、证据、报告与自我洞悉。
		// 与工作台其他个人资源一致，全部挂在 DenyAPIKeyPrincipal 之下。
		group.GET("/insights/themes", g.Viewer(), insightHandler.ListThemes)
		group.POST("/insights/themes", g.Viewer(), insightHandler.CreateTheme)
		group.PUT("/insights/themes/:id", g.Viewer(), insightHandler.UpdateTheme)
		group.DELETE("/insights/themes/:id", g.Viewer(), insightHandler.DeleteTheme)
		group.GET("/insights/themes/:id/checkup", g.Viewer(), insightHandler.Checkup)
		group.POST("/insights/themes/:id/runs", g.Viewer(), insightHandler.StartRun)
		group.GET("/insights/themes/:id/runs", g.Viewer(), insightHandler.ListThemeRuns)
		// AI 辅助创建：一句需求 → 可编辑的主题草稿，不落库。
		group.POST("/insights/theme-suggest", g.Viewer(), insightHandler.SuggestTheme)
		group.GET("/insights/themes/:id/reports", g.Viewer(), insightHandler.ListReports)

		group.GET("/insights/runs/:id", g.Viewer(), insightHandler.GetRun)
		group.DELETE("/insights/runs/:id", g.Viewer(), insightHandler.DeleteRun)
		group.POST("/insights/runs/:id/cancel", g.Viewer(), insightHandler.CancelRun)
		group.GET("/insights/runs/:id/evidence", g.Viewer(), insightHandler.ListEvidence)
		group.POST("/insights/runs/:id/evidence/exclude", g.Viewer(), insightHandler.ExcludeEvidence)
		group.POST("/insights/runs/:id/confirm", g.Viewer(), insightHandler.ConfirmRun)

		group.GET("/insights/reports/:id", g.Viewer(), insightHandler.GetReport)
		group.DELETE("/insights/reports/:id", g.Viewer(), insightHandler.DeleteReport)
		group.GET("/insights/reports/:id/messages", g.Viewer(), insightHandler.ListReportMessages)
		group.POST("/insights/reports/:id/ask", g.Viewer(), insightHandler.AskReport)

		group.GET("/insights/self", g.Viewer(), insightHandler.GetSelf)
		group.POST("/insights/self/generate", g.Viewer(), insightHandler.GenerateSelf)
		// 历史版本：查看 / 删除 / 按版本隔离的追问
		group.GET("/insights/self/versions/:id", g.Viewer(), insightHandler.GetSelfVersion)
		group.DELETE("/insights/self/versions/:id", g.Viewer(), insightHandler.DeleteSelfVersion)
		group.GET("/insights/self/versions/:id/messages", g.Viewer(), insightHandler.ListSelfMessages)
		group.POST("/insights/self/versions/:id/ask", g.Viewer(), insightHandler.AskSelf)
		// 我的改变：最新一份个人变化分析（覆盖更新）+ 追问
		group.GET("/insights/self/change", g.Viewer(), insightHandler.GetSelfChange)
		group.POST("/insights/self/change/generate", g.Viewer(), insightHandler.GenerateSelfChange)
		group.GET("/insights/self/change/messages", g.Viewer(), insightHandler.ListSelfChangeMessages)
		group.POST("/insights/self/change/ask", g.Viewer(), insightHandler.AskSelfChange)
		group.GET("/insights/privacy", g.Viewer(), insightHandler.GetPrivacy)
		group.PUT("/insights/privacy", g.Viewer(), insightHandler.UpdatePrivacy)

		// 个性探索：方向 + 按方向生成推荐（可联网检索，只发中性检索词）。
		group.GET("/insights/explore/overview", g.Viewer(), insightHandler.ExploreOverview)
		group.POST("/insights/explore/directions", g.Viewer(), insightHandler.CreateExploreDirection)
		// restore-builtin 必须注册在 :id 之前，避免被当成方向 id。
		group.POST("/insights/explore/directions/restore-builtin", g.Viewer(), insightHandler.RestoreBuiltinExploreDirections)
		group.PUT("/insights/explore/directions/:id", g.Viewer(), insightHandler.UpdateExploreDirection)
		group.DELETE("/insights/explore/directions/:id", g.Viewer(), insightHandler.DeleteExploreDirection)
		group.GET("/insights/explore/directions/:id/results", g.Viewer(), insightHandler.ListExploreResults)
		group.POST("/insights/explore/directions/:id/generate", g.Viewer(), insightHandler.GenerateExplore)
		group.GET("/insights/explore/results/:id", g.Viewer(), insightHandler.GetExploreResult)
		group.POST("/insights/explore/results/:id/cancel", g.Viewer(), insightHandler.CancelExploreResult)
		group.DELETE("/insights/explore/results/:id", g.Viewer(), insightHandler.DeleteExploreResult)
		group.POST("/insights/explore/suggest", g.Viewer(), insightHandler.SuggestExploreDirections)
	}
	if summaryHandler != nil && flags.Summaries {
		// 墨匣「总结」：方案配置 + 范围预览 + 同步 SSE 生成 + 历史记录。
		// 数据源只有当前用户的画布文档，owner 同样只从 ctx 取。
		group.GET("/summaries/plans", g.Viewer(), summaryHandler.ListPlans)
		group.POST("/summaries/plans", g.Viewer(), summaryHandler.CreatePlan)
		group.GET("/summaries/plans/:id", g.Viewer(), summaryHandler.GetPlan)
		group.PUT("/summaries/plans/:id", g.Viewer(), summaryHandler.UpdatePlan)
		group.DELETE("/summaries/plans/:id", g.Viewer(), summaryHandler.DeletePlan)
		group.POST("/summaries/preview", g.Viewer(), summaryHandler.Preview)
		group.GET("/summaries/runs", g.Viewer(), summaryHandler.ListRuns)
		group.POST("/summaries/runs", g.Viewer(), summaryHandler.RunStream)
		group.GET("/summaries/runs/:id", g.Viewer(), summaryHandler.GetRun)
	}
	if meetingHandler != nil && flags.Meetings {
		// 会议记录：录音上传、麦克风边录边传、转写与纪要。
		// 与工作台其他个人资源同一口径（owner 只从 ctx 取），挂在同一组下。
		group.GET("/meeting-recordings", g.Viewer(), meetingHandler.List)
		group.POST("/meeting-recordings", g.Viewer(), meetingHandler.Upload)
		group.POST("/meeting-recordings/mic", g.Viewer(), meetingHandler.StartMic)
		// 转写服务可用性探测：静态路径，必须排在 /:id 之前。
		group.GET("/meeting-recordings/asr-status", g.Viewer(), meetingHandler.ASRStatus)
		// 启停 ASR sidecar 等同于操作宿主机 Docker（会占用/释放数 GB 内存），
		// 只给管理员；普通成员在弹窗里只能看状态。
		group.POST("/meeting-recordings/asr-sidecar/start", g.Admin(), meetingHandler.StartASRSidecar)
		group.POST("/meeting-recordings/asr-sidecar/stop", g.Admin(), meetingHandler.StopASRSidecar)
		// :seq 是分片序号（0 起），幂等重传；必须在 /:id 之前注册以免被吞。
		group.PUT("/meeting-recordings/:id/chunks/:seq", g.Viewer(), meetingHandler.PutChunk)
		// 草稿的录音段：close-part 用静态路径而不是 /parts/close，避免与
		// /parts/:part 在同一层级形成 gin 不允许的 static+param 冲突。
		group.POST("/meeting-recordings/:id/close-part", g.Viewer(), meetingHandler.ClosePart)
		group.DELETE("/meeting-recordings/:id/parts/:part", g.Viewer(), meetingHandler.DeletePart)
		group.GET("/meeting-recordings/:id/parts/:part/audio", g.Viewer(), meetingHandler.GetPartAudio)
		// 回音壁：生成（202 入队）、查询当前文章、标记已保存为墨匣文档。
		group.POST("/meeting-recordings/:id/echo", g.Viewer(), meetingHandler.GenerateEchoArticle)
		group.GET("/meeting-recordings/:id/echo", g.Viewer(), meetingHandler.GetEchoArticle)
		group.PUT("/meeting-recordings/:id/echo/saved", g.Viewer(), meetingHandler.MarkEchoArticleSaved)
		// 音频流（支持 Range）：静态尾段 /audio 不会被 /:id 吞掉（gin 优先匹配
		// 更长的静态路径），但这里仍排在 /:id 之前，读起来与上面的顺序规则一致。
		group.GET("/meeting-recordings/:id/audio", g.Viewer(), meetingHandler.GetAudio)
		// 声浪峰值：按需解码 + 进程内缓存；静态尾段同样要排在 /:id 之前。
		group.GET("/meeting-recordings/:id/waveform", g.Viewer(), meetingHandler.GetWaveform)
		group.POST("/meeting-recordings/:id/finalize", g.Viewer(), meetingHandler.Finalize)
		group.POST("/meeting-recordings/:id/cancel", g.Viewer(), meetingHandler.Cancel)
		group.GET("/meeting-recordings/:id", g.Viewer(), meetingHandler.Get)
		// 改回声标题：纯展示属性，任何状态都可改（含转写中与草稿）。
		group.PATCH("/meeting-recordings/:id", g.Viewer(), meetingHandler.Rename)
		group.POST("/meeting-recordings/:id/retry", g.Viewer(), meetingHandler.Retry)
		group.PUT("/meeting-recordings/:id/speakers", g.Viewer(), meetingHandler.RenameSpeakers)
		group.DELETE("/meeting-recordings/:id", g.Viewer(), meetingHandler.Delete)
	}
}

// RegisterWorkbenchNoticeRoutes 注册用户级通知（tenantless）。
//
// 必须在 /api/v1 组上单独注册，而不是放进 RegisterWorkbenchRoutes：
// 被移出最后一个 workspace 后请求上下文里没有租户，挂在 /workbench 下会被
// Auth 中间件的 TENANT_REQUIRED 拦掉；这里同时把前缀加进 isTenantOptionalAPI。
func RegisterWorkbenchNoticeRoutes(r *gin.RouterGroup, noticeHandler *handler.WorkbenchNoticeHandler) {
	if noticeHandler == nil {
		return
	}
	me := r.Group("/me", middleware.DenyAPIKeyPrincipal())
	me.GET("/workbench-notices", noticeHandler.ListMyNotices)
	me.POST("/workbench-notices/read-all", noticeHandler.MarkAllNoticesRead)
	me.POST("/workbench-notices/:id/read", noticeHandler.MarkNoticeRead)
}
