<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  addCompileSource,
  cancelCompileRun,
  createCompileRun,
  deleteCompileAsset,
  downloadCompileExport,
  getCompileAsset,
  getCompileRun,
  getCompileSpace,
  listCompileAssets,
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
  CompileRun,
  CompileSchema,
  CompileSource,
  CompileSpace,
} from '@/api/compile/types'
import { listKnowledgeBases } from '@/api/knowledge-base'
import CompileComposer from './components/CompileComposer.vue'
import CompileTaskCard from './components/CompileTaskCard.vue'
import SchemaEditor from './components/SchemaEditor.vue'
import InstanceReviewTable from './components/InstanceReviewTable.vue'
import AssetList from './components/AssetList.vue'
import AssetRevisionDrawer from './components/AssetRevisionDrawer.vue'
import CompileSkillPanel from './components/CompileSkillPanel.vue'
import CompileGraphView from './components/CompileGraphView.vue'
import CompileQualityReportDrawer from './components/CompileQualityReportDrawer.vue'
import CompileShareDrawer from './components/CompileShareDrawer.vue'
import CompileMetricsDrawer from './components/CompileMetricsDrawer.vue'

const route = useRoute()
const router = useRouter()
const spaceId = computed(() => String(route.params.spaceId || ''))

const space = ref<CompileSpace | null>(null)
const sources = ref<CompileSource[]>([])
const assets = ref<CompileAsset[]>([])
const knowledgeBases = ref<any[]>([])
const activeRun = ref<CompileRun | null>(null)
const selectedAsset = ref<CompileAsset | null>(null)
const selectedDetail = ref<CompileAssetDetail | null>(null)
const reviewAssetId = ref('')
// 实例资产中间区视图：实例审阅 / 图谱探索（P1-C）
const middleMode = ref<'review' | 'graph'>('review')
const reviewLocate = ref<{ entityType?: string; query?: string; token?: number } | null>(null)
const revisionsVisible = ref(false)
const revisionsAssetId = ref('')
// 质量报告抽屉（P2-A）
const qualityVisible = ref(false)
const qualityAssetId = ref('')
const qualityAssetName = ref('')
// 组织共享抽屉（P2-B）；共享接收方空间为只读
const shareVisible = ref(false)
// 编译效果指标抽屉（P4-C）
const metricsVisible = ref(false)
const isSharedSpace = computed(() => Boolean(space.value?.shared))
const canShareSpace = computed(
  () => !isSharedSpace.value && Boolean(space.value?.id) && space.value?.visibility !== 'private',
)
let pollTimer: number | null = null

const sourceForm = ref({
  kbId: '',
  scopeType: 'kb' as 'kb' | 'folder' | 'knowledge' | 'wiki',
  scopeIds: '',
  mode: 'once' as 'once' | 'continuous',
})

const documentKbs = computed(() =>
  knowledgeBases.value.filter((kb) => (kb.type || 'document') === 'document'),
)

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
  router.push({
    path: `/platform/knowledge-bases/${wikiEntryKB.value.id}`,
    query: { tab: 'wiki' },
  })
}

const selectedSchema = computed<CompileSchema | null>(() => {
  if (!selectedDetail.value?.schema) return null
  return selectedDetail.value.schema
})
const schemaReadonly = computed(
  () => selectedAsset.value?.status === 'published' || isSharedSpace.value,
)

