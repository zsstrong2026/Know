<template>
  <div class="sop-run-detail">
    <!-- 身份卡：左标题/编号/日期，右动作 + 5 项只读统计 -->
    <section class="sop-head sop-rise">
      <div class="sop-head__body">
        <div class="sop-head__main">
          <div class="sop-head__top">
            <button type="button" class="sop-back" @click="backToList">← {{ $t('sop.runDetailPage.back') }}</button>
            <span v-if="runDetail" class="sop-msep" />
            <span v-if="runDetail" class="sop-head__date">{{ startedAtText }}</span>
          </div>

          <div class="sop-head__title">
            <h1>{{ itemTitle }}</h1>
            <span v-if="runDetail" class="sop-pill" :class="runPillClass"><s />{{ runStatusLabel(runDetail.run.status) }}</span>
            <span v-if="gateNode" class="sop-pill is-gate"><s />{{ nodeStatusLabel(gateNode.status) }}</span>
          </div>

          <div v-if="runDetail" class="sop-head__meta">
            <span class="sop-mk">{{ shortId(runDetail.run.id) }}</span>
            <template v-if="templateLabel">
              <span class="sop-msep" />
              <span>{{ $t('sop.runs.colTemplate') }} <b>{{ templateLabel }}</b></span>
            </template>
            <span class="sop-msep" />
            <span>{{ triggerSourceLabel(runDetail.run.trigger_kind) }}</span>
            <span class="sop-msep" />
            <span>{{ $t('sop.runDetailPage.duration') }} <b>{{ durationText }}</b></span>
          </div>
        </div>

        <div class="sop-head__side">
          <div class="sop-head__act">
            <t-button v-if="canPause" size="small" variant="outline" :loading="busy" @click="doPause">
              {{ $t('sop.runDetailPage.pause') }}
            </t-button>
            <t-button v-if="canResume" size="small" variant="outline" :loading="busy" @click="doResume">
              {{ $t('sop.runDetailPage.resume') }}
            </t-button>
            <t-button v-if="canCancel" size="small" variant="outline" theme="danger" :loading="busy" @click="doCancel">
              {{ $t('sop.runDetailPage.cancel') }}
            </t-button>
            <t-button v-if="canRetry" size="small" theme="primary" :loading="busy" @click="doRetry">
              {{ $t('sop.runsList.retry') }}
            </t-button>
          </div>

          <div v-if="runDetail" class="sop-stats">
            <div class="sop-stat is-key">
              <span class="sop-stat__k"><i />{{ $t('sop.runDetailPage.duration') }}</span>
              <span class="sop-stat__v">{{ durationText }}</span>
            </div>
            <div class="sop-stat is-ok">
              <span class="sop-stat__k"><i />{{ $t('sop.runDetailPage.tabEvents') }}</span>
              <span class="sop-stat__v">{{ eventCount }}</span>
            </div>
            <div class="sop-stat">
              <span class="sop-stat__k"><i />{{ $t('sop.runDetailPage.usage') }}</span>
              <span class="sop-stat__v">{{ tokenTotalText }}</span>
            </div>
            <div class="sop-stat" :class="{ 'is-warn': retryCount > 0 }">
              <span class="sop-stat__k"><i />{{ $t('sop.runsList.retry') }}</span>
              <span class="sop-stat__v">{{ retryCount }}</span>
            </div>
            <div class="sop-stat is-ok">
              <span class="sop-stat__k"><i />{{ $t('sop.runDetailPage.tabArtifacts') }}</span>
              <span class="sop-stat__v">{{ artifactCount }}</span>
            </div>
          </div>
        </div>
      </div>
    </section>

    <div v-if="!runDetail" class="sop-empty">{{ $t('sop.runDetailPage.notFound') }}</div>

    <template v-else>
      <div class="sop-run-body">
        <div class="sop-run-work">
          <div class="sop-col">
            <!-- 流程进度：与模板设计器同一套画布（节点卡 + 连线），点击节点联动右栏任务书 -->
            <section
              class="sop-card sop-canvas sop-rise"
              :style="pipeCollapsed ? undefined : { height: canvasHeight }"
            >
              <header class="sop-card__head">
                <div class="sop-card__title">
                  <b>{{ $t('sop.runDetailPage.flowProgress') }}</b>
                  <span class="sop-hint">{{ $t('sop.runDetailPage.flowHint') }}</span>
                </div>
                <div class="sop-prog">
                  <div class="sop-prog__bar"><i :style="{ width: progressPercent }" /></div>
                  <em>{{ progressText(nodeDone, nodeTotal) }}</em>
                </div>
                <button
                  type="button"
                  class="sop-fold"
                  :title="pipeCollapsed ? $t('sop.runDetailPage.expandCanvas') : $t('sop.runDetailPage.collapseCanvas')"
                  @click="pipeCollapsed = !pipeCollapsed"
                >
                  {{ pipeCollapsed ? '⌄' : '⌃' }}
                </button>
              </header>

              <div v-show="!pipeCollapsed" ref="canvasWrapRef" class="sop-canvas-wrap">
                <VueFlow
                  :nodes="flowNodes"
                  :edges="flowEdges"
                  :min-zoom="0.2"
                  :max-zoom="1.6"
                  :zoom-on-scroll="true"
                  :pan-on-drag="[1, 2]"
                  :nodes-draggable="false"
                  :nodes-connectable="false"
                  :fit-view-on-init="false"
                  @node-click="onNodeClick"
                >
                  <template #node-sop="{ id, data }">
                    <SopNodeCard
                      :node="data.node"
                      readonly
                      :pending-source="null"
                      :selected="id === selectedNodeId"
                      :state="data.state"
                      :agent-name="data.agentName"
                      :reject-target-name="data.rejectTargetName"
                    />
                  </template>
                  <template #edge-sop-reject="edgeProps">
                    <SopRejectEdge v-bind="edgeProps" />
                  </template>
                </VueFlow>

                <!-- 与模板设计器同款悬浮工具条：只读态保留缩放与图例 -->
                <SopCanvasToolbar
                  readonly
                  :can-undo="false"
                  :can-redo="false"
                  :zoom="zoom"
                  :minimap="false"
                  @zoom-in="zoomBy(1.2)"
                  @zoom-out="zoomBy(1 / 1.2)"
                  @fit="resetView"
                />
              </div>

              <!-- 拖拽条：上移缩小画布，下移放大 -->
              <div v-show="!pipeCollapsed" class="sop-hresize" @pointerdown="startCanvasResize" />
            </section>

            <!-- 实时输出：事件流按类型过滤，接在流程进度下方 -->
            <section class="sop-card sop-stream-card sop-rise">
              <SopStreamPanel
                :lines="streamLines"
                :node-names="nodeNames"
                :streaming="streaming"
                :backfilled="backfilledCount"
                @reconnect="reconnect"
              />
            </section>
          </div>

          <div v-if="selected" class="sop-presize" @pointerdown="startPanelResize" />

          <aside v-if="selected" class="sop-node-panel sop-card" :style="{ '--sop-panel-w': panelWidth }">
            <header class="sop-node-head">
              <div class="sop-node-title">
                <b>{{ selected.node.name || selected.node.id }}</b>
                <small>{{ executorSummary(selected.node) }}</small>
              </div>
              <span class="sop-pill" :class="nodeStateClass(selected.nr?.status || 'pending')"><s />{{ nodeStatusLabel(selected.nr?.status || 'pending') }}</span>
            </header>

            <div class="sop-node-tabs">
              <button
                v-for="tab in nodeTabs"
                :key="tab.key"
                type="button"
                class="sop-node-tab"
                :class="{ 'is-on': nodeTab === tab.key }"
                @click="nodeTab = tab.key"
              >
                {{ tab.label }}<span v-if="tab.count" class="sop-c">{{ tab.count }}</span>
              </button>
            </div>

            <!-- 动作证据 / 分支标签：action 节点的脱敏执行记录与条件路由结果 -->
            <div v-if="selected.nr?.evidence || selected.nr?.route" class="sop-evidence">
              <div class="sop-evidence-head">
                <b>{{ selected.nr?.evidence ? '动作证据' : '分支路由' }}</b>
                <span
                  v-if="selected.nr?.evidence"
                  class="sop-evidence-status"
                  :class="`is-${selected.nr.evidence.status || 'unknown'}`"
                >
                  {{ selected.nr.evidence.status === 'succeeded' ? '成功' : selected.nr.evidence.status === 'failed' ? '失败' : selected.nr.evidence.status || '—' }}
                </span>
              </div>
              <div v-if="selected.nr?.route || selected.nr?.evidence?.route" class="sop-evidence-row">
                <span>分支标签</span><b>{{ selected.nr.route || selected.nr.evidence?.route }}</b>
              </div>
              <div v-if="selected.nr.evidence?.summary" class="sop-evidence-row">
                <span>摘要</span><b>{{ selected.nr.evidence.summary }}</b>
              </div>
              <div v-if="selected.nr.evidence?.reason" class="sop-evidence-row">
                <span>说明</span><b>{{ selected.nr.evidence.reason }}</b>
              </div>
              <div v-if="selected.nr.evidence?.external_id" class="sop-evidence-row">
                <span>外部单号</span><b>{{ selected.nr.evidence.external_id }}</b>
              </div>
              <div v-if="selected.nr.evidence?.response_excerpt" class="sop-evidence-row">
                <span>响应摘录</span><b class="mono">{{ selected.nr.evidence?.response_excerpt }}</b>
              </div>
            </div>

            <div v-if="nodeTab === 'taskbook'" class="sop-node-body">
              <div class="sop-fields">
                <div class="sop-fld is-wide">
                  <div class="sop-k">{{ $t('sop.runDetailPage.tbRole') }}</div>
                  <div class="sop-v">{{ executorSummary(selected.node) }}</div>
                </div>
                <div class="sop-fld">
                  <div class="sop-k">{{ $t('sop.runDetailPage.tbItem') }}</div>
                  <div class="sop-v">{{ itemTitle }}</div>
                </div>
                <div class="sop-fld">
                  <div class="sop-k">{{ $t('sop.runDetailPage.tbUpstream') }}</div>
                  <div class="sop-v">{{ upstreamTitles(selected.node) || '—' }}</div>
                </div>
              </div>

              <div class="sop-sec">
                <div class="sop-sec-head">
                  <h4>{{ $t('sop.runDetailPage.tbProject') }}</h4>
                  <button type="button" class="sop-fold" @click="toggleSection('project')">
                    {{ folded.project ? $t('sop.runDetailPage.expand') : $t('sop.runDetailPage.collapse') }}
                  </button>
                </div>
                <div v-show="!folded.project" class="sop-md">
                  <SopMarkdown :content="projectContextText" />
                </div>
              </div>

              <div class="sop-sec">
                <div class="sop-sec-head"><h4>{{ $t('sop.runDetailPage.tbRework') }}</h4></div>
                <div class="sop-md">
                  <SopMarkdown v-if="selected.nr?.feedback" :content="selected.nr.feedback" />
                  <template v-else>—</template>
                </div>
              </div>

              <div class="sop-sec">
                <div class="sop-sec-head">
                  <h4>{{ $t('sop.runDetailPage.tbHuman') }}</h4>
                  <span class="sop-chip-mini">{{ humanContextFor(selected.node.id).length }}</span>
                </div>
                <ul class="sop-human-list">
                  <li v-for="(entry, index) in humanContextFor(selected.node.id)" :key="index">
                    <span class="sop-muted">{{ formatTime(entry.at) }} · {{ entry.source }}</span> {{ entry.text }}
                  </li>
                  <li v-if="!humanContextFor(selected.node.id).length" class="sop-muted">—</li>
                </ul>
              </div>

              <div class="sop-sec">
                <div class="sop-sec-head"><h4>{{ $t('sop.runDetailPage.tbOutputs') }}</h4></div>
                <div class="sop-md">
                  <SopMarkdown v-if="taskPromptOf(selected.node)" :content="taskPromptOf(selected.node)" />
                  <template v-else>—</template>
                </div>
              </div>
            </div>

            <div v-else-if="nodeTab === 'events'" class="sop-node-body">
              <div v-for="line in selectedLines" :key="line.id" class="sop-ev-line" :class="`is-${line.kind}`">
                <span v-if="line.at" class="sop-tm">{{ shortTime(line.at) }}</span>
                <div class="sop-tx">
                  <!-- 正文按 Markdown 渲染：合并后的完整段落，不再是逐 token 的碎片 -->
                  <SopMarkdown
                    v-if="line.kind === 'text' || line.kind === 'result'"
                    class="sop-ev-md"
                    :content="line.text"
                  />
                  <template v-else-if="line.kind === 'tool'">
                    <span class="sop-op">→</span>
                    <span class="sop-tool">{{ line.toolName || '—' }}</span>
                    <span v-if="(line.repeat || 1) > 1" class="sop-repeat">×{{ line.repeat }}</span>
                    <button
                      v-if="line.payload"
                      type="button"
                      class="sop-payload"
                      :class="{ 'is-open': expandedEvents.has(line.id) }"
                      :title="line.payload"
                      @click="toggleEventExpand(line.id)"
                    >
                      {{ line.payload }}
                    </button>
                  </template>
                  <template v-else-if="line.kind === 'tool_result'">
                    <span class="sop-op">←</span>
                    <span class="sop-tool">{{ line.toolName || '—' }}</span>
                    <!-- 短结果直接跟在工具名后；长结果进折叠块，避免整栏被一条输出占满 -->
                    <span v-if="!isLongEventText(line.text)" class="sop-res-inline">{{ line.text }}</span>
                    <template v-else>
                      <div class="sop-res" :class="{ 'is-clamped': !expandedEvents.has(line.id) }">{{ line.text }}</div>
                      <button type="button" class="sop-more" @click="toggleEventExpand(line.id)">
                        {{ expandedEvents.has(line.id) ? $t('sop.runDetailPage.collapse') : $t('sop.runDetailPage.expand') }}
                      </button>
                    </template>
                  </template>
                  <template v-else>{{ line.text }}</template>
                </div>
              </div>
              <div v-if="!selectedLines.length" class="sop-muted">{{ $t('sop.runDetailPage.noEvents') }}</div>
              <p class="sop-ev-tip">{{ $t('sop.runDetailPage.eventsTip') }}</p>
              <t-button size="small" variant="text" :loading="logsLoading" @click="loadLogs">
                {{ $t('sop.runDetailPage.loadLogs') }}
              </t-button>
            </div>

            <div v-else-if="nodeTab === 'artifacts'" class="sop-node-body">
              <div v-for="art in selectedArtifacts" :key="art.id" class="sop-artifact-row">
                <span class="sop-art-ic">▤</span>
                <div class="sop-art-main">
                  <div class="sop-art-name">{{ art.name }}</div>
                  <div class="sop-ap sop-mono">{{ art.path }} · {{ formatBytes(art.size) }} · {{ shortSha(art.sha256) }}</div>
                </div>
                <div class="sop-art-acts">
                  <span v-if="art.ingested_at || art.knowledge_id" class="sop-chip-mini is-ok">
                    {{ $t('sop.doc.ingested') }}
                  </span>
                  <t-button size="small" variant="text" @click="openArtifact(art)">
                    {{ $t('sop.runDetailPage.open') }}
                  </t-button>
                </div>
              </div>
              <div v-if="!selectedArtifacts.length" class="sop-muted">{{ $t('sop.drawer.noArtifacts') }}</div>
            </div>

            <div v-else class="sop-node-body">
              <template v-if="selected.nr?.status === 'waiting_approval'">
                <div v-if="approvalHint" class="sop-approval-hint">
                  <b>{{ $t('sop.runDetailPage.approvalHint') }}</b>
                  <p>{{ approvalHint }}</p>
                </div>
                <label class="sop-field">
                  <span>{{ $t('sop.runDetailPage.comment') }}</span>
                  <textarea v-model="comment" class="sop-textarea" rows="2" />
                </label>
                <div class="sop-row">
                  <t-button size="small" theme="primary" :loading="busy" @click="approve">{{ $t('sop.runDetailPage.approve') }}</t-button>
                  <t-button size="small" variant="outline" :loading="busy" @click="rework">{{ $t('sop.runDetailPage.rework') }}</t-button>
                  <t-button size="small" theme="danger" variant="outline" :loading="busy" @click="terminate">{{ $t('sop.runDetailPage.terminate') }}</t-button>
                </div>
                <label class="sop-field">
                  <span>{{ $t('sop.runDetailPage.rejectTo') }}</span>
                  <t-select v-model="rejectTo" :options="upstreamOptions" />
                </label>
                <t-button size="small" theme="danger" :loading="busy" @click="reject">{{ $t('sop.runDetailPage.reject') }}</t-button>
              </template>

              <template v-else-if="selected.nr?.status === 'pending_input'">
                <label class="sop-field">
                  <span>{{ $t('sop.runDetailPage.answer') }}</span>
                  <textarea v-model="answerText" class="sop-textarea" rows="3" />
                </label>
                <t-button size="small" theme="primary" :loading="busy" @click="answerPrompt">
                  {{ $t('sop.runDetailPage.answerSubmit') }}
                </t-button>
              </template>

              <div v-else class="sop-node-idle">
                <p class="sop-muted">{{ $t('sop.runDetailPage.noNodeAction') }}</p>
                <div v-if="selected.nr?.error" class="sop-node-error">{{ selected.nr.error }}</div>
              </div>

              <div class="sop-sec">
                <div class="sop-sec-head"><h4>{{ $t('sop.runDetailPage.humanContext') }}</h4></div>
                <textarea v-model="humanText" class="sop-textarea" rows="2" />
                <t-button
                  size="small"
                  variant="outline"
                  :loading="busy"
                  :disabled="!humanText.trim()"
                  @click="addContext"
                >
                  {{ $t('sop.runDetailPage.humanContextAdd') }}
                </t-button>
              </div>
            </div>
          </aside>
        </div>
      </div>

      <!-- run 级信息：默认收成一行摘要，需要时再展开，避免长期挤占主区 -->
      <footer class="sop-card sop-meta" :class="{ 'is-collapsed': metaCollapsed }">
        <div class="sop-meta-head">
          <span class="sop-k">{{ $t('sop.runDetailPage.usage') }}</span>
          <span class="sop-v">{{ tokenText }} · ${{ usage.cost_usd.toFixed(4) }}</span>
          <span class="sop-sep" />
          <span class="sop-k">{{ $t('sop.runDetailPage.duration') }}</span>
          <span class="sop-v">{{ durationText }}</span>
          <span class="sop-sep" />
          <span class="sop-k">{{ $t('sop.runDetailPage.workspace') }}</span>
          <span class="sop-v">{{ runDetail.run.workspace_dir || '—' }}</span>
          <span class="sop-sep" />
          <span class="sop-k">{{ $t('sop.runDetailPage.humanTimeline') }}</span>
          <span class="sop-v">{{ (runDetail.run.human_context || []).length }}</span>
          <button type="button" class="sop-toggle" @click="metaCollapsed = !metaCollapsed">
            {{ metaCollapsed ? $t('sop.runDetailPage.expandMeta') : $t('sop.runDetailPage.collapseMeta') }}
          </button>
        </div>
        <div v-show="!metaCollapsed" class="sop-meta-grid">
          <div class="sop-meta-card">
            <h4>{{ $t('sop.runDetailPage.usage') }}</h4>
            <div class="sop-kv"><span class="sop-k">Input</span><span class="sop-v">{{ usage.input_tokens }}</span></div>
            <div class="sop-kv"><span class="sop-k">Output</span><span class="sop-v">{{ usage.output_tokens }}</span></div>
            <div class="sop-kv"><span class="sop-k">Cost</span><span class="sop-v">${{ usage.cost_usd.toFixed(4) }}</span></div>
            <div class="sop-kv sop-kv--last"><span class="sop-k">{{ $t('sop.runDetailPage.duration') }}</span><span class="sop-v">{{ durationText }}</span></div>
          </div>
          <div class="sop-meta-card">
            <h4>{{ $t('sop.runDetailPage.context') }}</h4>
            <div class="sop-kv"><span class="sop-k">{{ $t('sop.runsList.colTrigger') }}</span><span class="sop-v">{{ triggerSourceLabel(runDetail.run.trigger_kind) }}</span></div>
            <div class="sop-kv"><span class="sop-k">{{ $t('sop.runDetailPage.item') }}</span><span class="sop-v">{{ itemTitle }}</span></div>
            <div class="sop-kv"><span class="sop-k">{{ $t('sop.runDetailPage.workspace') }}</span><span class="sop-v sop-mono">{{ runDetail.run.workspace_dir || '—' }}</span></div>
            <div class="sop-kv sop-kv--last"><span class="sop-k">{{ $t('sop.runDetailPage.branch') }}</span><span class="sop-v sop-mono">sop/{{ shortId(runDetail.run.id) }}</span></div>
          </div>
          <div class="sop-meta-card">
            <h4>{{ $t('sop.runDetailPage.humanTimeline') }}</h4>
            <ul class="sop-human-list">
              <li v-for="(entry, index) in runDetail.run.human_context || []" :key="index">
                <span class="sop-muted">{{ formatTime(entry.at) }} · {{ entry.source }}</span> {{ entry.text }}
              </li>
              <li v-if="!(runDetail.run.human_context || []).length" class="sop-muted">—</li>
            </ul>
          </div>
          <div class="sop-meta-card">
            <h4>{{ $t('sop.runDetailPage.input') }}</h4>
            <pre class="sop-pre">{{ JSON.stringify(runDetail.run.input || {}, null, 2) }}</pre>
          </div>
        </div>
      </footer>

      <SopDocPreview
        v-model:visible="previewVisible"
        :artifact="previewArtifact"
        :run-id="runDetail?.run.id"
        :knowledge-allowed="!!store.currentProject?.kb_id"
        @ingested="onArtifactIngested"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { MessagePlugin } from 'tdesign-vue-next';
