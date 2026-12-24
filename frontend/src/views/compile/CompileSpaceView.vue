<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  addCompileSource,
  cancelCompileRun,
  createCompileRun,
  downloadCompileExport,
  getCompileAsset,
  getCompileRun,
  getCompileSpace,
  listCompileAssets,
  listCompileEntities,
  listCompileRelations,
  listCompileSources,
  offlineCompileAsset,
  publishCompileAsset,
  removeCompileSource,
  syncCompileAssetNeo4j,
  syncCompileSource,
  updateCompileAssetDraft,
  updateCompileSpace,
} from '@/api/compile'
import type {
  CompileAsset,
  CompileAssetDetail,
  CompileQualityIssue,
  CompileRun,
  CompileSchema,
  CompileSource,
  CompileSpace,
} from '@/api/compile/types'
import { listKnowledgeBases } from '@/api/knowledge-base'
import CompileComposer from './components/CompileComposer.vue'
import SchemaEditor from './components/SchemaEditor.vue'
import InstanceReviewWorkbench from './components/InstanceReviewWorkbench.vue'
import CompileSkillPanel from './components/CompileSkillPanel.vue'
import CompileMetricsDrawer from './components/CompileMetricsDrawer.vue'
import CompileQualityReportDrawer from './components/CompileQualityReportDrawer.vue'
import AssetRevisionDrawer from './components/AssetRevisionDrawer.vue'
import CompileShareDrawer from './components/CompileShareDrawer.vue'
import CompileRefDrawer from './components/CompileRefDrawer.vue'
import {
  assetKindLabel,
  assetMetaLine,
  assetStatusLabel,
  assetStatusPill,
  formatDateTime,
  formatShortTime,
  truncateText,
} from './utils'
import './compile-paper.css'

const route = useRoute()
const router = useRouter()
const spaceId = computed(() => String(route.params.spaceId || ''))

const space = ref<CompileSpace | null>(null)
const sources = ref<CompileSource[]>([])
const assets = ref<CompileAsset[]>([])
const knowledgeBases = ref<any[]>([])
const activeRun = ref<CompileRun | null>(null)
const recentRuns = ref<CompileRun[]>([])
let pollTimer: number | null = null

// 工作台流程：5 步阶段；简报默认收起；知识图谱分支禁用步骤 03
const currentStage = ref(0)
const briefCollapsed = ref(true)
const notesOpen = ref(false)
const graphBranch = ref(false)
const briefEl = ref<HTMLElement | null>(null)

// 步骤 03：Schema 资产与草稿内容
const schemaAssetId = ref('')
const schemaData = ref<CompileSchema | null>(null)
const schemaLoadedKey = ref('')
// 步骤 04：实例资产与审阅 Schema 定义
const reviewAssetId = ref('')
const reviewSchema = ref<CompileSchema | null>(null)
const reviewStats = ref({ pending: 0, approved: 0 })
const workbenchRef = ref<InstanceType<typeof InstanceReviewWorkbench> | null>(null)

// 抽屉
const metricsVisible = ref(false)
const shareVisible = ref(false)
const qualityVisible = ref(false)
const qualityAssetId = ref('')
const qualityAssetName = ref('')
const revisionsVisible = ref(false)
const revisionsAssetId = ref('')
const revisionsAssetName = ref('')
const refVisible = ref(false)

const sourceForm = ref({
  kbId: '',
  scopeType: 'kb' as 'kb' | 'folder' | 'knowledge' | 'wiki',
  scopeIds: '',
  mode: 'once' as 'once' | 'continuous',
})
const syncingSourceId = ref('')
const savingAutoApprove = ref(false)

const shared = computed(() => Boolean(space.value?.shared))
const canShareSpace = computed(
  () => !shared.value && Boolean(space.value?.id) && space.value?.visibility !== 'private',
)
const schemaAssets = computed(() => assets.value.filter((a) => a.kind === 'ontology_schema'))
const instanceAssets = computed(() =>
  assets.value
    .filter((a) => a.kind === 'ontology' || a.kind === 'knowledge_graph')
    .sort((a, b) => new Date(b.updated_at).getTime() - new Date(a.updated_at).getTime()),
)
const publishedAssets = computed(() =>
  assets.value
    .filter((a) => a.status === 'published')
    .sort((a, b) => new Date(b.published_at || b.updated_at).getTime() - new Date(a.published_at || a.updated_at).getTime()),
)
const selectedSchemaAsset = computed(
  () => schemaAssets.value.find((a) => a.id === schemaAssetId.value) || null,
)
const selectedReviewAsset = computed(
  () => instanceAssets.value.find((a) => a.id === reviewAssetId.value) || null,
)
const documentKbs = computed(() =>
  knowledgeBases.value.filter((kb) => (kb.type || 'document') === 'document'),
)

const sourceOptions = computed(() =>
  sources.value.map((src) => {
    const kbName = knowledgeBases.value.find((k) => k.id === src.kb_id)?.name || src.kb_id
    const scopeLabel =
      src.scope_type === 'kb'
        ? '全部文档'
        : src.scope_type === 'wiki'
          ? 'Wiki'
          : src.scope_ids?.slice(0, 2).join('、') || src.scope_type
    return {
      id: src.id,
      label: `${kbName} · ${scopeLabel}`,
      meta: src.mode === 'continuous' ? '持续导入' : '一次性引用',
    }
  }),
)

const continuousCount = computed(() => sources.value.filter((s) => s.mode === 'continuous').length)
const draftReviewCount = computed(() => assets.value.length - publishedAssets.value.length)
const objectCount = computed(() => schemaData.value?.objects?.length || 0)
const latestRun = computed(() => recentRuns.value[0] || activeRun.value || null)

// 取空间引用知识中首个启用 Wiki 的知识库，用于「打开 Wiki」跳转入口
const wikiEntryKB = computed(() => {
  for (const src of sources.value) {
    const kb = knowledgeBases.value.find((k) => k.id === src.kb_id)
    if (kb?.indexing_strategy?.wiki_enabled) return kb
  }
  return null
})
const openWiki = () => {
  if (!wikiEntryKB.value) return
  router.push({ path: `/platform/knowledge-bases/${wikiEntryKB.value.id}`, query: { tab: 'wiki' } })
}

const extractSchema = (detail: CompileAssetDetail | null): CompileSchema | null => {
  if (!detail) return null
  if (detail.schema) return detail.schema
  const content: any = (detail.asset as any)?.content
  if (content && Array.isArray(content.objects)) return content as CompileSchema
  return null
}

const loadSpace = async () => {
  space.value = await getCompileSpace(spaceId.value)
  if (space.value?.shared) {
    currentStage.value = 3
  }
}
const loadSources = async () => {
  const resp = await listCompileSources(spaceId.value)
  sources.value = resp.sources || []
}
const loadKnowledgeBases = async () => {
  try {
    const resp: any = await listKnowledgeBases()
    const list = resp?.data ?? resp?.knowledge_bases ?? (Array.isArray(resp) ? resp : [])
    knowledgeBases.value = Array.isArray(list) ? list : []
  } catch {
    knowledgeBases.value = []
  }
}

const loadSchemaDetail = async (assetId: string) => {
  if (!assetId) {
    schemaData.value = null
    schemaLoadedKey.value = ''
    return
  }
  const asset = assets.value.find((a) => a.id === assetId)
  schemaLoadedKey.value = `${assetId}:${asset?.updated_at || ''}`
  try {
    const detail = await getCompileAsset(assetId)
    schemaData.value = extractSchema(detail)
  } catch {
    schemaData.value = null
  }
}