const loadSpace = async () => {
  space.value = await getCompileSpace(spaceId.value)
}
const loadSources = async () => {
  const resp = await listCompileSources(spaceId.value)
  sources.value = resp.sources || []
}
const loadAssets = async () => {
  const resp = await listCompileAssets(spaceId.value)
  assets.value = resp.assets || []
  if (selectedAsset.value) {
    const fresh = assets.value.find((a) => a.id === selectedAsset.value?.id)
    if (fresh) selectedAsset.value = fresh
  }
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

const stopPolling = () => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

const pollRun = (runId: string) => {
  stopPolling()
  pollTimer = window.setInterval(async () => {
    try {
      const run = await getCompileRun(runId)
      activeRun.value = run
      if (['succeeded', 'failed', 'cancelled'].includes(run.status)) {
        stopPolling()
        await loadAssets()
        if (run.status === 'succeeded') {
          MessagePlugin.success(run.type === 'plan' ? 'Schema 提案已生成，可在右侧资产中打开审阅' : '实例构建已完成')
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
}) => {
  try {
    if (payload.template === 'graph') {
      const run = await createCompileRun(spaceId.value, {
        type: 'build',
        template: 'graph',
        prompt: payload.prompt,
      })
      activeRun.value = run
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
    })
    activeRun.value = run
    MessagePlugin.success('已创建 Schema 提案任务')
    pollRun(run.id)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '创建任务失败')
  }
}

const locateInstance = (payload: { entityType: string; query: string }) => {
  middleMode.value = 'review'
  reviewLocate.value = { ...payload, token: Date.now() }
}

const cancelRun = async (runId: string) => {
  try {
    await cancelCompileRun(runId)
    stopPolling()
    const run = await getCompileRun(runId)
    activeRun.value = run
    MessagePlugin.success('任务已取消')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '取消失败')
  }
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

const syncingSourceId = ref('')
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
      if (resp.run) pollRun(resp.run.id)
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
  } catch (e: any) {
    MessagePlugin.error(e?.message || '移除失败')
  }
}

const openAsset = async (asset: CompileAsset) => {
  try {
    const detail = await getCompileAsset(asset.id)
    selectedAsset.value = detail.asset
    selectedDetail.value = detail
    if (detail.asset.kind === 'ontology' || detail.asset.kind === 'knowledge_graph') {
      reviewAssetId.value = detail.asset.id
      middleMode.value = detail.asset.kind === 'knowledge_graph' ? 'graph' : 'review'
      reviewLocate.value = null
    } else {
      reviewAssetId.value = ''
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '打开资产失败')
  }
}

const publishAsset = async (asset: CompileAsset) => {
  try {
    if (asset.kind === 'ontology_schema') {
      if (!window.confirm('发布 Schema 后将自动创建/更新实例资产并触发构建，确认发布？')) return
      await publishCompileAsset(asset.id, { change_summary: '发布 Schema' })
      MessagePlugin.success('Schema 已发布，已触发实例构建')
    } else {
      if (!window.confirm('确认将已通过审阅的实例发布为不可变版本？')) return
      await publishCompileAsset(asset.id, { change_summary: '发布实例' })
      MessagePlugin.success('实例资产已发布')
    }
    await loadAssets()
    if (selectedAsset.value?.id === asset.id) await openAsset(asset)
    window.setTimeout(loadAssets, 2500)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '发布失败')
  }
}

const offlineAsset = async (asset: CompileAsset) => {
  try {
    await offlineCompileAsset(asset.id)
    MessagePlugin.success('已下线')
    await loadAssets()
    if (selectedAsset.value?.id === asset.id) await openAsset(asset)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '下线失败')
  }
}

const exportAsset = async (asset: CompileAsset, format: 'zip' | 'json' | 'yaml' | 'ttl') => {
  try {
    await downloadCompileExport(asset.id, format)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '导出失败')
  }
}

// 高置信度自动通过开关：默认关闭，开启后仅达到阈值且无质量提示 / 冲突的实例自动通过
const savingAutoApprove = ref(false)
const onAutoApproveChange = async (event: Event) => {
  const enabled = (event.target as HTMLInputElement).checked
  savingAutoApprove.value = true
  try {
    space.value = await updateCompileSpace(spaceId.value, { auto_approve_enabled: enabled })
    MessagePlugin.success(enabled ? '已开启高置信度自动通过' : '已关闭高置信度自动通过')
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
    MessagePlugin.success('自动通过阈值已更新')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '更新失败')
    await loadSpace()
  }
}