import { VueFlow, useVueFlow, type Edge, type Node } from '@vue-flow/core';
import '@vue-flow/core/dist/style.css';
import '@vue-flow/core/dist/theme-default.css';
import {
  addHumanContext,
  answerNode,
  approveNode,
  cancelRun,
  getNodeLogs,
  getItem,
  getRun,
  listArtifacts,
  pauseRun,
  rejectNode,
  resumeRun,
  retryRun,
  reworkNode,
  terminateNode,
  type SopArtifact,
  type SopDefinition,
  type SopRunDetail,
  type SopNode,
  type SopNodeRun,
  type SopItem,
} from '@/api/sop';
import {
  NODE_STATUS_LABELS,
  RUN_STATUS_LABELS,
  edgeIdOf,
  formatBytes,
  normalizeEdgeIds,
  progressText,
  shortSha,
  triggerSourceLabel,
} from '@/api/sop/helpers';
import { streamGet, type SopStreamEvent } from '@/api/sop/sse';
import {
  eventToLine,
  nextLineId,
  parseLogEvents,
  mergeLines,
  trimLines,
  type StreamLine,
} from '@/api/sop/streamLines';
import { useSopStore } from '@/stores/sop';
import { SOP_BASE } from '@/api/sop';
import { listAgents, type CustomAgent } from '@/api/agent';
import SopDocPreview from './components/SopDocPreview.vue';
import SopNodeCard from './components/SopNodeCard.vue';
import SopRejectEdge from './components/SopRejectEdge.vue';
import SopCanvasToolbar from './components/SopCanvasToolbar.vue';
import SopStreamPanel from './components/SopStreamPanel.vue';
import SopMarkdown from './components/SopMarkdown.vue';