const loadReviewSchema = async () => {
  if (!reviewAssetId.value) {
    reviewSchema.value = null
    return
  }
  try {
    const detail = await getCompileAsset(reviewAssetId.value)
    reviewSchema.value = extractSchema(detail) || schemaData.value
  } catch {
    reviewSchema.value = schemaData.value
  }
}

const refreshReviewStats = async () => {
  if (!reviewAssetId.value) {
    reviewStats.value = { pending: 0, approved: 0 }
    return
  }
  try {
    const assetId = reviewAssetId.value
    const [ep, rp, ea, ra] = await Promise.all([
      listCompileEntities(assetId, { status: 'pending', page: 1, page_size: 1 }),
      listCompileRelations(assetId, { status: 'pending', page: 1, page_size: 1 }),
      listCompileEntities(assetId, { status: 'approved', page: 1, page_size: 1 }),
      listCompileRelations(assetId, { status: 'approved', page: 1, page_size: 1 }),
    ])
    reviewStats.value = {
      pending: (ep.total || 0) + (rp.total || 0),
      approved: (ea.total || 0) + (ra.total || 0),
    }
  } catch {
    reviewStats.value = { pending: 0, approved: 0 }
  }
}

// 保证 Schema / 实例资产有默认选中项
const ensureSelections = () => {
  if (!schemaAssets.value.some((a) => a.id === schemaAssetId.value)) {
    const sorted = [...schemaAssets.value].sort(
      (a, b) => new Date(b.updated_at).getTime() - new Date(a.updated_at).getTime(),
    )
    const draft = sorted.find((a) => a.status === 'draft')
    schemaAssetId.value = (draft || sorted[0])?.id || ''
  }
  if (!instanceAssets.value.some((a) => a.id === reviewAssetId.value)) {
    const publishedOntology = instanceAssets.value.find(
      (a) => a.kind === 'ontology' && a.status === 'published',
    )
    reviewAssetId.value = (publishedOntology || instanceAssets.value[0])?.id || ''
  }
}

const loadAssets = async () => {
  const resp = await listCompileAssets(spaceId.value)
  assets.value = resp.assets || []
  ensureSelections()
  // 仅当 Schema 资产或其更新时间变化时重载草稿，避免其他步骤刷新时冲掉未保存的编辑
  const schemaAsset = assets.value.find((a) => a.id === schemaAssetId.value)
  const schemaKey = schemaAsset ? `${schemaAsset.id}:${schemaAsset.updated_at}` : ''
  if (schemaKey !== schemaLoadedKey.value) {
    await loadSchemaDetail(schemaAssetId.value)
  }
  await loadReviewSchema()
  await refreshReviewStats()
}

const selectSchemaAsset = async (asset: CompileAsset) => {
  schemaAssetId.value = asset.id
  await loadSchemaDetail(asset.id)
}

const selectReviewAsset = async (asset: CompileAsset) => {
  reviewAssetId.value = asset.id
  currentStage.value = 3
  await Promise.all([loadReviewSchema(), refreshReviewStats()])
}

/* ---------- 轮询编译任务 ---------- */
const stopPolling = () => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

const updateRecentRun = (run: CompileRun) => {
  const index = recentRuns.value.findIndex((item) => item.id === run.id)
  if (index >= 0) {
    recentRuns.value = recentRuns.value.map((item) => (item.id === run.id ? run : item))
  } else {
    recentRuns.value = [run, ...recentRuns.value]
  }
}

const selectLatestAsset = async (kind: 'ontology_schema' | 'knowledge_graph', targetId?: string) => {
  if (targetId && assets.value.some((a) => a.id === targetId)) {
    if (kind === 'ontology_schema') {
      await selectSchemaAsset(assets.value.find((a) => a.id === targetId)!)
    } else {
      await selectReviewAsset(assets.value.find((a) => a.id === targetId)!)
    }
    return
  }
  const candidates = assets.value
    .filter((a) => a.kind === kind)
    .sort((a, b) => new Date(b.updated_at).getTime() - new Date(a.updated_at).getTime())
  const picked = candidates[0]
  if (!picked) return
  if (kind === 'ontology_schema') await selectSchemaAsset(picked)
  else await selectReviewAsset(picked)
}

const onRunSucceeded = async (run: CompileRun) => {
  await loadAssets()
  if (run.type === 'plan') {
    await selectLatestAsset('ontology_schema', run.target_asset_id || undefined)
    markGraphBranch(false)
    MessagePlugin.success('Schema 提案已生成，可进入步骤 03 审阅与编辑')
  } else {
    await selectLatestAsset('knowledge_graph', run.target_asset_id || undefined)
    markGraphBranch(true)
    MessagePlugin.success('知识图谱构建已完成，可进入步骤 04 图谱视图审阅（步骤 03 不适用）')
  }
}

const pollRun = (runId: string) => {
  stopPolling()
  pollTimer = window.setInterval(async () => {
    try {
      const run = await getCompileRun(runId)
      activeRun.value = run
      updateRecentRun(run)
      if (['succeeded', 'failed', 'cancelled'].includes(run.status)) {
        stopPolling()
        if (run.status === 'succeeded') {
          await onRunSucceeded(run)
        } else if (run.status === 'failed') {
          MessagePlugin.error(run.error || '编译任务失败')
        }
      }
    } catch {
      stopPolling()
    }
  }, 1500)
}

const submitPlan = async (payload: {
  template: 'ontology' | 'graph'
  prompt: string
  inputSchema?: string
  sourceIds?: string[]
  skillIds?: string[]
}) => {
  try {
    const sourceIds = payload.sourceIds?.length ? payload.sourceIds : undefined
    const skillIds = payload.skillIds?.length ? payload.skillIds : undefined
    if (payload.template === 'graph') {
      const run = await createCompileRun(spaceId.value, {
        type: 'build',
        template: 'graph',
        prompt: payload.prompt,
        source_ids: sourceIds,
        skill_ids: skillIds,
      })
      activeRun.value = run
      updateRecentRun(run)
      MessagePlugin.success('已创建知识图谱构建任务')
      pollRun(run.id)
      return
    }
    let inputSchema: unknown
    if (payload.inputSchema) {
      try {
        inputSchema = JSON.parse(payload.inputSchema)
      } catch {
        inputSchema = undefined
      }
    }
    const run = await createCompileRun(spaceId.value, {
      type: 'plan',
      template: 'ontology',
      prompt: payload.prompt,
      input_schema: inputSchema,
      source_ids: sourceIds,
      skill_ids: skillIds,
    })
    activeRun.value = run
    updateRecentRun(run)
    MessagePlugin.success('已创建 Schema 提案任务')
    pollRun(run.id)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '创建任务失败')
  }
}

const cancelRun = async (runId: string) => {
  try {
    await cancelCompileRun(runId)
    stopPolling()
    const run = await getCompileRun(runId)
    activeRun.value = run
    updateRecentRun(run)
    MessagePlugin.success('任务已取消')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '取消失败')
  }
}

/* ---------- 步骤 01：引用知识 ---------- */
const refreshSources = async () => {
  await loadSources()
  MessagePlugin.success('引用知识列表已刷新')
}
const addSource = async () => {
  if (!sourceForm.value.kbId) {
    MessagePlugin.warning('请选择文档型知识库')
    return
  }
  const scopeIds =
    sourceForm.value.scopeType === 'kb'
      ? []
      : sourceForm.value.scopeIds
          .split(/[,，\n]/)
          .map((s) => s.trim())
          .filter(Boolean)
  if (sourceForm.value.scopeType !== 'kb' && scopeIds.length === 0) {
    MessagePlugin.warning('请输入文件夹、文档 ID 或 Wiki 页面 / 目录')
    return
  }
  try {
    await addCompileSource(spaceId.value, {
      kb_id: sourceForm.value.kbId,
      scope_type: sourceForm.value.scopeType,
      scope_ids: scopeIds,
      mode: sourceForm.value.mode,
    })
    sourceForm.value = { kbId: '', scopeType: 'kb', scopeIds: '', mode: 'once' }
    await loadSources()
    MessagePlugin.success('引用知识已添加')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '添加失败')
  }
}