const removeAsset = async (asset: CompileAsset) => {
  if (!window.confirm(`确认删除资产「${asset.name}」？`)) return
  try {
    await deleteCompileAsset(asset.id)
    if (selectedAsset.value?.id === asset.id) {
      selectedAsset.value = null
      selectedDetail.value = null
    }
    if (reviewAssetId.value === asset.id) reviewAssetId.value = ''
    await loadAssets()
    MessagePlugin.success('已删除')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '删除失败')
  }
}

const openRevisions = (asset: CompileAsset) => {
  revisionsAssetId.value = asset.id
  revisionsVisible.value = true
}

const openQuality = (asset: CompileAsset) => {
  qualityAssetId.value = asset.id
  qualityAssetName.value = asset.name
  qualityVisible.value = true
}

// 可选把已发布编译图谱同步到 Neo4j（P2-C；未启用时后端返回明确提示）
const syncNeo4j = async (asset: CompileAsset) => {
  try {
    const resp = await syncCompileAssetNeo4j(asset.id)
    MessagePlugin.success(`已同步到 Neo4j：${resp.nodes} 个节点 / ${resp.relations} 条关系，GraphRAG 可按源知识库检索`)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '同步 Neo4j 失败')
  }
}

const saveSchemaDraft = async (schema: CompileSchema) => {
  if (!selectedAsset.value) return
  try {
    const updated = await updateCompileAssetDraft(selectedAsset.value.id, schema)
    selectedAsset.value = updated
    MessagePlugin.success('Schema 草稿已保存')
    await loadAssets()
    const detail = await getCompileAsset(updated.id)
    selectedDetail.value = detail
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存失败')
  }
}

const publishSchema = async (schema: CompileSchema) => {
  if (!selectedAsset.value) return
  try {
    await updateCompileAssetDraft(selectedAsset.value.id, schema)
    if (!window.confirm('发布 Schema 后将自动创建/更新实例资产并触发构建，确认发布？')) return
    await publishCompileAsset(selectedAsset.value.id, { change_summary: '发布 Schema' })
    MessagePlugin.success('Schema 已发布，已触发实例构建')
    await loadAssets()
    const detail = await getCompileAsset(selectedAsset.value.id)
    selectedDetail.value = detail
    selectedAsset.value = detail.asset
    window.setTimeout(loadAssets, 2500)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '发布失败')
  }
}

const publishInstances = async () => {
  if (!reviewAssetId.value) return
  const asset = assets.value.find((a) => a.id === reviewAssetId.value)
  if (!asset) return
  await publishAsset(asset)
}