const route = useRoute();
const router = useRouter();
const { t } = useI18n();
const store = useSopStore();
const { templates } = storeToRefs(store);

const runDetail = ref<SopRunDetail | null>(null);
const selectedNodeId = ref('');
/** 未合并的原始事件（与日志逐条对齐，用于去重）；渲染前合并成流。 */
const rawLines = ref<StreamLine[]>([]);
const logs = ref<string>('');
const logsLoading = ref(false);
const streaming = ref(false);
const busy = ref(false);
const comment = ref('');
const rejectTo = ref('');
const answerText = ref('');
const humanText = ref('');
const nodeTab = ref('taskbook');
const backfilledCount = ref(0);
/** 事件流 tab 中已展开的「长工具结果 / 入参」行 id。 */
const expandedEvents = ref(new Set<number>());

function toggleEventExpand(id: number) {
  const next = new Set(expandedEvents.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  expandedEvents.value = next;
}

/** 超过该长度的工具结果默认折叠，避免一条输出撑满整栏。 */
const EVENT_TEXT_CLAMP = 240;

function isLongEventText(text: string): boolean {
  return (text || '').length > EVENT_TEXT_CLAMP;
}

/** 流程画布折叠状态：默认展开，折叠后只留表头摘要。 */
const pipeCollapsed = ref(false);
/** 画布高度：默认 352px（含表头），与优化前一致；用户仍可拖拽调整。 */
const canvasHeight = ref('352px');
/** 画布缩放：与模板设计器同一套工具条口径（0.2–1.6）。 */
const zoom = ref(1);
const { fitView, zoomTo, onViewportChange, onNodesInitialized } = useVueFlow();
onViewportChange((viewport) => {
  zoom.value = viewport.zoom;
});

const canvasWrapRef = ref<HTMLElement | null>(null);

/**
 * 初始视角：按画布容器尺寸自适应缩放（最多 100%，最小 0.2），让整张流程图完整可见，
 * 避免宽流程在 100% 下被裁切。
 */
function fitFlowToCanvas(): boolean {
  const el = canvasWrapRef.value;
  // 画布折叠或尚未完成布局时容器没有尺寸，此时 fitView 会算出错误的缩放值
  if (!el || !el.clientWidth || !el.clientHeight) return false;
  void fitView({ padding: 0.12, minZoom: 0.2, maxZoom: 1 });
  return true;
}

let defaultViewportApplied = false;
onNodesInitialized(() => {
  if (defaultViewportApplied) return;
  if (!flowNodes.value.length) return;
  defaultViewportApplied = true;
  // 等一帧，确保容器与节点尺寸都已完成测量
  requestAnimationFrame(() => {
    if (!defaultViewportApplied) return;
    if (!fitFlowToCanvas()) defaultViewportApplied = false;
  });
});

/** 折叠后展开时容器尺寸才可用，若初始视角尚未生效则在此补一次自适应。 */
watch(pipeCollapsed, (collapsed) => {
  if (collapsed || defaultViewportApplied) return;
  void nextTick(() => {
    requestAnimationFrame(() => {
      if (defaultViewportApplied) return;
      if (fitFlowToCanvas()) defaultViewportApplied = true;
    });
  });
});

/** 围绕画布中心缩放，避免视角跳回原点。 */
function zoomBy(factor: number) {
  const next = Math.min(1.6, Math.max(0.2, zoom.value * factor));
  void zoomTo(next);
}

/** 适配全图：与设计器同一口径，保证两处「看全图」的取景一致。 */
function resetView() {
  void fitView();
}

/** 拖拽改画布高度（150–55% 视口高）。 */
function startCanvasResize(event: PointerEvent) {
  const target = event.currentTarget as HTMLElement;
  const startY = event.clientY;
  const startH = target.parentElement?.getBoundingClientRect().height || 352;
  const move = (ev: PointerEvent) => {
    const next = Math.min(window.innerHeight * 0.55, Math.max(150, startH + (ev.clientY - startY)));
    canvasHeight.value = `${Math.round(next)}px`;
  };
  const up = () => {
    target.removeEventListener('pointermove', move);
    target.removeEventListener('pointerup', up);
  };
  target.setPointerCapture(event.pointerId);
  target.addEventListener('pointermove', move);
  target.addEventListener('pointerup', up);
}

/** 右侧信息采集面板默认宽度：与设计稿一致（404px），可拖拽在 360–720px 间调整。 */
const panelWidth = ref('404px');
const metaCollapsed = ref(true);
const folded = ref<Record<string, boolean>>({});

function toggleSection(key: string) {
  folded.value = { ...folded.value, [key]: !folded.value[key] };
}

/** 拖拽改右侧面板宽度（360–720px）。 */
function startPanelResize(event: PointerEvent) {
  const target = event.currentTarget as HTMLElement;
  const startX = event.clientX;
  const startW = target.nextElementSibling?.getBoundingClientRect().width || 404;
  const move = (ev: PointerEvent) => {
    const next = Math.min(720, Math.max(360, startW - (ev.clientX - startX)));
    panelWidth.value = `${Math.round(next)}px`;
  };
  const up = () => {
    target.removeEventListener('pointermove', move);
    target.removeEventListener('pointerup', up);
  };
  target.setPointerCapture(event.pointerId);
  target.addEventListener('pointermove', move);
  target.addEventListener('pointerup', up);
}

let controller: AbortController | null = null;
let retryTimer: ReturnType<typeof setTimeout> | null = null;
let attempts = 0;

/** 合并后的展示流（连续正文合一），组件直接渲染它。 */
const streamLines = computed(() => {
  const merged = mergeLines(rawLines.value);
  const run = runDetail.value?.run;
  // 运行级失败（如租约过期回收）不会落在节点事件日志里，这里补一条错误行，
  // 让实时输出能看到失败及原因，刷新页面后依然可见。
  if (run?.status === 'failed' && run.error) {
    merged.push({
      id: (merged[merged.length - 1]?.id || 0) + 1,
      nodeId: failedFallbackNodeId.value || '',
      kind: 'error',
      text: t('sop.runDetailPage.runFailedLine', { reason: run.error }),
      at: run.finished_at || undefined,
    });
  }
  return merged;
});

const nodeNames = computed<Record<string, string>>(() => {
  const map: Record<string, string> = {};
  for (const node of runDetail.value?.run.workflow_snapshot?.nodes || []) {
    map[node.id] = node.name || node.id;
  }
  return map;
});

const nodeTabs = computed(() => {
  // 计数与展示口径一致：按合并后的可见行数，而不是逐 token 的原始事件数
  const evCount = selectedLines.value.length;
  return [
    { key: 'taskbook', label: t('sop.runDetailPage.tabTaskbook'), count: 0 },
    { key: 'events', label: t('sop.runDetailPage.tabEvents'), count: evCount },
    { key: 'artifacts', label: t('sop.runDetailPage.tabArtifacts'), count: selectedArtifacts.value.length },
    { key: 'actions', label: t('sop.runDetailPage.tabActions'), count: 0 },
  ];
});

const usage = computed(() => runDetail.value?.run.usage || { input_tokens: 0, output_tokens: 0, cost_usd: 0 });

const tokenText = computed(() => `${usage.value.input_tokens + usage.value.output_tokens} tokens`);

const durationText = computed(() => {
  const ms = runDetail.value?.run.execution_duration_ms || 0;
  if (!ms) return '—';
  const total = Math.round(ms / 1000);
  if (total < 60) return `${total}s`;
  return `${Math.floor(total / 60)}m ${total % 60}s`;
});

const nodeDone = computed(
  () => (runDetail.value?.node_runs || []).filter((nr) => nr.status === 'succeeded').length,
);
const nodeTotal = computed(
  () => (runDetail.value?.run.workflow_snapshot?.nodes || []).length,
);
const progressPercent = computed(() => {
  if (!nodeTotal.value) return '0%';
  return `${Math.round((nodeDone.value / nodeTotal.value) * 100)}%`;
});

const templateLabel = computed(() => {
  const run = runDetail.value?.run;
  if (!run) return '';
  const template = templates.value.find((item) => item.id === run.template_id);
  const name = template?.name || run.template_id;
  return name ? `${name}` : '';
});

const projectContextText = computed(() => {
  const text = runDetail.value?.project_context || '';
  return text || t('sop.runDetailPage.noProjectContext');
});

// store.items 只在事项页维护：直接打开/刷新运行详情时列表为空，
// 这里按 item_id 兜底拉一次，避免页面退化成展示一串 UUID。
const itemDetail = ref<SopItem | null>(null);

async function ensureItem(itemId: string) {
  if (!itemId || store.items.some((entry) => entry.id === itemId)) {
    itemDetail.value = null;
    return;
  }
  itemDetail.value = await getItem(itemId).catch(() => null);
}

const itemTitle = computed(() => {
  const itemId = runDetail.value?.run.item_id;
  // 独立触发任务发起的运行没有关联事项：用模板名做标题，避免页面顶栏只剩一个破折号。
  if (!itemId) return templateLabel.value || '—';
  const item = store.items.find((entry) => entry.id === itemId) || itemDetail.value;
  return item ? `${item.no || ''} ${item.title}`.trim() : itemId;
});

const canPause = computed(() => runDetail.value?.run.status === 'running');
const canResume = computed(() => runDetail.value?.run.status === 'paused');
const canCancel = computed(() =>
  ['queued', 'running', 'waiting', 'paused'].includes(runDetail.value?.run.status || ''),
);
const canRetry = computed(() =>
  ['failed', 'cancelled'].includes(runDetail.value?.run.status || ''),
);

/** 用户创建的智能体：解析节点卡「用的是哪个智能体」，与设计器同一展示口径。 */
const agents = ref<CustomAgent[]>([]);
const agentNames = computed(() => new Map(agents.value.map((agent) => [agent.id, agent.name])));

async function loadAgents() {
  try {
    const res = await listAgents();
    agents.value = (res?.data || []).filter((agent) => !agent.is_builtin);
  } catch {
    // 拉取失败时徽标回退 agent_id，不影响画布
    agents.value = [];
  }
}

/** 运行状态 → 身份卡状态标签配色。 */
const runPillClass = computed(() => {
  const status = runDetail.value?.run.status;
  if (status === 'running') return 'is-run';
  if (status === 'waiting') return 'is-gate';
  if (status === 'succeeded') return 'is-ok';
  if (status === 'failed' || status === 'cancelled') return 'is-fail';
  return 'is-idle';
});

/** 停在人工关口上的节点：身份卡用它再挂一枚「待确认」标签。 */
const gateNode = computed(
  () =>
    (runDetail.value?.node_runs || []).find(
      (nr) => nr.status === 'waiting_approval' || nr.status === 'pending_input',
    ) || null,
);

/**
 * 运行失败但没有任何 failed 节点时（历史租约回收把节点统一收口为 cancelled），
 * 按快照顺序取第一个未完成节点作为失败现场，让流程进度能看到红色失败边框。
 */
const failedFallbackNodeId = computed(() => {
  const run = runDetail.value?.run;
  if (!run || run.status !== 'failed') return '';
  const nrs = runDetail.value?.node_runs || [];
  if (nrs.some((nr) => nr.status === 'failed')) return '';
  const byNode = new Map(nrs.map((nr) => [nr.node_id, nr]));
  for (const node of run.workflow_snapshot?.nodes || []) {
    const nr = byNode.get(node.id);
    if (!nr) continue;
    if (nr.status !== 'succeeded' && nr.status !== 'skipped') return node.id;
  }
  return '';
});

/** 节点展示状态：失败兜底节点统一按 failed 展示，边框与面板口径一致。 */
function displayNodeStatus(nodeId: string, nr?: SopNodeRun): string {
  if (nodeId && nodeId === failedFallbackNodeId.value) return 'failed';
  return nr?.status || 'pending';
}

/** 节点状态 → 轨道节点配色类（只做视觉映射，不改变状态语义）。 */
function nodeStateClass(status: string): string {
  const map: Record<string, string> = {
    succeeded: 'is-ok',
    running: 'is-run',
    waiting_approval: 'is-gate',
    pending_input: 'is-gate',
    failed: 'is-fail',
  };
  return map[status] || 'is-todo';
}

/** 身份卡日期：优先取实际开跑时间。 */
const startedAtText = computed(() => {
  const run = runDetail.value?.run;
  if (!run) return '—';
  return formatTime(run.started_at || run.created_at);
});

/** 顶部统计：全部来自已加载数据，不发新请求。 */
const eventCount = computed(() => streamLines.value.length);
const tokenTotalText = computed(() =>
  (usage.value.input_tokens + usage.value.output_tokens).toLocaleString('en-US'),
);
const retryCount = computed(() =>
  (runDetail.value?.node_runs || []).reduce((sum, nr) => sum + Math.max(0, (nr.attempt || 1) - 1), 0),
);
const artifactCount = computed(() => (runDetail.value?.artifacts || []).length);

/** 画布节点：节点卡与模板设计器一致，运行状态通过卡片边框表达（运行中自带流光）。 */
const flowNodes = computed<Node[]>(() => {
  const snapshot = runDetail.value?.run.workflow_snapshot;
  if (!snapshot) return [];
  const nodes = snapshot.nodes || [];
  return nodes.map((node) => {
    const nr = findNodeRun(node.id);
    return {
      id: node.id,
      type: 'sop',
      position: node.position || { x: 0, y: 0 },
      data: {
        node,
        state: displayNodeStatus(node.id, nr),
        // 与设计器同口径：取不到智能体名时回退 agent_id
        agentName: node.executor?.agent_id
          ? agentNames.value.get(node.executor.agent_id) || node.executor.agent_id
          : '',
        rejectTargetName: node.reject_to
          ? nodes.find((item) => item.id === node.reject_to)?.name || node.reject_to
          : '',
      },
    };
  });
});

/** 正交连线需要 pathOptions，但基础 Edge 类型未声明，这里补一个扩展类型。 */
type FlowEdge = Edge & { pathOptions?: { borderRadius?: number; offset?: number } };

/** 连线：成功边走正交折线，失败打回走底部车道虚线（与模板设计器一致）。 */
const flowEdges = computed<Edge[]>(() => {
  const snapshot = runDetail.value?.run.workflow_snapshot;
  if (!snapshot) return [];
  const nodes = snapshot.nodes || [];
  // 历史快照里同一对节点间的多条条件边可能撞 id，展示前归一化，避免画布把多条边合并
  const snapshotEdges = normalizeEdgeIds({
    nodes,
    edges: snapshot.edges || [],
  } as SopDefinition).edges || [];
  const edges: FlowEdge[] = snapshotEdges.map((edge) => ({
    id: edgeIdOf(edge),
    source: edge.source,
    target: edge.target,
    sourceHandle: 'success',
    targetHandle: 'in',
    type: 'smoothstep',
    pathOptions: { borderRadius: 10, offset: 24 },
    animated: false,
  }));
  // 打回关系存在 node.reject_to 上，不在 edges 表里
  const rejects: FlowEdge[] = nodes
    .filter((node) => node.reject_to && nodes.some((item) => item.id === node.reject_to))
    .map((node, laneIndex) => ({
      id: `reject:${node.id}->${node.reject_to}`,
      source: node.id,
      target: node.reject_to,
      sourceHandle: 'reject',
      targetHandle: 'in',
      type: 'sop-reject',
      style: { stroke: 'var(--sop-red)', strokeDasharray: '4 4' },
      animated: false,
      data: { laneIndex },
    }));
  edges.push(...rejects);
  return edges;
});

const selected = computed(() => {
  const snapshot = runDetail.value?.run.workflow_snapshot;
  if (!snapshot) return null;
  const node = (snapshot.nodes || []).find((item) => item.id === selectedNodeId.value);
  if (!node) return null;
  const nr = findNodeRun(node.id);
  const status = displayNodeStatus(node.id, nr);
  if (!nr || status === nr.status) return { node, nr };
  // 兜底失败节点：面板状态与失败原因一并按运行级错误补齐
  return {
    node,
    nr: {
      ...nr,
      status,
      error: nr.error || (status === 'failed' ? runDetail.value?.run.error || '' : ''),
    },
  };
});

/** 人工关口在模板里配置的「需要确认什么」，决策时展示。 */
const approvalHint = computed(() => (selected.value?.node?.approver_hint || '').trim());

// 打开待确认节点时预填模板里的默认打回目标，确认人可再改。
watch(
  () => selected.value?.node?.id,
  () => {
    comment.value = '';
    rejectTo.value = selected.value?.node?.reject_to || '';
  },
);

const selectedLines = computed(() => {
  const id = selectedNodeId.value;
  if (!id) return [];
  // 先按节点过滤再合并：并行节点的事件交错在原始流里，先合并会被别的节点打断，
  // 合并后才是该节点可读的完整段落。
  return mergeLines(rawLines.value.filter((line) => line.nodeId === id));
});

const selectedArtifacts = computed(() =>
  (runDetail.value?.artifacts || []).filter((art) => !selectedNodeId.value || art.node_id === selectedNodeId.value),
);

const upstreamOptions = computed(() => {
  const snapshot = runDetail.value?.run.workflow_snapshot;
  const current = selectedNodeId.value;
  if (!snapshot || !current) return [];
  const upstream = new Set<string>();
  for (const edge of snapshot.edges || []) {
    if (edge.target === current) upstream.add(edge.source);
  }
  const queue = [...upstream];
  while (queue.length) {
    const id = queue.shift() as string;
    for (const edge of snapshot.edges || []) {
      if (edge.target === id && !upstream.has(edge.source)) {
        upstream.add(edge.source);
        queue.push(edge.source);
      }
    }
  }
  return (snapshot.nodes || [])
    .filter((node) => upstream.has(node.id))
    .map((node) => ({ value: node.id, label: node.name || node.id }));
});

function runStatusLabel(status: string): string {
  return (RUN_STATUS_LABELS as Record<string, string>)[status] || status;
}

function nodeStatusLabel(status: string): string {
  return (NODE_STATUS_LABELS as Record<string, string>)[status] || status;
}

function shortId(id: string): string {
  return id ? id.slice(0, 8) : '—';
}

function shortTime(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '';
  return date.toLocaleTimeString('zh-CN', { hour12: false });
}

function formatTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

function findNodeRun(nodeId: string): SopNodeRun | undefined {
  return (runDetail.value?.node_runs || []).find((nr) => nr.node_id === nodeId);
}

function executorSummary(node: SopNode): string {
  if (node.type === 'action') {
    const map: Record<string, string> = { http_request: 'HTTP 请求', notify: '发送通知', kb_ingest: '写入知识库' };
    return map[node.action?.type || ''] || '外部动作';
  }
  const executor = node.executor || { kind: 'platform_agent' };
  if (executor.kind === 'cli') {
    const cli = (executor.cli_kind || '').trim();
    return `${t('sop.designer.execCli')} · ${cli}`;
  }
  if (executor.agent_id) {
    const name = agentNames.value.get(executor.agent_id);
    return `${t('sop.designer.execAgent')}${name ? ` · ${name}` : ''}`;
  }
  return t('sop.designer.execAgent');
}

function taskPromptOf(node: SopNode): string {
  return node.task_prompt || '';
}

function upstreamTitles(node: SopNode): string {
  const snapshot = runDetail.value?.run.workflow_snapshot;
  if (!snapshot) return '';
  const refs = new Set(node.task_refs || []);
  for (const edge of snapshot.edges || []) {
    if (edge.target === node.id) refs.add(edge.source);
  }
  return [...refs]
    .map((id) => (snapshot.nodes || []).find((item) => item.id === id)?.name || id)
    .join('、');
}

function humanContextFor(nodeId: string) {
  return (runDetail.value?.run.human_context || []).filter((entry) => !entry.node_id || entry.node_id === nodeId);
}

/** 点击画布节点：切到该节点的任务书。 */
function onNodeClick(event: { node: Node }) {
  selectedNodeId.value = event.node.id;
  nodeTab.value = 'taskbook';
}

/** 追加一批事件行，并按上限裁剪，避免长跑占满内存。 */
function pushLines(lines: StreamLine[]) {
  rawLines.value = trimLines([...rawLines.value, ...lines]);
}

/** SSE 直播：node_status 更新节点状态，其余事件转成行追加（带节点归属）。 */
function onStreamEvent(event: SopStreamEvent) {
  if (event.type === 'node_status') {
    const payload = event.payload as SopNodeRun | undefined;
    if (payload?.node_id && runDetail.value) {
      const list = runDetail.value.node_runs || [];
      const index = list.findIndex((nr) => nr.node_id === payload.node_id);
      if (index >= 0) list[index] = { ...list[index], ...payload };
      else list.push(payload);
      runDetail.value = { ...runDetail.value, node_runs: [...list] };
    }
    return;
  }
  const line = eventToLine(event as Record<string, unknown>, currentNodeId(), nextLineId(rawLines.value));
  if (!line) return;
  pushLines([line]);
}

/** 当前正在执行的节点（用于把流事件归到对应节点）。 */
function currentNodeId(): string {
  const running = (runDetail.value?.node_runs || []).find((nr) => nr.status === 'running');
  return running?.node_id || selectedNodeId.value;
}

function connect() {
  const runId = runDetail.value?.run.id;
  if (!runId) return;
  controller?.abort();
  controller = new AbortController();
  streaming.value = true;
  attempts = 0;
  void (async () => {
    try {
      await streamGet(
        `${SOP_BASE}/runs/${runId}/events`,
        onStreamEvent,
        controller?.signal,
      );
      streaming.value = false;
    } catch {
      streaming.value = false;
      // 断线退避重连：1s / 2s / 4s，最多 3 次
      if (attempts >= 3) return;
      const delay = 1000 * 2 ** attempts;
      attempts += 1;
      retryTimer = setTimeout(connect, delay);
    }
  })();
}

function reconnect() {
  attempts = 0;
  connect();
}

/**
 * 历史回放：进入页面/切换运行时，把各节点已落盘的事件补进列表。
 *
 * SSE 只推增量、不补历史，因此「运行已结束 / 中途打开」的页面必须靠这一步，
 * 否则实时输出永远是空的。调用时机固定在 connect() 之前，历史必然在实时事件之前，
 * 不需要再做去重（去重反而会误伤 text 为空的工具调用行）。
 * 失败静默（没有日志就是还没跑），不影响主流程。
 */
async function backfillLogs() {
  const detail = runDetail.value;
  if (!detail) return;
  const nodes = detail.run.workflow_snapshot?.nodes || [];
  const results = await Promise.all(
    nodes.map(async (node) => {
      try {
        const raw = await getNodeLogs(detail.run.id, node.id);
        return parseLogEvents(raw, node.id);
      } catch {
        return [] as StreamLine[];
      }
    }),
  );
  const merged = results.flat();
  if (!merged.length) return;
  rawLines.value = trimLines(merged.map((line, index) => ({ ...line, id: index + 1 })));
  // 提示按「展示行数」计数：折叠后的实时输出里，用户看到的就是这些行
  backfilledCount.value = mergeLines(rawLines.value).length;
}

async function load() {
  const id = String(route.params.id || '');
  if (!id) return;
  try {
    runDetail.value = await getRun(id);
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.loadFailed'));
    return;
  }
  if (!selectedNodeId.value) {
    const first = (runDetail.value.run.workflow_snapshot.nodes || [])[0];
    if (first) selectedNodeId.value = first.id;
  }
  void ensureItem(runDetail.value.run.item_id);
  // 先补历史再订阅：订阅到的新事件排在历史之后，顺序才正确
  await backfillLogs();
  connect();
}

async function reloadRun() {
  const id = runDetail.value?.run.id;
  if (!id) return;
  runDetail.value = await getRun(id).catch(() => runDetail.value);
}

async function doPause() {
  if (!runDetail.value) return;
  busy.value = true;
  try {
    await pauseRun(runDetail.value.run.id);
    MessagePlugin.success(t('sop.runDetailPage.paused'));
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function doResume() {
  if (!runDetail.value) return;
  busy.value = true;
  try {
    await resumeRun(runDetail.value.run.id);
    MessagePlugin.success(t('sop.runDetailPage.resumed'));
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function doCancel() {
  if (!runDetail.value) return;
  busy.value = true;
  try {
    await cancelRun(runDetail.value.run.id);
    MessagePlugin.success(t('sop.runDetailPage.cancelled'));
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function doRetry() {
  if (!runDetail.value) return;
  busy.value = true;
  try {
    await retryRun(runDetail.value.run.id);
    MessagePlugin.success(t('sop.runsList.retried'));
    await reloadRun();
    connect();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runsList.retryFailed'));
  } finally {
    busy.value = false;
  }
}

async function approve() {
  if (!runDetail.value || !selected.value) return;
  busy.value = true;
  try {
    await approveNode(runDetail.value.run.id, selected.value.node.id, comment.value);
    MessagePlugin.success(t('sop.runDetailPage.approved'));
    comment.value = '';
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function reject() {
  if (!runDetail.value || !selected.value) return;
  if (!rejectTo.value) {
    MessagePlugin.warning(t('sop.runDetailPage.pickRejectTarget'));
    return;
  }
  busy.value = true;
  try {
    await rejectNode(runDetail.value.run.id, selected.value.node.id, comment.value, rejectTo.value);
    MessagePlugin.success(t('sop.runDetailPage.rejected'));
    comment.value = '';
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function rework() {
  if (!runDetail.value || !selected.value) return;
  busy.value = true;
  try {
    await reworkNode(runDetail.value.run.id, selected.value.node.id, comment.value);
    MessagePlugin.success(t('sop.runDetailPage.reworked'));
    comment.value = '';
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function terminate() {
  if (!runDetail.value || !selected.value) return;
  busy.value = true;
  try {
    await terminateNode(runDetail.value.run.id, selected.value.node.id, comment.value);
    MessagePlugin.success(t('sop.runDetailPage.terminated'));
    comment.value = '';
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function answerPrompt() {
  if (!runDetail.value || !selected.value) return;
  if (!answerText.value.trim()) return;
  busy.value = true;
  try {
    await answerNode(runDetail.value.run.id, selected.value.node.id, answerText.value.trim());
    MessagePlugin.success(t('sop.runDetailPage.answered'));
    answerText.value = '';
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function addContext() {
  if (!runDetail.value) return;
  const text = humanText.value.trim();
  if (!text) return;
  busy.value = true;
  try {
    await addHumanContext(runDetail.value.run.id, text, selectedNodeId.value);
    MessagePlugin.success(t('sop.runDetailPage.contextAdded'));
    humanText.value = '';
    await reloadRun();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.runDetailPage.opFailed'));
  } finally {
    busy.value = false;
  }
}

async function loadLogs() {
  if (!runDetail.value || !selected.value) return;
  const nodeId = selected.value.node.id;
  logsLoading.value = true;
  try {
    logs.value = await getNodeLogs(runDetail.value.run.id, nodeId);
    // 用完整历史替换该节点已有行，避免重复叠加
    const fresh = parseLogEvents(logs.value, nodeId);
    const others = rawLines.value.filter((line) => line.nodeId !== nodeId);
    rawLines.value = trimLines([...others, ...fresh]);
  } catch {
    MessagePlugin.info(t('sop.runDetailPage.noLogs'));
  } finally {
    logsLoading.value = false;
  }
}

const previewArtifact = ref<SopArtifact | null>(null);
const previewVisible = ref(false);

function openArtifact(artifact: SopArtifact) {
  previewArtifact.value = artifact;
  previewVisible.value = true;
}

/** 入库成功回写 knowledge_id，让标签与按钮即时更新。 */
function onArtifactIngested(updated: SopArtifact) {
  if (!runDetail.value) return;
  runDetail.value = {
    ...runDetail.value,
    artifacts: (runDetail.value.artifacts || []).map((art) => (art.id === updated.id ? updated : art)),
  };
  previewArtifact.value = updated;
}

function backToList() {
  void router.push({ name: 'sopRuns' });
}

watch(
  () => route.params.id,
  () => {
    selectedNodeId.value = '';
    rawLines.value = [];
    backfilledCount.value = 0;
    // 行 id 重新从 1 开始，展开状态必须清空，否则会误展开同号的新行
    expandedEvents.value = new Set();
    // 切换运行时重新做一次自适应取景，避免沿用上一个运行的视角
    defaultViewportApplied = false;
    void load();
  },
);

onMounted(async () => {
  if (!templates.value.length) await store.loadTemplates().catch(() => undefined);
  void loadAgents();
  await load();
});

onUnmounted(() => {
  controller?.abort();
  if (retryTimer) clearTimeout(retryTimer);
});

void listArtifacts;
</script>

<style lang="less" scoped src="./sopRunDetail.less"></style>