const syncSource = async (source: CompileSource) => {
  syncingSourceId.value = source.id
  try {
    const resp = await syncCompileSource(source.id)
    if (resp.already_running) {
      MessagePlugin.info('该来源已有增量构建任务在执行')
    } else if (resp.changed === 0) {
      MessagePlugin.success('没有变更文档，无需构建')
    } else {
      MessagePlugin.success(`已触发增量构建：新增 ${resp.added}，更新 ${resp.updated}`)
      if (resp.run) {
        activeRun.value = resp.run
        updateRecentRun(resp.run)
        pollRun(resp.run.id)
      }
      window.setTimeout(loadAssets, 2500)
    }
    await loadSources()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '同步失败')
  } finally {
    syncingSourceId.value = ''
  }
}

const removeSource = async (source: CompileSource) => {
  if (!window.confirm('确认移除该引用知识？已发布资产不会被删除。')) return
  try {
    await removeCompileSource(source.id)
    await loadSources()
    MessagePlugin.success('已移除引用知识')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '移除失败')
  }
}

/* ---------- 步骤 03：Schema 保存 / 发布 / 下线 ---------- */
const saveSchemaDraft = async (schema: CompileSchema) => {
  if (!selectedSchemaAsset.value) return
  try {
    await updateCompileAssetDraft(selectedSchemaAsset.value.id, schema)
    MessagePlugin.success('Schema 草稿已保存')
    await loadAssets()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存失败')
  }
}

const publishSchema = async (schema: CompileSchema) => {
  if (!selectedSchemaAsset.value) return
  const assetId = selectedSchemaAsset.value.id
  try {
    await updateCompileAssetDraft(assetId, schema)
    if (!window.confirm('发布 Schema 后将自动创建/更新实例资产并触发构建，确认发布？')) return
    await publishCompileAsset(assetId, { change_summary: '发布 Schema' })
    MessagePlugin.success('Schema 已发布，已触发实例构建')
    await loadAssets()
    await loadSchemaDetail(assetId)
    window.setTimeout(loadAssets, 2500)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '发布失败')
  }
}

const offlineSchema = async () => {
  if (!selectedSchemaAsset.value) return
  try {
    await offlineCompileAsset(selectedSchemaAsset.value.id)
    MessagePlugin.success('Schema 已下线，可继续编辑')
    await loadAssets()
    await loadSchemaDetail(selectedSchemaAsset.value.id)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '下线失败')
  }
}

const exportYaml = async () => {
  if (!selectedSchemaAsset.value) return
  await exportAsset(selectedSchemaAsset.value, 'yaml')
}

/* ---------- 步骤 04 / 05：发布、导出、同步、抽屉 ---------- */
const publishInstances = async () => {
  if (!reviewAssetId.value) return
  const asset = assets.value.find((a) => a.id === reviewAssetId.value)
  if (!asset) return
  if (!window.confirm('确认将已通过审阅的实例发布为不可变版本？')) return
  try {
    await publishCompileAsset(asset.id, { change_summary: '发布实例' })
    MessagePlugin.success('实例资产已发布')
    await loadAssets()
    window.setTimeout(loadAssets, 2500)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '发布失败')
  }
}

const exportAsset = async (asset: CompileAsset, format: 'zip' | 'json' | 'yaml' | 'ttl') => {
  try {
    await downloadCompileExport(asset.id, format)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '导出失败')
  }
}

const syncNeo4j = async (asset: CompileAsset) => {
  try {
    const resp = await syncCompileAssetNeo4j(asset.id)
    MessagePlugin.success(`已同步到 Neo4j：${resp.nodes} 个节点 / ${resp.relations} 条关系，GraphRAG 可按源知识库检索`)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '同步 Neo4j 失败')
  }
}

const openQuality = (asset: CompileAsset) => {
  qualityAssetId.value = asset.id
  qualityAssetName.value = asset.name
  qualityVisible.value = true
}

const openRevisions = (asset: CompileAsset) => {
  revisionsAssetId.value = asset.id
  revisionsAssetName.value = asset.name
  revisionsVisible.value = true
}

const openCurrentSchemaRevisions = () => {
  if (selectedSchemaAsset.value) openRevisions(selectedSchemaAsset.value)
}

const onQualityLocate = async (issue: CompileQualityIssue) => {
  qualityVisible.value = false
  // 若质量报告来自其他实例资产，先切换到该资产再定位实例
  const targetAsset = assets.value.find((a) => a.id === qualityAssetId.value)
  if (
    targetAsset &&
    (targetAsset.kind === 'ontology' || targetAsset.kind === 'knowledge_graph') &&
    targetAsset.id !== reviewAssetId.value
  ) {
    reviewAssetId.value = targetAsset.id
    await Promise.all([loadReviewSchema(), refreshReviewStats()])
  }
  currentStage.value = 3
  await nextTick()
  await workbenchRef.value?.openInstanceById(issue.kind === 'relation' ? 'relation' : 'entity', issue.id, issue.name)
}

const onAssetReverted = async () => {
  await loadAssets()
}

/* ---------- 顶栏：高置信度自动通过 ---------- */
// 自动通过配置变更后，后端会回扫已有待审实例；前端同步刷新资产、统计与审阅列表
const refreshAfterAutoApprove = async () => {
  await loadAssets()
  await refreshReviewStats()
  await workbenchRef.value?.reload()
}
const onAutoApproveChange = async (event: Event) => {
  const enabled = (event.target as HTMLInputElement).checked
  savingAutoApprove.value = true
  try {
    space.value = await updateCompileSpace(spaceId.value, { auto_approve_enabled: enabled })
    const approved = Number(space.value.auto_approved_count || 0)
    if (!enabled) {
      MessagePlugin.success('已关闭高置信度自动通过')
    } else if (approved > 0) {
      MessagePlugin.success(`已开启高置信度自动通过，已自动通过 ${approved} 条待审实例`)
    } else {
      MessagePlugin.success('已开启高置信度自动通过（暂无符合条件的待审实例）')
    }
    if (enabled) await refreshAfterAutoApprove()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '更新失败')
    await loadSpace()
  } finally {
    savingAutoApprove.value = false
  }
}
const onThresholdChange = async (event: Event) => {
  const value = Number((event.target as HTMLInputElement).value)
  if (!Number.isFinite(value) || value <= 0 || value > 1) {
    MessagePlugin.warning('自动通过阈值需在 (0, 1] 之间')
    await loadSpace()
    return
  }
  try {
    space.value = await updateCompileSpace(spaceId.value, { auto_approve_threshold: value })
    const approved = Number(space.value.auto_approved_count || 0)
    MessagePlugin.success(
      approved > 0 ? `自动通过阈值已更新，已自动通过 ${approved} 条待审实例` : '自动通过阈值已更新',
    )
    if (approved > 0) await refreshAfterAutoApprove()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '更新失败')
    await loadSpace()
  }
}

/* ---------- 简报与步骤导航 ---------- */
const toggleBrief = () => {
  briefCollapsed.value = !briefCollapsed.value
  if (!briefCollapsed.value) {
    nextTick(() => briefEl.value?.scrollIntoView({ behavior: 'smooth', block: 'start' }))
  }
}
const toggleNotes = () => {
  notesOpen.value = !notesOpen.value
}