onMounted(async () => {
  try {
    await Promise.all([loadSpace(), loadSources(), loadAssets(), loadKnowledgeBases()])
    // 从行业模板一键创建后带 asset 参数进入，直接打开生成的初始 Schema
    const targetAssetId = String(route.query.asset || '')
    if (targetAssetId) {
      const matched = assets.value.find((a) => a.id === targetAssetId)
      if (matched) await openAsset(matched)
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载编译空间失败')
  }
})
onUnmounted(stopPolling)
</script>

<template>
  <div class="compile-space-page">
    <div class="page-top">
      <div class="top-left">
        <button class="btn" @click="router.push('/platform/compile')">← 返回列表</button>
        <div>
          <div class="space-title">{{ space?.name || '编译空间' }}</div>
          <div class="space-sub">{{ space?.description || '按业务域编译本体知识资产' }}</div>
        </div>
      </div>
      <div class="top-right">
        <template v-if="!isSharedSpace">
          <label class="auto-approve">
            <input
              type="checkbox"
              :checked="space?.auto_approve_enabled"
              :disabled="savingAutoApprove"
              @change="onAutoApproveChange"
            />
            高置信度自动通过
          </label>
          <input
            v-if="space?.auto_approve_enabled"
            class="threshold-input"
            type="number"
            min="0.01"
            max="1"
            step="0.01"
            :value="space?.auto_approve_threshold"
            title="自动通过置信度阈值 (0, 1]"
            @change="onThresholdChange"
          />
        </template>
        <button v-if="!isSharedSpace && wikiEntryKB" class="btn" @click="openWiki">打开 Wiki</button>
        <button class="btn" @click="metricsVisible = true">编译效果</button>
        <button v-if="canShareSpace" class="btn" @click="shareVisible = true">组织共享</button>
        <span v-if="isSharedSpace" class="badge shared">
          组织共享 · {{ space?.organization_name || '只读' }} · 只读
        </span>
        <span v-else class="badge">{{ space?.visibility === 'private' ? '私有空间' : '工作空间' }}</span>
      </div>
    </div>

    <div class="columns">
      <section class="col left">
        <template v-if="!isSharedSpace">
          <div class="panel">
            <CompileComposer :disabled="activeRun?.status === 'running' || activeRun?.status === 'queued'" @submit="submitPlan" />
          </div>
          <div v-if="activeRun" class="panel">
            <CompileTaskCard :run="activeRun" @cancel="cancelRun" />
          </div>
          <details class="panel hint">
            <summary class="hint-title">使用流程</summary>
            <ol>
              <li>在右侧添加文档型知识库引用（文档 / 文件夹 / 文档 ID）。</li>
              <li>输入业务目标，生成 Schema 提案。</li>
              <li>打开 Schema 资产编辑并发布，自动触发实例构建。</li>
              <li>在实例审阅中编辑草稿、通过或驳回，再发布实例。</li>
              <li>发布后可导出 ZIP / JSON / YAML / TTL，或生成轻量 Skill 指令包。</li>
            </ol>
          </details>
        </template>
        <div v-else class="panel hint">
          <div class="hint-title">组织共享空间（只读）</div>
          <ol>
            <li>本空间由其他工作区共享至组织「{{ space?.organization_name || '-' }}」。</li>
            <li>仅展示已发布的编译资产，可查看实例、图谱、质量报告与导出。</li>
            <li>草稿与未发布内容不可见，且不可新增、编辑或发布。</li>
          </ol>
        </div>
      </section>

      <section class="col middle">
        <div v-if="selectedAsset && selectedAsset.kind === 'ontology_schema' && selectedSchema" class="panel">
          <div class="panel-head">
            <div>
              <div class="panel-title">{{ selectedAsset.name }}</div>
              <div class="panel-sub">状态：{{ selectedAsset.status }} · 版本 v{{ selectedAsset.current_version }}</div>
            </div>
            <div class="panel-actions">
              <button
                v-if="!isSharedSpace && selectedAsset.status === 'published'"
                class="btn"
                @click="offlineAsset(selectedAsset)"
              >
                下线后编辑
              </button>
            </div>
          </div>
          <SchemaEditor
            :schema="selectedSchema"
            :readonly="schemaReadonly"
            @save="saveSchemaDraft"
            @publish="publishSchema"
            @export-yaml="selectedAsset && exportAsset(selectedAsset, 'yaml')"
          />
        </div>
        <div v-else-if="reviewAssetId" class="panel">
          <div class="panel-head">
            <div>
              <div class="panel-title">{{ middleMode === 'graph' ? '图谱探索' : '实例审阅' }}</div>
              <div class="panel-sub">
                {{
                  middleMode === 'graph'
                    ? '展示节点、关系与属性，点击节点可定位到实例列表'
                    : '仅已通过实例会进入发布快照；属性编辑需先保存草稿'
                }}
              </div>
            </div>
            <div class="panel-actions">
              <button
                class="btn"
                :class="{ primary: middleMode === 'review' }"
                @click="middleMode = 'review'"
              >
                实例审阅
              </button>
              <button
                class="btn"
                :class="{ primary: middleMode === 'graph' }"
                @click="middleMode = 'graph'"
              >
                图谱视图
              </button>
            </div>
          </div>
          <InstanceReviewTable
            v-if="middleMode === 'review'"
            :asset-id="reviewAssetId"
            :readonly="isSharedSpace"
            :locate="reviewLocate"
            @publish="publishInstances"
          />
          <CompileGraphView v-else :asset-id="reviewAssetId" @locate="locateInstance" />
        </div>
        <div v-else class="panel empty-panel">
          从右侧资产列表打开一个 Schema 草稿或本体实例资产开始审阅。
        </div>
      </section>

      <section class="col right">
        <div class="panel">
          <div class="panel-title">引用知识</div>
          <details v-if="!isSharedSpace" class="source-add" :open="sources.length === 0">
            <summary>添加引用知识</summary>
            <div class="source-form">
              <select v-model="sourceForm.kbId" class="input select full">
                <option value="">选择文档型知识库</option>
                <option v-for="kb in documentKbs" :key="kb.id" :value="kb.id">{{ kb.name }}</option>
              </select>
              <div class="source-row">
                <select v-model="sourceForm.scopeType" class="input select">
                  <option value="kb">整个知识库</option>
                  <option value="folder">文件夹路径</option>
                  <option value="knowledge">文档 ID</option>
                  <option value="wiki">Wiki 页面/目录</option>
                </select>
                <select v-model="sourceForm.mode" class="input select">
                  <option value="once">一次性引用</option>
                  <option value="continuous">持续导入（自动增量）</option>
                </select>
                <input
                  v-if="sourceForm.scopeType !== 'kb'"
                  v-model="sourceForm.scopeIds"
                  class="input"
                  :placeholder="
                    sourceForm.scopeType === 'folder'
                      ? '如 docs/spec，逗号分隔'
                      : sourceForm.scopeType === 'wiki'
                        ? 'Wiki 页面 slug 或目录，如 entity/产品A、concept'
                        : '文档 ID，逗号分隔'
                  "
                />
              </div>
              <button class="btn primary" @click="addSource">添加引用</button>
            </div>
          </details>
          <div v-if="sources.length === 0" class="empty-inline">暂无引用知识</div>
          <div v-for="src in sources" :key="src.id" class="source-item">
            <div class="source-info">
              <div class="source-kb">{{ knowledgeBases.find((k) => k.id === src.kb_id)?.name || src.kb_id }}</div>
              <div class="source-meta">
                {{ src.scope_type === 'wiki' ? 'Wiki 页面/目录' : src.scope_type }} ·
                {{ src.scope_ids?.join(', ') || '全部文档' }} ·
                {{ src.mode === 'continuous' ? '持续导入' : '一次性' }}
                <template v-if="src.last_synced_at">
                  · 上次同步 {{ new Date(src.last_synced_at).toLocaleString() }}
                </template>
              </div>
            </div>
            <div v-if="!isSharedSpace" class="source-actions">
              <button class="btn small" :disabled="syncingSourceId === src.id" @click="syncSource(src)">
                同步
              </button>
              <button class="btn small danger" @click="removeSource(src)">移除</button>
            </div>
          </div>
        </div>

        <div class="panel">
          <div class="panel-head">
            <div class="panel-title">编译资产</div>
            <button class="btn small" @click="loadAssets">刷新</button>
          </div>
          <AssetList
            :assets="assets"
            :active-asset-id="selectedAsset?.id"
            :readonly="isSharedSpace"
            @open="openAsset"
            @publish="publishAsset"
            @offline="offlineAsset"
            @export="exportAsset"
            @revisions="openRevisions"
            @quality="openQuality"
            @sync-neo4j="syncNeo4j"
            @remove="removeAsset"
          />
        </div>

        <div v-if="!isSharedSpace" class="panel">
          <CompileSkillPanel :space-id="spaceId" :assets="assets" />
        </div>
      </section>
    </div>

    <AssetRevisionDrawer
      :visible="revisionsVisible"
      :asset-id="revisionsAssetId"
      @close="revisionsVisible = false"
      @reverted="loadAssets"
    />

    <CompileQualityReportDrawer
      :visible="qualityVisible"
      :asset-id="qualityAssetId"
      :asset-name="qualityAssetName"
      @close="qualityVisible = false"
    />

    <CompileShareDrawer
      :visible="shareVisible"
      :space-id="spaceId"
      :space-name="space?.name"
      @close="shareVisible = false"
    />

    <CompileMetricsDrawer
      :visible="metricsVisible"
      :space-id="spaceId"
      :space-name="space?.name"
      @close="metricsVisible = false"
    />
  </div>
</template>

<style scoped>
.compile-space-page {
  padding: 18px 24px;
  color: #1f2937;
  height: 100%;
  min-height: 0;
  overflow-y: auto;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.page-top {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  flex-wrap: wrap;
}
.top-left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.top-right {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  flex-wrap: wrap;
  margin-left: auto;
}
.auto-approve {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: #4b5563;
  cursor: pointer;
}
.threshold-input {
  width: 68px;
  height: 26px;
  padding: 0 6px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  font-size: 12px;
}
.space-title {
  font-size: 18px;
  font-weight: 600;
}
.space-sub {
  font-size: 12px;
  color: #6b7280;
  overflow-wrap: anywhere;
}
.badge {
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 11px;
  background: #eff6ff;
  color: #2563eb;
}
.badge.shared {
  background: #ecfdf5;
  color: #047857;
}
.columns {
  display: grid;
  grid-template-columns: minmax(250px, 300px) minmax(0, 1fr) minmax(270px, 320px);
  gap: 14px;
  align-items: start;
}
@media (max-width: 1500px) {
  .columns {
    grid-template-columns: minmax(240px, 270px) minmax(0, 1fr) minmax(250px, 290px);
  }
}
@media (max-width: 1280px) {
  .columns {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 768px) {
  .compile-space-page {
    padding: 14px;
  }
}
.col {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}
.panel {
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  padding: 12px;
  background: #fff;
}
.panel-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 8px;
  margin-bottom: 10px;
}
.panel-title {
  font-weight: 600;
  font-size: 14px;
}
.panel-sub {
  margin-top: 3px;
  font-size: 11px;
  color: #6b7280;
}
.panel-actions {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.hint {
  background: #fafafa;
}
.hint-title {
  font-weight: 600;
  font-size: 12px;
  cursor: pointer;
  list-style: none;
}
.hint-title::-webkit-details-marker {
  display: none;
}
.hint-title::after {
  content: '展开';
  float: right;
  font-weight: 400;
  color: #9ca3af;
}
.hint[open] .hint-title {
  margin-bottom: 6px;
}
.hint[open] .hint-title::after {
  content: '收起';
}
.hint ol {
  margin: 0;
  padding-left: 18px;
  color: #6b7280;
  font-size: 12px;
  line-height: 1.7;
}
.source-add {
  margin-bottom: 10px;
}
.source-add summary {
  cursor: pointer;
  font-size: 12px;
  color: #2563eb;
  margin-bottom: 6px;
}
.empty-panel {
  padding: 48px;
  text-align: center;
  color: #9ca3af;
  font-size: 13px;
  border-style: dashed;
}
.source-form {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-bottom: 10px;
}
.source-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.source-row .input {
  flex: 1 1 110px;
}
.source-row .input.select {
  flex: 1 1 110px;
  min-width: 0;
}
.input {
  height: 30px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  font-size: 12px;
  outline: none;
  min-width: 0;
  flex: 1;
}
.input.select {
  flex: 0 0 auto;
  min-width: 110px;
}
.input.select.full {
  width: 100%;
  flex: 1;
}
.source-item {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 8px;
  padding: 8px;
  border: 1px solid #f3f4f6;
  border-radius: 8px;
  margin-bottom: 6px;
}
.source-info {
  min-width: 0;
}
.source-actions {
  display: flex;
  gap: 4px;
  flex-shrink: 0;
}
.source-kb {
  font-size: 12px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.source-meta {
  font-size: 11px;
  color: #9ca3af;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.btn {
  height: 30px;
  padding: 0 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  cursor: pointer;
  font-size: 12px;
  white-space: nowrap;
}
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn.small {
  height: 26px;
  padding: 0 8px;
  font-size: 11px;
}
.btn.danger {
  color: #dc2626;
  border-color: #fecaca;
}
.empty-inline {
  padding: 8px;
  text-align: center;
  color: #9ca3af;
  font-size: 12px;
}
</style>