const markGraphBranch = (active: boolean) => {
  graphBranch.value = Boolean(active) && !shared.value
  if (graphBranch.value && currentStage.value === 2) currentStage.value = 3
}

// 数据解锁口径：前向跳转需具备对应前置数据；回退不受限
const forwardBlockReason = (index: number): string => {
  if (index === 1 && sources.value.length === 0) return '请先添加引用知识后再进入步骤 02'
  if (index === 2 && schemaAssets.value.length === 0) return '尚无本体 Schema 资产，请先在步骤 02 生成 Schema 提案'
  if (index === 3 && instanceAssets.value.length === 0) return '尚无实例资产，请先发布本体 Schema 或构建知识图谱'
  if (index === 4 && publishedAssets.value.length === 0) return '尚无已发布资产，请先完成实例审阅并发布'
  return ''
}

const setStage = (index: number) => {
  if (index < 0 || index > 4 || index === currentStage.value) return
  if (shared.value && index <= 2) {
    MessagePlugin.warning('组织共享空间为只读，步骤 01–03 不可用')
    return
  }
  if (!shared.value && index === 2 && graphBranch.value) {
    MessagePlugin.warning('知识图谱直接构建图谱，不经过本体 Schema 审阅；请在步骤 04 图谱视图审阅')
    return
  }
  // 仅限制前向跳转：目标步骤满足数据前置才允许进入，回退始终放行
  if (index > currentStage.value) {
    const reason = forwardBlockReason(index)
    if (reason) {
      MessagePlugin.warning(reason)
      return
    }
  }
  currentStage.value = index
}

const stageList = computed(() => {
  const schemaAsset = selectedSchemaAsset.value
  const schemaMeta = schemaAsset
    ? `${assetStatusLabel(schemaAsset.status)} v${schemaAsset.current_version} · ${schemaData.value?.objects?.length ?? 0} 对象 / ${schemaData.value?.relations?.length ?? 0} 关系`
    : '暂无 Schema 资产'
  const schemaState = shared.value
    ? '只读锁定'
    : graphBranch.value
      ? '不适用'
      : schemaAsset
        ? schemaAsset.status === 'published'
          ? '已发布'
          : '待发布'
        : '待配置'
  const run = activeRun.value
  const running = run && ['queued', 'running'].includes(run.status)
  const base = [
    {
      no: 'STEP 01',
      name: '引用知识',
      desc: '从知识库引入文档来源',
      state: shared.value ? '只读锁定' : sources.value.length ? '已配置' : '待配置',
      meta: `${sources.value.length} 个来源 · 持续导入 ${continuousCount.value}`,
      locked: shared.value,
      na: false,
    },
    {
      no: 'STEP 02',
      name: '编译目标',
      desc: '本体语义出 Schema 提案；知识图谱直接构建',
      state: shared.value ? '只读锁定' : sources.value.length === 0 ? '待配置' : running ? '运行中' : '待运行',
      meta:
        sources.value.length === 0
          ? '请先在步骤 01 添加引用'
          : latestRun.value
            ? `${latestRun.value.type === 'plan' ? 'Schema 提案' : '图谱构建'} ${formatShortTime(latestRun.value.updated_at)}`
            : '暂未运行任务',
      locked: shared.value,
      na: false,
    },
    {
      no: 'STEP 03',
      name: '本体 Schema 审阅',
      desc: '增删改对象、属性与关系后发布',
      state: schemaState,
      meta: schemaMeta,
      locked: shared.value,
      na: !shared.value && graphBranch.value,
    },
    {
      no: 'STEP 04',
      name: '审阅并发布实例',
      desc: '大弹窗审阅：证据 / 编辑 / 拆分 / 图谱，收口发布',
      state: instanceAssets.value.length === 0 && !shared.value ? '待生成' : '待审阅',
      meta:
        shared.value
          ? `已发布 ${reviewStats.value.approved} 条`
          : instanceAssets.value.length === 0
            ? '暂无实例资产'
            : `待审阅 ${reviewStats.value.pending} 条 · 已通过 ${reviewStats.value.approved} 条`,
      locked: false,
      na: false,
    },
    {
      no: 'STEP 05',
      name: '导出与消费',
      desc: '导出、同步图谱、Skill 与引用',
      state: publishedAssets.value.length ? '可消费' : '待发布',
      meta: `已发布 ${publishedAssets.value.length} 份资产`,
      locked: false,
      na: false,
    },
  ]
  // 只有未解锁的前向步骤显示置灰与原因提示
  return base.map((stage, index) => {
    const forwardReason = index > currentStage.value && !stage.locked && !stage.na ? forwardBlockReason(index) : ''
    return { ...stage, blocked: Boolean(forwardReason), blockReason: forwardReason }
  })
})

const runTitle = (run: CompileRun | null) => {
  if (!run) return ''
  const base = run.type === 'plan' ? 'Schema 提案任务' : '知识图谱构建任务'
  const statusLabel =
    run.status === 'succeeded'
      ? '已完成'
      : run.status === 'failed'
        ? '失败'
        : run.status === 'cancelled'
          ? '已取消'
          : '运行中'
  return `${base} · ${statusLabel}`
}
const runStatusText = (status: string) => {
  if (status === 'succeeded') return '已完成'
  if (status === 'failed') return '失败'
  if (status === 'cancelled') return '已取消'
  return '运行中'
}
const runPillClass = (status: string) => {
  if (status === 'succeeded') return 'pill pill--run'
  if (status === 'failed') return 'pill pill--red'
  if (status === 'cancelled') return 'pill pill--mute'
  return 'pill pill--amber'
}
const runActive = computed(
  () => Boolean(activeRun.value && ['queued', 'running'].includes(activeRun.value.status)),
)
const gotoAfterRun = () => {
  const run = activeRun.value
  if (!run || run.status !== 'succeeded') return
  if (run.type === 'build') {
    setStage(3)
  } else {
    setStage(2)
  }
}

const closeAllOverlays = () => {
  metricsVisible.value = false
  shareVisible.value = false
  qualityVisible.value = false
  revisionsVisible.value = false
  refVisible.value = false
}

const onKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape') closeAllOverlays()
}

onMounted(async () => {
  window.addEventListener('keydown', onKeydown)
  try {
    await Promise.all([
      loadSpace(),
      loadSources().catch(() => {
        sources.value = []
      }),
      loadKnowledgeBases(),
    ])
    await loadAssets()
    // 从行业模板一键创建后带 asset 参数进入：直接定位到对应 Schema / 实例资产
    const targetAssetId = String(route.query.asset || '')
    if (targetAssetId) {
      const matched = assets.value.find((a) => a.id === targetAssetId)
      if (matched) {
        if (matched.kind === 'ontology_schema') {
          await selectSchemaAsset(matched)
          currentStage.value = 2
        } else if (matched.kind === 'ontology' || matched.kind === 'knowledge_graph') {
          await selectReviewAsset(matched)
        }
      }
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载编译空间失败')
  }
})
onUnmounted(() => {
  stopPolling()
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div class="cp-scope" :class="{ 'is-readonly': shared }">
    <header class="cp-topbar">
      <div class="cp-brand" @click="router.push('/platform/compile')">
        <span class="cp-brand__mark">知</span>
        <span class="cp-brand__word">知识编译</span>
      </div>
      <button class="cp-back" type="button" @click="router.push('/platform/compile')">
        <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M19 12H5m6-6-6 6 6 6" /></svg>
        编译空间
      </button>
      <span class="cp-topbar__crumb">/ <b>{{ space?.name || '编译空间' }}</b></span>
      <div class="cp-topbar__right">
        <template v-if="!shared">
          <label class="toggle" title="开启后仅达到阈值且无质量提示 / 冲突的实例自动通过">
            <input
              type="checkbox"
              :checked="Boolean(space?.auto_approve_enabled)"
              :disabled="savingAutoApprove"
              @change="onAutoApproveChange"
            />
            <span>高置信度自动通过</span>
          </label>
          <input
            class="threshold"
            type="number"
            min="0.01"
            max="1"
            step="0.01"
            :value="space?.auto_approve_threshold"
            :title="space?.auto_approve_enabled ? '自动通过开启时不可修改阈值，请先关闭开关' : '自动通过置信度阈值 (0, 1]'"
            :disabled="Boolean(space?.auto_approve_enabled)"
            @change="onThresholdChange"
          />
        </template>
        <button v-if="!shared && wikiEntryKB" class="btn btn--ghost" type="button" @click="openWiki">打开 Wiki</button>
        <button v-if="canShareSpace" class="btn btn--ghost" type="button" @click="shareVisible = true">组织共享</button>
        <span v-if="shared" class="pill pill--blue"><i></i>组织共享 · 只读</span>
        <span v-else-if="space?.visibility === 'private'" class="pill pill--amber"><i></i>私有</span>
        <span v-else class="pill pill--run"><i></i>工作空间</span>
      </div>
    </header>

    <main class="scroll-y">
      <div class="page page--workspace">
        <!-- 组织共享空间只读提示 -->
        <div v-if="shared" class="readonly-banner">
          <span class="readonly-banner__k">Read-only</span>
          <span>
            组织共享空间（只读）· <b>{{ space?.organization_name || '组织' }}</b> · 仅展示已发布资产，步骤 01–03 不可用；草稿与未发布内容不可见。
          </span>
        </div>

        <!-- 开篇简报：默认收起，仅显示一行摘要 -->
        <section ref="briefEl" class="brief brief--space rise" :class="{ 'is-collapsed': briefCollapsed }">
          <div class="brief-mini">
            <span class="eyebrow"><i class="pulse"></i>知识编译 · 编译空间</span>
            <h2 class="brief-mini__title">{{ space?.name || '编译空间' }}</h2>
            <span v-if="shared" class="pill pill--blue"><i></i>组织共享 · 只读</span>
            <span v-else-if="space?.visibility === 'private'" class="pill pill--amber"><i></i>私有</span>
            <span v-else class="pill pill--run"><i></i>工作空间</span>
            <span class="brief-mini__meta">
              引用知识 {{ sources.length }} · 编译资产 {{ assets.length }} · 已发布 {{ publishedAssets.length }} · 待审阅
              <b>{{ shared ? '—' : reviewStats.pending }}</b>
            </span>
            <span class="brief-mini__spacer"></span>
            <button class="btn btn--sm btn--ghost" type="button" @click="metricsVisible = true">编译效果 →</button>
            <button class="btn btn--sm btn--moss" type="button" @click="toggleBrief">展开简报 ↓</button>
          </div>

          <div class="brief-full">
            <div class="brief__main">
              <div class="eyebrow"><i class="pulse"></i>知识编译 · 编译空间</div>
              <div class="brief-space__title">
                <h1>{{ space?.name || '编译空间' }}</h1>
                <span v-if="shared" class="pill pill--blue"><i></i>组织共享 · 只读</span>
                <span v-else-if="space?.visibility === 'private'" class="pill pill--amber"><i></i>私有</span>
                <span v-else class="pill pill--run"><i></i>工作空间</span>
              </div>
              <p class="brief__sub">
                {{ space?.description || '按业务域将文档编译为本体 Schema 与结构化实例，经人工审阅后发布与导出。' }}
                更新于 <b>{{ formatDateTime(space?.updated_at) }}</b>
              </p>
              <div class="chips">
                <span class="chip"><i></i>引用知识 {{ sources.length }} 个来源</span>
                <span v-if="continuousCount > 0" class="chip">持续导入 · 增量构建</span>
                <span class="chip" :class="{ 'chip--warn': !space?.auto_approve_enabled }">
                  高置信度自动通过：{{ space?.auto_approve_enabled ? '开启' : '关闭' }} · 阈值 {{ space?.auto_approve_threshold }}
                </span>
                <span class="chip chip--ghost">
                  最近任务：{{ latestRun ? `${latestRun.type === 'plan' ? 'Schema 提案' : '图谱构建'} ${formatShortTime(latestRun.updated_at)}` : '暂无' }}
                </span>
              </div>
            </div>

            <div class="brief__side">
              <div class="brief__side-note">
                <span>Space · 运行态势</span>
                <span style="display: inline-flex; align-items: center; gap: 9px">
                  <button type="button" @click="metricsVisible = true">编译效果 →</button>
                  <button type="button" @click="toggleBrief">收起简报 ↑</button>
                </span>
              </div>
              <div class="stats" role="group" aria-label="空间运行态势">
                <div class="stat">
                  <span class="stat__k"><i style="background: var(--moss-bright)"></i>引用知识</span>
                  <span class="stat__v">{{ sources.length }}<small>个来源</small></span>
                </div>
                <div class="stat">
                  <span class="stat__k"><i style="background: var(--slate)"></i>编译资产</span>
                  <span class="stat__v">{{ assets.length }}<small>份</small></span>
                </div>
                <div class="stat stat--all">
                  <span class="stat__k"><i style="background: var(--moss)"></i>已发布</span>
                  <span class="stat__v">{{ publishedAssets.length }}<small>份</small></span>
                </div>
                <div class="stat">
                  <span class="stat__k"><i style="background: var(--amber)"></i>草稿 / 审阅中</span>
                  <span class="stat__v">{{ draftReviewCount }}<small>份</small></span>
                </div>
                <div class="stat">
                  <span class="stat__k"><i style="background: var(--blue)"></i>待审阅实例</span>
                  <span class="stat__v">{{ shared ? '—' : reviewStats.pending }}<small>条</small></span>
                </div>
                <div class="stat">
                  <span class="stat__k"><i></i>本体对象</span>
                  <span class="stat__v">{{ objectCount }}<small>类</small></span>
                </div>
              </div>
            </div>

            <!-- 实现功能说明（默认收起） -->
            <div class="brief-notes" :class="{ 'is-collapsed': !notesOpen }">
              <div class="notes-block">
                <div class="notes-head">
                  <span class="notes-k">Features</span>
                  <b>实现功能说明</b>
                  <span>本空间当前已实现的能力范围</span>
                  <button class="notes-toggle" type="button" @click="toggleNotes">收起说明 ↑</button>
                </div>
                <div class="feat-grid">
                  <div class="feat"><i></i><div><b>本体 Schema 建模与版本</b><span>对象、属性、关系可视化编辑；草稿保存，已发布版本只读并保留修订历史。</span></div></div>
                  <div class="feat"><i></i><div><b>AI Schema 提案与图谱构建</b><span>本体语义按业务目标生成 Schema 草稿；知识图谱直接从文档抽取实体与关系构建图谱。</span></div></div>
                  <div class="feat"><i></i><div><b>实体与关系抽取</b><span>将引用文档编译为结构化实例，构建实例资产供审阅与检索消费。</span></div></div>
                  <div class="feat"><i></i><div><b>实例审阅与驳回</b><span>草稿编辑、逐条通过 / 驳回；仅已通过实例进入发布快照，可回溯历史版本。</span></div></div>
                  <div class="feat"><i></i><div><b>图谱探索</b><span>以节点与关系呈现编译图谱，点击节点回到实例列表定位对应实体。</span></div></div>
                  <div class="feat"><i></i><div><b>高置信度自动通过</b><span>可配置阈值（0, 1]；达阈值且无质量提示 / 冲突的实例自动通过，默认关闭。</span></div></div>
                  <div class="feat"><i></i><div><b>质量报告与编译指标</b><span>按资产查看字段完整率、冲突与证据链；按空间查看编译效果指标。</span></div></div>
                  <div class="feat"><i></i><div><b>组织共享与导出消费</b><span>共享空间只读且仅暴露已发布资产；支持多格式导出、Neo4j 同步与 Skill 指令包。</span></div></div>
                </div>
              </div>
            </div>
            <div v-if="!notesOpen" class="brief-notes-mask" style="display: flex; grid-column: 1 / -1">
              <span>包含 <b>实现功能说明</b>（8 项能力）</span>
              <button class="notes-toggle" type="button" style="color: var(--moss); font-size: 11px" @click="toggleNotes">展开说明 ↓</button>
            </div>
          </div>
        </section>

        <!-- 流程导航：5 步 -->
        <nav class="stage-rail rise" aria-label="编译流程">
          <button
            v-for="(stage, index) in stageList"
            :key="stage.no"
            class="stage"
            :class="{ 'is-on': currentStage === index, 'is-done': index < currentStage, 'is-locked': stage.locked, 'is-na': stage.na, 'is-blocked': stage.blocked }"
            type="button"
            :title="stage.blockReason || undefined"
            @click="setStage(index)"
          >
            <span class="stage__top">
              <span class="stage__no">{{ stage.no }}</span>
              <span class="stage__state">{{ stage.state }}</span>
            </span>
            <b class="stage__name">{{ stage.name }}</b>
            <span class="stage__desc">{{ stage.desc }}</span>
            <span class="stage__meta">{{ stage.meta }}</span>
          </button>
        </nav>

        <div class="stage-panels rise">
          <!-- ============ 步骤 01：引用知识 ============ -->
          <section v-show="currentStage === 0" class="stage-panel is-on">
            <div class="stage-grid">
              <div class="panel">
                <div class="panel__head">
                  <div>
                    <div class="panel__eyebrow">Step 01 · Sources</div>
                    <div class="panel__title">引用知识 <small>已引用 {{ sources.length }} 个来源</small></div>
                    <div class="panel__sub">从文档型知识库按整库 / 文件夹 / 文档 ID / Wiki 引入；持续导入会在来源变更时自动增量构建。</div>
                  </div>
                  <div class="panel__acts">
                    <button class="btn btn--sm btn--ghost" type="button" @click="refreshSources">刷新</button>
                  </div>
                </div>

                <div v-if="sources.length === 0" class="empty-inline">暂无引用知识，请在下方添加第一个来源</div>
                <div v-for="src in sources" :key="src.id" class="srow">
                  <span class="srow__ico">
                    <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M5 4.5h11a2 2 0 0 1 2 2v13H7a2 2 0 0 1-2-2z" /><path d="M5 17.5A2 2 0 0 1 7 15.5h11" /></svg>
                  </span>
                  <div class="srow__main">
                    <div class="srow__name">
                      {{ knowledgeBases.find((k) => k.id === src.kb_id)?.name || src.kb_id }}
                      <span v-if="src.mode === 'continuous'" class="pill pill--run"><i></i>持续导入</span>
                      <span v-else class="pill pill--mute"><i></i>一次性引用</span>
                    </div>
                    <div class="srow__meta">
                      {{ src.scope_type === 'wiki' ? 'Wiki 页面/目录' : src.scope_type === 'kb' ? '整个知识库' : src.scope_type }} ·
                      {{ src.scope_ids?.join(', ') || '全部文档' }} ·
                      {{ src.last_synced_at ? `上次同步 ${formatShortTime(src.last_synced_at)}` : '尚未同步' }}
                    </div>
                  </div>
                  <div class="srow__acts">
                    <button class="btn btn--sm" type="button" :disabled="syncingSourceId === src.id" @click="syncSource(src)">
                      {{ syncingSourceId === src.id ? '同步中…' : '同步' }}
                    </button>
                    <button class="btn btn--sm btn--danger" type="button" style="margin-left: 0" @click="removeSource(src)">移除</button>
                  </div>
                </div>

                <div class="add-box">
                  <div class="add-box__title"><span class="notes-k">Add</span>添加引用知识</div>
                  <div class="add-grid">
                    <label class="add-field">
                      <span>文档型知识库</span>
                      <select v-model="sourceForm.kbId" class="field">
                        <option value="">选择文档型知识库</option>
                        <option v-for="kb in documentKbs" :key="kb.id" :value="kb.id">{{ kb.name }}</option>
                      </select>
                    </label>
                    <label class="add-field">
                      <span>引用范围</span>
                      <select v-model="sourceForm.scopeType" class="field">
                        <option value="kb">整个知识库</option>
                        <option value="folder">文件夹路径</option>
                        <option value="knowledge">文档 ID</option>
                        <option value="wiki">Wiki 页面/目录</option>
                      </select>
                    </label>
                    <label class="add-field">
                      <span>引用方式</span>
                      <select v-model="sourceForm.mode" class="field">
                        <option value="once">一次性引用</option>
                        <option value="continuous">持续导入</option>
                      </select>
                    </label>
                    <label class="add-field">
                      <span>范围 ID（{{ sourceForm.scopeType === 'kb' ? '整库无需填写' : '必填，逗号分隔' }}）</span>
                      <input
                        v-model="sourceForm.scopeIds"
                        class="field"
                        :disabled="sourceForm.scopeType === 'kb'"
                        :placeholder="sourceForm.scopeType === 'wiki' ? 'Wiki 页面 slug 或目录，如 entity/产品A' : '如 docs/spec 或文档 ID，逗号分隔'"
                      />
                    </label>
                  </div>
                  <div class="add-foot">
                    <span class="composer__hint">选择「整个知识库」时无需填写范围 ID</span>
                    <button class="btn btn--moss" type="button" @click="addSource">＋ 添加引用</button>
                  </div>
                </div>
              </div>

              <aside class="stage-side">
                <div class="panel">
                  <div class="panel__eyebrow">Coverage</div>
                  <div class="panel__title">引用覆盖</div>
                  <div class="mini-list">
                    <div class="mini-row"><span>来源</span><b style="margin-left: auto; font-family: var(--mono)">{{ sources.length }} 个</b></div>
                    <div class="mini-row"><span>持续导入</span><b style="margin-left: auto; font-family: var(--mono)">{{ continuousCount }} 个</b></div>
                    <div class="mini-row"><span>一次性引用</span><b style="margin-left: auto; font-family: var(--mono)">{{ sources.length - continuousCount }} 个</b></div>
                  </div>
                </div>
                <div class="panel">
                  <div class="panel__eyebrow">Guide</div>
                  <div class="panel__title">本步骤要点</div>
                  <ul class="guide-list">
                    <li>编译时只读取<b>引用范围内</b>的文档。</li>
                    <li><b>持续导入</b>会在文档新增 / 更新后自动触发增量构建。</li>
                    <li>移除来源<b>不会删除</b>已发布资产。</li>
                  </ul>
                </div>
              </aside>
            </div>
            <div class="stage-foot">
              <span class="stage-foot__hint">Step 01 / 05 · 引用知识</span>
              <span class="spacer"></span>
              <button class="btn btn--pri" type="button" @click="setStage(1)">下一步：设定编译目标 →</button>
            </div>
          </section>

          <!-- ============ 步骤 02：编译目标 ============ -->
          <section v-show="currentStage === 1" class="stage-panel" :class="{ 'is-on': currentStage === 1 }">
            <div class="stage-grid">
              <div class="panel">
                <div class="panel__head">
                  <div>
                    <div class="panel__eyebrow">Step 02 · Composer</div>
                    <div class="panel__title">编译目标 <small>本体语义生成 Schema 提案；知识图谱直接构建</small></div>
                    <div class="panel__sub">本体语义需填写业务目标，AI 按 Schema 抽取对象与关系实例，人工审阅后发布；知识图谱直接从文档抽取实体与关系。</div>
                  </div>
                </div>
                <CompileComposer :disabled="runActive" :sources="sourceOptions" @submit="submitPlan" />

                <div v-if="activeRun" class="task" :class="{ 'is-on': true, 'is-done': !runActive }">
                  <div class="task__head">
                    <i></i><span>{{ runTitle(activeRun) }}</span>
                    <button v-if="runActive" class="btn btn--sm btn--ghost" type="button" @click="cancelRun(activeRun.id)">取消</button>
                  </div>
                  <div class="task__meta">
                    {{ activeRun.type }} · {{ activeRun.template || 'ontology' }} ·
                    {{ activeRun.error ? `失败：${activeRun.error}` : activeRun.status === 'succeeded' ? (activeRun.type === 'plan' ? '已生成 Schema 草稿资产 · 可在步骤 03 审阅' : '已生成知识图谱资产 · 可在步骤 04 图谱视图审阅') : `已更新于 ${formatShortTime(activeRun.updated_at)}` }}
                  </div>
                  <div v-if="activeRun.status === 'succeeded'" style="display: block; margin-top: 2px">
                    <button class="btn btn--sm btn--moss" type="button" @click="gotoAfterRun">
                      {{ activeRun.type === 'build' ? '进入步骤 04 图谱视图 →' : '打开草稿并进入步骤 03 →' }}
                    </button>
                  </div>
                </div>

                <div class="sub-block">
                  <div class="notes-k">Recent · 最近任务</div>
                  <div v-if="recentRuns.length === 0" class="empty-inline">暂无任务记录</div>
                  <div v-else class="mini-list">
                    <div v-for="run in recentRuns.slice(0, 5)" :key="run.id" class="mini-row">
                      <span :class="runPillClass(run.status)"><i></i>{{ runStatusText(run.status) }}</span>
                      <b>{{ run.type === 'plan' ? 'Schema 提案' : '知识图谱构建' }} · {{ run.prompt ? truncateText(run.prompt, 28) : run.template }}</b>
                      <span class="mini-meta">{{ formatShortTime(run.updated_at) }}</span>
                    </div>
                  </div>
                </div>
              </div>

              <aside class="stage-side">
                <div class="panel">
                  <div class="panel__eyebrow">Available Sources</div>
                  <div class="panel__title">可用引用来源 <small>{{ sources.length }}</small></div>
                  <div v-if="sources.length === 0" class="empty-inline">暂无引用知识，请先到步骤 01 添加</div>
                  <div v-else class="mini-list">
                    <div v-for="src in sources" :key="src.id" class="mini-row">
                      <b>{{ knowledgeBases.find((k) => k.id === src.kb_id)?.name || src.kb_id }}</b>
                      <span class="mini-meta">{{ src.scope_type }} · {{ src.mode === 'continuous' ? '持续' : '一次' }}</span>
                    </div>
                  </div>
                </div>
                <div class="panel">
                  <div class="panel__eyebrow">Note</div>
                  <div class="panel__title">两种编译目标</div>
                  <ul class="guide-list">
                    <li><b>本体语义</b>：生成 Schema 提案草稿（plan），不自动发布；完成后到步骤 03 审阅并发布。</li>
                    <li><b>知识图谱</b>：直接从文档抽取实体与关系构建图谱（build），不产出 Schema 草稿；完成后到步骤 04 图谱视图审阅。</li>
                    <li>本体语义必须填写<b>编译目标</b>；知识图谱的提示仅描述抽取关注点，可留空。</li>
                  </ul>
                </div>
              </aside>
            </div>
            <div class="stage-foot">
              <span class="stage-foot__hint">Step 02 / 05 · 编译目标</span>
              <span class="spacer"></span>
              <button class="btn" type="button" @click="setStage(0)">← 上一步</button>
              <button class="btn btn--pri" type="button" @click="setStage(2)">下一步：本体 Schema 审阅 →</button>
            </div>
          </section>

          <!-- ============ 步骤 03：本体 Schema 审阅 ============ -->
          <section v-show="currentStage === 2" class="stage-panel" :class="{ 'is-on': currentStage === 2 }">
            <div class="stage-grid">
              <SchemaEditor
                v-if="selectedSchemaAsset && schemaData"
                :schema="schemaData"
                :asset="selectedSchemaAsset"
                :readonly="shared"
                @save="saveSchemaDraft"
                @publish="publishSchema"
                @offline="offlineSchema"
                @export-yaml="exportYaml"
                @revisions="openCurrentSchemaRevisions"
              />
              <div v-else class="panel empty-panel" style="border-style: dashed; text-align: center; color: var(--muted); padding: 48px">
                暂无 Schema 资产，请在步骤 02 生成 Schema 提案，或从行业模板创建空间。
              </div>

              <aside class="stage-side">
                <div class="panel">
                  <div class="panel__eyebrow">Schema Assets</div>
                  <div class="panel__title">选择 Schema 资产</div>
                  <div v-if="schemaAssets.length === 0" class="empty-inline">暂无 Schema 资产</div>
                  <div v-else class="pick-list">
                    <button
                      v-for="asset in schemaAssets"
                      :key="asset.id"
                      class="pick"
                      :class="{ 'is-on': asset.id === schemaAssetId }"
                      type="button"
                      @click="selectSchemaAsset(asset)"
                    >
                      <span class="pick__main">
                        <span class="pick__name">{{ asset.name }}</span>
                        <span class="pick__meta">{{ assetMetaLine(asset, asset.id === schemaAssetId ? schemaData : null) }}</span>
                      </span>
                      <span :class="assetStatusPill(asset.status)"><i></i>{{ assetStatusLabel(asset.status) }}</span>
                    </button>
                  </div>
                </div>
                <div class="panel">
                  <div class="panel__eyebrow">Editing Rules</div>
                  <div class="panel__title">审阅与编辑要点</div>
                  <ul class="rule-list">
                    <li>对象 <b>name 不能为空或重复</b>；展示名用于页面展示。</li>
                    <li>删除对象会<b>同时移除</b>引用它的关系。</li>
                    <li>关系 <b>from / to 必须引用已存在的对象</b>。</li>
                    <li>保存仅更新草稿；<b>发布并构建</b>才触发实例构建。</li>
                    <li>已发布版本只读，再次编辑需先下线。</li>
                  </ul>
                </div>
              </aside>
            </div>
            <div class="stage-foot">
              <span class="stage-foot__hint">Step 03 / 05 · 本体 Schema 审阅</span>
              <span class="spacer"></span>
              <button class="btn" type="button" @click="setStage(1)">← 上一步</button>
              <button class="btn btn--pri" type="button" @click="setStage(3)">下一步：审阅并发布实例 →</button>
            </div>
          </section>

          <!-- ============ 步骤 04：审阅并发布实例 ============ -->
          <section v-show="currentStage === 3" class="stage-panel" :class="{ 'is-on': currentStage === 3 }">
            <div class="stage-grid">
              <InstanceReviewWorkbench
                v-if="selectedReviewAsset"
                ref="workbenchRef"
                :key="selectedReviewAsset.id"
                :asset="selectedReviewAsset"
                :schema="reviewSchema"
                :readonly="shared"
                :auto-approve-enabled="Boolean(space?.auto_approve_enabled)"
                :auto-approve-threshold="space?.auto_approve_threshold"
                @publish="publishInstances"
                @changed="loadAssets"
              />
              <div v-else class="panel empty-panel" style="border-style: dashed; text-align: center; color: var(--muted); padding: 48px">
                暂无实例资产，请先在步骤 03 发布 Schema 自动生成实例资产，或在步骤 02 构建知识图谱。
              </div>

              <aside class="stage-side">
                <div class="panel">
                  <div class="panel__eyebrow">Instance Assets</div>
                  <div class="panel__title">选择实例资产</div>
                  <div v-if="instanceAssets.length === 0" class="empty-inline">暂无实例资产</div>
                  <div v-else class="pick-list">
                    <button
                      v-for="asset in instanceAssets"
                      :key="asset.id"
                      class="pick"
                      :class="{ 'is-on': asset.id === reviewAssetId }"
                      type="button"
                      @click="selectReviewAsset(asset)"
                    >
                      <span class="pick__main">
                        <span class="pick__name">{{ asset.name }}</span>
                        <span class="pick__meta">{{ assetKindLabel(asset.kind) }} · {{ assetMetaLine(asset) }}</span>
                      </span>
                      <span :class="assetStatusPill(asset.status)"><i></i>{{ assetStatusLabel(asset.status) }}</span>
                    </button>
                  </div>
                </div>
                <div class="panel">
                  <div class="panel__eyebrow">Review Rules</div>
                  <div class="panel__title">审阅规则</div>
                  <ul class="rule-list">
                    <li>仅「已通过」实例进入<b>发布快照</b>。</li>
                    <li>属性修改需<b>先保存草稿</b>再通过。</li>
                    <li>已驳回实例不进入发布版本，可重新抽取。</li>
                    <li>当前<b>{{ space?.auto_approve_enabled ? '已开启' : '未开启' }}</b>高置信度自动通过{{ space?.auto_approve_enabled ? `（阈值 ${space?.auto_approve_threshold}）` : '' }}。</li>
                  </ul>
                </div>
              </aside>
            </div>
            <div class="stage-foot">
              <span class="stage-foot__hint">Step 04 / 05 · 审阅并发布实例</span>
              <span class="spacer"></span>
              <button class="btn" type="button" @click="setStage(2)">← 上一步</button>
              <button class="btn btn--pri" type="button" @click="setStage(4)">下一步：导出与消费 →</button>
            </div>
          </section>

          <!-- ============ 步骤 05：导出与消费 ============ -->
          <section v-show="currentStage === 4" class="stage-panel" :class="{ 'is-on': currentStage === 4 }">
            <div class="stage-grid">
              <div class="panel">
                <div class="panel__head">
                  <div>
                    <div class="panel__eyebrow">Step 05 · Publish &amp; Consume</div>
                    <div class="panel__title">已发布资产 <small>{{ publishedAssets.length }} 份 · 可导出 / 同步 / 生成 Skill</small></div>
                    <div class="panel__sub">发布版本不可变；导出文件、Neo4j 同步与 Skill 指令包均基于已发布快照生成。</div>
                  </div>
                  <div class="panel__acts">
                    <button class="btn btn--sm btn--ghost" type="button" @click="metricsVisible = true">编译效果 →</button>
                  </div>
                </div>

                <div v-if="publishedAssets.length === 0" class="empty-inline">暂无已发布资产，完成实例审阅并发布后可在此导出与消费。</div>
                <div v-for="asset in publishedAssets" :key="asset.id" class="pub-row">
                  <div class="pub-row__main">
                    <div class="pub-row__name">
                      {{ asset.name }}
                      <span class="pill pill--run"><i></i>已发布</span>
                    </div>
                    <div class="pub-row__meta">
                      {{ assetKindLabel(asset.kind) }} · {{ assetMetaLine(asset, asset.id === schemaAssetId ? schemaData : null) }} ·
                      发布于 {{ formatShortTime(asset.published_at) }}
                    </div>
                    <div class="fmt-row">
                      <span class="fmt-label">导出</span>
                      <template v-if="asset.kind === 'ontology'">
                        <button class="fmt" type="button" @click="exportAsset(asset, 'zip')">ZIP</button>
                        <button class="fmt" type="button" @click="exportAsset(asset, 'json')">JSON</button>
                        <button class="fmt" type="button" @click="exportAsset(asset, 'yaml')">YAML</button>
                      </template>
                      <template v-else-if="asset.kind === 'knowledge_graph'">
                        <button class="fmt" type="button" @click="exportAsset(asset, 'ttl')">TTL</button>
                        <button class="fmt" type="button" @click="exportAsset(asset, 'json')">JSON</button>
                        <span class="fmt-label" style="margin-left: 6px">同步</span>
                        <button class="fmt" type="button" @click="syncNeo4j(asset)">Neo4j</button>
                      </template>
                      <template v-else>
                        <button class="fmt" type="button" @click="exportAsset(asset, 'yaml')">YAML</button>
                        <button class="fmt" type="button" @click="exportAsset(asset, 'json')">JSON</button>
                      </template>
                    </div>
                  </div>
                  <div class="pub-row__acts">
                    <button v-if="asset.kind !== 'ontology_schema'" class="btn btn--sm" type="button" @click="openQuality(asset)">质量报告</button>
                    <button class="btn btn--sm" type="button" @click="openRevisions(asset)">版本历史</button>
                  </div>
                </div>
              </div>

              <aside class="stage-side">
                <div class="panel" id="skillPanel">
                  <CompileSkillPanel :space-id="spaceId" :assets="assets" :readonly="shared" />
                </div>
                <div class="panel">
                  <div class="panel__eyebrow">Consume</div>
                  <div class="panel__title">下游消费</div>
                  <ul class="guide-list">
                    <li>在 <b>SOP 工作台 · 引用编译知识</b> 中选择本空间已发布资产。</li>
                    <li>通过 <b>REST / MCP</b> 接口在应用中按本体口径查询。</li>
                    <li>导出文件可离线导入其他环境。</li>
                  </ul>
                  <div style="margin-top: 9px">
                    <button class="btn btn--sm btn--moss" type="button" @click="refVisible = true">引用编译知识 →</button>
                  </div>
                </div>
              </aside>
            </div>
            <div class="stage-foot">
              <span class="stage-foot__hint">Step 05 / 05 · 导出与消费</span>
              <span class="spacer"></span>
              <button class="btn" type="button" @click="setStage(3)">← 上一步</button>
              <button class="btn btn--moss" type="button" @click="router.push('/platform/compile')">完成并返回编译空间</button>
            </div>
          </section>
        </div>
      </div>
    </main>

    <!-- 右侧抽屉 -->
    <CompileMetricsDrawer
      :visible="metricsVisible"
      :space-id="spaceId"
      :space-name="space?.name"
      @close="metricsVisible = false"
    />
    <CompileQualityReportDrawer
      :visible="qualityVisible"
      :asset-id="qualityAssetId"
      :asset-name="qualityAssetName"
      @close="qualityVisible = false"
      @locate="onQualityLocate"
    />
    <AssetRevisionDrawer
      :visible="revisionsVisible"
      :asset-id="revisionsAssetId"
      :asset-name="revisionsAssetName"
      @close="revisionsVisible = false"
      @reverted="onAssetReverted"
    />
    <CompileShareDrawer
      :visible="shareVisible"
      :space-id="spaceId"
      :space-name="space?.name"
      @close="shareVisible = false"
    />
    <CompileRefDrawer :visible="refVisible" @close="refVisible = false" />
  </div>
</template>
