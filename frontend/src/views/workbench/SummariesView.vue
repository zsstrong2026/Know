<template>
  <!-- 方案列表套纸感布局；范围确认与结果页维持原布局，避免影响表格与阅读态 -->
  <section class="sum-page" :class="{ 'wb-paper': screen === 'plans' }">
    <!-- ================= 界面一：总结方案 ================= -->
    <template v-if="screen === 'plans'">
      <!-- 开篇简报：这一页在做什么 + 四格统计 -->
      <section class="brief">
        <div>
          <div class="eyebrow">
            <span class="pulse" />
            <span>SUMMARIES · DIGEST</span>
            <span class="eyebrow-date">{{ todayText }}</span>
          </div>
          <h1>{{ t('workbench.summaries.title') }} · <em>{{ plans.length }}</em> {{ t('workbench.paper.unitPlan') }}</h1>
          <p class="brief-sub">{{ t('workbench.summaries.subtitle') }}</p>
          <div class="chips">
            <span class="chip"><i />{{ t('workbench.summaries.plans') }} {{ plans.length }}</span>
            <span class="chip"><i />{{ t('workbench.paper.coveredDocs', { n: planStats.covered }) }}</span>
            <span class="chip chip--ghost">{{ t('workbench.paper.twoStage') }}</span>
          </div>
        </div>
        <div class="stats">
          <div class="stat stat--all is-on">
            <span class="stat-k s-today"><i />{{ t('workbench.summaries.plans') }}</span>
            <span class="stat-v">{{ plans.length }}<small>{{ t('workbench.paper.unitPlan') }}</small></span>
          </div>
          <div class="stat">
            <span class="stat-k s-week"><i />{{ t('workbench.paper.runs') }}</span>
            <span class="stat-v">{{ runs.length }}<small>{{ t('workbench.paper.unitTimes') }}</small></span>
          </div>
          <div class="stat">
            <span class="stat-k s-pending"><i />{{ t('workbench.paper.coveredDocsShort') }}</span>
            <span class="stat-v">{{ planStats.covered }}<small>{{ t('workbench.paper.unitDoc') }}</small></span>
          </div>
          <div class="stat">
            <span class="stat-k s-star"><i />{{ t('workbench.paper.failedRuns') }}</span>
            <span class="stat-v">{{ planStats.failed }}<small>{{ t('workbench.paper.unitTimes') }}</small></span>
          </div>
        </div>
      </section>

      <!-- 工具条：方案 / 最近生成 切换，右侧新建 -->
      <div class="paper-toolbar">
        <div
          class="seg seg--text"
          :class="{ 'is-recent': plansTab === 'history' }"
          role="tablist"
          :aria-label="t('workbench.summaries.plans')"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="plansTab === 'plans'"
            :class="{ 'is-on': plansTab === 'plans' }"
            @click="plansTab = 'plans'"
          >
            {{ t('workbench.summaries.plans') }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="plansTab === 'history'"
            :class="{ 'is-on': plansTab === 'history' }"
            @click="plansTab = 'history'"
          >
            {{ t('workbench.summaries.recent') }}
          </button>
        </div>
        <span class="spacer" />
        <span class="meta">
          {{ t('workbench.paper.planMeta', { plans: plans.length, runs: runs.length }) }}
        </span>
        <button v-if="plansTab === 'plans'" class="sum-btn primary" @click="openCreate">
          <t-icon name="add" size="14px" />{{ t('workbench.summaries.newPlan') }}
        </button>
      </div>

      <template v-if="plansTab === 'plans'">
        <div class="plan-grid">
          <article v-for="plan in plans" :key="plan.id" class="plan-card">
            <div class="plan-top">
              <div class="plan-glyph">{{ rangeGlyph(plan.default_range) }}</div>
              <div class="plan-copy">
                <h3>{{ plan.name }}</h3>
                <p>{{ plan.instruction || plan.template_name || plan.name }}</p>
              </div>
            </div>
            <div class="chips">
              <span class="chip tpl">{{ t('workbench.summaries.template') }} · {{ plan.template_name || '—' }}</span>
              <span class="chip">{{ rangeLabel(plan.default_range) }}</span>
              <template v-if="plan.tag_ids?.length">
                <span v-for="id in plan.tag_ids.slice(0, 2)" :key="id" class="chip tag">
                  {{ tagName(id) }}
                </span>
              </template>
              <span v-else class="chip">{{ t('workbench.summaries.noTags') }}</span>
            </div>
            <div class="plan-meta">
              {{ modelLabel(plan.model_id) }} · {{ languageLabel(plan.output_language) }} ·
              {{ plan.tag_mode === 'all' ? t('workbench.summaries.tagAll') : t('workbench.summaries.tagAny') }}
            </div>
            <div class="plan-actions">
              <button class="sum-btn sm" @click="openEdit(plan)">{{ t('workbench.summaries.editPlan') }}</button>
              <button class="sum-btn primary sm" @click="goScope(plan)">
                {{ t('workbench.summaries.generate') }}
              </button>
            </div>
          </article>

          <article class="plan-card new" @click="openCreate">
            <t-icon name="add" size="22px" />
            <span>{{ t('workbench.summaries.newPlanCard') }}</span>
          </article>
        </div>
      </template>

      <template v-else>
        <div v-if="!runs.length" class="empty-block">{{ t('workbench.summaries.noHistory') }}</div>
        <div v-else class="history-list">
          <button v-for="run in runs" :key="run.id" class="hist-row" @click="openRun(run.id)">
            <span class="hist-title">{{ run.title || run.plan_name }}</span>
            <span class="status" :class="run.status">{{ statusLabel(run.status) }} · {{ t('workbench.summaries.docsUsed', { n: run.docs_used }) }}</span>
            <span class="hist-time">{{ formatTime(run.created_at) }}</span>
          </button>
        </div>
      </template>
    </template>

    <!-- ================= 界面二：范围确认 ================= -->
    <template v-else-if="screen === 'scope' && currentPlan">
      <div class="steps">
        <div class="step done"><i>1</i>{{ t('workbench.summaries.steps.plan') }}</div>
        <div class="step-line" />
        <div class="step active"><i>2</i>{{ t('workbench.summaries.steps.scope') }}</div>
        <div class="step-line" />
        <div class="step"><i>3</i>{{ t('workbench.summaries.steps.result') }}</div>
      </div>

      <div class="page-head">
        <div>
          <h1>{{ currentPlan.name }}</h1>
          <p>{{ t('workbench.summaries.scope.hint') }}</p>
        </div>
      </div>

      <div class="panel">
        <div class="panel-head">
          <span>{{ t('workbench.summaries.scope.window') }}</span>
          <button class="link-btn" @click="resetScope">{{ t('workbench.summaries.scope.reset') }}</button>
        </div>
        <div class="panel-body filter-grid">
          <!-- 首行：时区 / 日期口径 / 匹配方式 -->
          <div class="field">
            <label>{{ t('workbench.summaries.scope.timezone') }}</label>
            <div class="readonly">{{ timezone }}（{{ t('workbench.summaries.scope.local') }}）</div>
          </div>
          <div class="field">
            <label>{{ t('workbench.summaries.dateField') }}</label>
            <select v-model="dateField" @change="loadPreview">
              <option value="updated_at">{{ t('workbench.summaries.updatedAt') }}</option>
              <option value="created_at">{{ t('workbench.summaries.createdAt') }}</option>
            </select>
          </div>
          <div class="field">
            <label>{{ t('workbench.summaries.scope.matchMode') }}</label>
            <div class="seg">
              <button :class="{ on: scopeTagMode === 'any' }" @click="setScopeTagMode('any')">
                {{ t('workbench.summaries.tagAny') }}
              </button>
              <button :class="{ on: scopeTagMode === 'all' }" @click="setScopeTagMode('all')">
                {{ t('workbench.summaries.tagAll') }}
              </button>
            </div>
          </div>

          <!-- 标签条件单独一行 -->
          <div class="field span3">
            <label>{{ t('workbench.summaries.tags') }}</label>
            <div class="tag-picker">
              <button
                v-for="tag in tags"
                :key="tag.id"
                class="tag-opt"
                :class="{ on: scopeTagIds.includes(tag.id) }"
                @click="toggleScopeTag(tag.id)"
              >
                {{ tag.name }}
              </button>
              <span v-if="!tags.length" class="muted">{{ t('workbench.summaries.noTags') }}</span>
            </div>
          </div>

          <!-- 时间窗口单独一行；自定义日期紧挨其右侧 -->
          <div class="field span3">
            <label>{{ t('workbench.summaries.scope.window') }}</label>
            <div class="inline-row">
              <div class="seg">
                <button
                  v-for="kind in (['day', 'week', 'month'] as const)"
                  :key="kind"
                  :class="{ on: rangeKind === kind }"
                  @click="applyRange(kind)"
                >
                  {{ t(`workbench.summaries.range.${kind}`) }}
                </button>
                <button :class="{ on: rangeKind === 'custom' }" @click="rangeKind = 'custom'">
                  {{ t('workbench.summaries.scope.custom') }}
                </button>
              </div>
              <div v-if="rangeKind === 'custom'" class="custom-range-row">
                <input v-model="from" type="date" @change="loadPreview" />
                <span>~</span>
                <input v-model="to" type="date" @change="loadPreview" />
              </div>
            </div>
          </div>
        </div>
      </div>

      <div class="panel">
        <div class="panel-head">
          <span>{{ t('workbench.summaries.scope.list') }}</span>
          <span class="muted">{{ t('workbench.summaries.scope.sortHint') }}</span>
        </div>
        <div v-if="preview" class="stats">
          <div class="stat"><b>{{ preview.total }}</b><span>{{ t('workbench.summaries.scope.stats.hit') }}</span></div>
          <div class="stat"><b>{{ selectedIds.size }}</b><span>{{ t('workbench.summaries.scope.stats.selected') }}</span></div>
          <div class="stat"><b>{{ estimatedChars }}</b><span>{{ t('workbench.summaries.scope.stats.estimated') }}</span></div>
          <div class="stat warn"><b>{{ preview.skipped }}</b><span>{{ t('workbench.summaries.scope.stats.skipped') }}</span></div>
        </div>
        <div v-if="previewing" class="empty-block">{{ t('workbench.summaries.previewing') }}</div>
        <div v-else-if="!preview || !preview.items.length" class="empty-block">{{ t('workbench.summaries.emptyPreview') }}</div>
        <div v-else class="doc-table-wrap">
          <table class="doc-table">
            <thead>
              <tr>
                <th style="width: 38px" />
                <th>{{ t('workbench.summaries.scope.table.doc') }}</th>
                <th style="width: 160px">{{ t('workbench.summaries.scope.table.tags') }}</th>
                <th style="width: 110px">{{ t('workbench.summaries.scope.table.updated') }}</th>
                <th style="width: 70px; text-align: right">{{ t('workbench.summaries.scope.table.chars') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in preview.items" :key="item.id" :class="{ disabled: !item.chars }">
                <td>
                  <input
                    type="checkbox"
                    :checked="selectedIds.has(item.id)"
                    :disabled="!item.chars"
                    @change="toggleItem(item.id)"
                  />
                </td>
                <td>
                  <div class="doc-title">
                    <t-icon name="file" size="15px" />
                    <span>{{ item.title || t('workbench.summaries.untitled') }}</span>
                    <em v-if="!item.chars" class="skip-tag">{{ t('workbench.summaries.scope.emptyText') }}</em>
                  </div>
                </td>
                <td>
                  <span v-for="name in item.tag_names || []" :key="name" class="mini-tag">{{ name }}</span>
                  <span v-if="!item.tag_names?.length" class="muted">—</span>
                </td>
                <td class="muted">{{ formatTime(item.updated_at) }}</td>
                <td class="num">{{ item.chars }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="preview && (preview.skipped > 0 || preview.excluded_by_tag > 0)" class="skip-banner">
          <t-icon name="info-circle" size="15px" />
          <span>
            {{ t('workbench.summaries.scope.skipBanner', { skipped: preview.skipped, excluded: preview.excluded_by_tag }) }}
          </span>
          <button v-if="preview.excluded_by_tag > 0" class="link-btn" @click="includeProducts">
            {{ t('workbench.summaries.scope.includeBack') }}
          </button>
        </div>
        <div class="scope-foot">
          <span class="muted">{{ t('workbench.summaries.scope.limitHint') }}</span>
          <span class="spacer" />
          <button class="sum-btn" @click="backToPlans">{{ t('workbench.summaries.scope.cancel') }}</button>
          <button class="sum-btn primary" :disabled="running || !selectedIds.size" @click="startRun">
            <t-icon name="star" size="14px" />
            {{ t('workbench.summaries.startGenerate') }}
          </button>
        </div>
      </div>
    </template>

    <!-- ================= 界面三：结果页 ================= -->
    <template v-else-if="screen === 'result'">
      <div class="result-head">
        <button class="back-btn" :title="t('workbench.summaries.result.back')" @click="backToPlans">
          <t-icon name="chevron-left" size="16px" />
        </button>
        <div class="result-title">
          <h2>{{ resultTitle }}</h2>
          <div class="meta">
            <span class="status" :class="resultStatus">{{ statusLabel(resultStatus) }}</span>
            <span>{{ t('workbench.summaries.result.coveredDocs', { n: resultDocsUsed }) }}</span>
            <span>{{ resultModelLabel }}</span>
          </div>
        </div>
        <div class="result-actions">
          <button class="sum-btn sm" :disabled="!output" @click="copyOutput">
            {{ t('workbench.summaries.copy') }}
          </button>
          <button class="sum-btn sm" :disabled="!output" @click="exportOutput('markdown')">
            {{ t('workbench.summaries.exportMd') }}
          </button>
          <button class="sum-btn sm" :disabled="!output" @click="exportOutput('docx')">
            {{ t('workbench.summaries.exportDocx') }}
          </button>
          <button class="sum-btn sm" :disabled="!output" @click="printOutput">
            {{ t('workbench.summaries.print') }}
          </button>
          <button class="sum-btn primary sm" :disabled="!output || savingDoc" @click="saveAsDoc">
            {{ savingDoc ? t('workbench.summaries.savingDoc') : t('workbench.summaries.saveAsDoc') }}
          </button>
        </div>
      </div>

      <div class="result-layout">
        <article class="panel doc-body">
          <div v-if="output" class="md-body" v-html="renderedOutput" />
          <div v-else class="empty-block">{{ t('workbench.summaries.waitingOutput') }}</div>
        </article>

        <aside class="result-side">
          <div class="panel side-card">
            <h4>{{ t('workbench.summaries.result.info') }}</h4>
            <div class="kv"><span>{{ t('workbench.summaries.result.plan') }}</span><b>{{ resultPlanName || '—' }}</b></div>
            <div class="kv"><span>{{ t('workbench.summaries.result.template') }}</span><b>{{ resultTemplateName || '—' }}</b></div>
            <div class="kv"><span>{{ t('workbench.summaries.result.window') }}</span><b>{{ resultRange }}</b></div>
            <div class="kv"><span>{{ t('workbench.summaries.result.dateField') }}</span><b>{{ resultDateFieldLabel }}</b></div>
            <div class="kv"><span>{{ t('workbench.summaries.result.tags') }}</span><b>{{ resultTagLabel }}</b></div>
            <div class="kv"><span>{{ t('workbench.summaries.result.model') }}</span><b>{{ resultModelLabel }}</b></div>
            <div class="kv"><span>{{ t('workbench.summaries.result.language') }}</span><b>{{ resultLanguageLabel }}</b></div>
            <div class="kv"><span>{{ t('workbench.summaries.result.status') }}</span><b>{{ statusLabel(resultStatus) }}</b></div>
          </div>

          <div class="panel side-card covered-card">
            <h4>
              {{ t('workbench.summaries.result.covered') }}
              <span class="muted">{{ resultDocsUsed }}</span>
            </h4>
            <ul v-if="lastRunDocs.length" class="side-list">
              <li v-for="doc in lastRunDocs" :key="doc.id">
                <t-icon name="file" size="13px" />
                <span class="name">{{ doc.title || t('workbench.summaries.untitled') }}</span>
              </li>
            </ul>
            <p v-else class="muted side-note">
              {{ t('workbench.summaries.result.noDocs') }}
            </p>
            <p v-if="preview && preview.skipped" class="side-note muted">
              {{ t('workbench.summaries.scope.skipBanner', { skipped: preview.skipped, excluded: preview.excluded_by_tag }) }}
            </p>
          </div>
        </aside>
      </div>
    </template>

    <!-- ================= 生成中浮层 ================= -->
    <div v-if="running" class="gen-mask">
      <div class="gen-card">
        <div class="gen-ring" />
        <h4>{{ t('workbench.summaries.generatingTitle', { name: currentPlan?.name || '' }) }}</h4>
        <p>{{ progressText || t('workbench.summaries.waitingOutput') }}</p>
        <div class="gen-bar"><i :style="{ width: `${progressPercent}%` }" /></div>
        <button class="link-btn" @click="cancelRun">{{ t('workbench.summaries.cancel') }}</button>
      </div>
    </div>

    <!-- ================= 方案编辑抽屉 ================= -->
    <div v-if="editorOpen" class="drawer-mask" @click.self="closeEditor">
      <div class="drawer">
        <div class="drawer-head">
          <h3>{{ editingId ? t('workbench.summaries.editPlan') : t('workbench.summaries.newPlan') }}</h3>
          <button class="icon-btn" @click="closeEditor"><t-icon name="close" size="16px" /></button>
        </div>
        <div class="drawer-body">
          <label class="field">
            <span>{{ t('workbench.summaries.name') }}</span>
            <input v-model.trim="form.name" :placeholder="t('workbench.summaries.namePlaceholder')" />
          </label>

          <div class="field">
            <span>{{ t('workbench.summaries.templateSource') }}</span>
            <div class="seg">
              <button :class="{ on: form.template_source === 'builtin' }" @click="form.template_source = 'builtin'">
                {{ t('workbench.summaries.builtinTemplate') }}
              </button>
              <button :class="{ on: form.template_source === 'user' }" @click="form.template_source = 'user'">
                {{ t('workbench.summaries.userTemplate') }}
              </button>
            </div>
          </div>

          <label v-if="form.template_source === 'builtin'" class="field">
            <span>{{ t('workbench.summaries.template') }}</span>
            <select v-model="builtinKey">
              <option v-if="!builtinKey" value="">{{ t('workbench.summaries.currentTemplate') }}</option>
              <option v-for="option in builtinOptions" :key="option.key" :value="option.key">
                {{ option.label }}
              </option>
            </select>
            <i class="hint">{{ t('workbench.summaries.templateHint') }}</i>
          </label>

          <label v-else class="field">
            <span>{{ t('workbench.summaries.template') }}</span>
            <select v-model="form.template_id">
              <option value="">{{ t('workbench.summaries.selectTemplate') }}</option>
              <option v-for="tpl in userTemplates" :key="tpl.id" :value="tpl.id">{{ tpl.name }}</option>
            </select>
            <i class="hint">{{ t('workbench.summaries.templateHint') }}</i>
          </label>

          <div class="field">
            <span>{{ t('workbench.summaries.defaultRange') }}</span>
            <div class="seg">
              <button
                v-for="kind in (['day', 'week', 'month'] as const)"
                :key="kind"
                :class="{ on: form.default_range === kind }"
                @click="form.default_range = kind"
              >
                {{ t(`workbench.summaries.range.${kind}`) }}
              </button>
            </div>
          </div>

          <div class="field">
            <span>{{ t('workbench.summaries.tags') }}</span>
            <div class="tag-picker">
              <button
                v-for="tag in tags"
                :key="tag.id"
                class="tag-opt"
                :class="{ on: form.tag_ids.includes(tag.id) }"
                @click="toggleFormTag(tag.id)"
              >
                {{ tag.name }}
              </button>
              <span v-if="!tags.length" class="muted">{{ t('workbench.summaries.noTags') }}</span>
            </div>
            <i class="hint">{{ t('workbench.summaries.tagExcludeHint') }}</i>
          </div>

          <div class="field">
            <span>{{ t('workbench.summaries.scope.matchMode') }}</span>
            <div class="seg">
              <button :class="{ on: form.tag_mode === 'any' }" @click="form.tag_mode = 'any'">
                {{ t('workbench.summaries.tagAny') }}
              </button>
              <button :class="{ on: form.tag_mode === 'all' }" @click="form.tag_mode = 'all'">
                {{ t('workbench.summaries.tagAll') }}
              </button>
            </div>
          </div>

          <label class="field">
            <span>{{ t('workbench.summaries.instruction') }}</span>
            <textarea v-model="form.instruction" rows="4" :placeholder="t('workbench.summaries.instructionPlaceholder')" />
            <i class="hint">{{ t('workbench.summaries.instructionHint') }}</i>
          </label>

          <label class="field">
            <span>{{ t('workbench.summaries.outputLanguage') }}</span>
            <select v-model="form.output_language">
              <option value="zh-CN">{{ t('workbench.summaries.langZh') }}</option>
              <option value="en-US">{{ t('workbench.summaries.langEn') }}</option>
            </select>
          </label>

          <label class="field">
            <span>{{ t('workbench.summaries.model') }}</span>
            <select v-model="form.model_id">
              <option value="">{{ t('workbench.summaries.defaultModel') }}</option>
              <option v-for="model in models" :key="model.id" :value="model.id">
                {{ model.display_name || model.name }}
              </option>
            </select>
            <i class="hint">{{ t('workbench.summaries.modelHint') }}</i>
          </label>
        </div>
        <div class="drawer-foot">
          <button v-if="editingId" class="link-btn danger" @click="removePlan">{{ t('workbench.summaries.deletePlan') }}</button>
          <span class="spacer" />
          <button class="sum-btn" @click="closeEditor">{{ t('workbench.summaries.cancelEdit') }}</button>
          <button class="sum-btn primary" :disabled="savingPlan" @click="savePlan">
            {{ savingPlan ? t('workbench.summaries.saving') : t('workbench.summaries.save') }}
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
/**
 * 墨匣「总结」：严格按交互原型拆成三屏。
 *
 *   方案页：方案卡片网格 + 最近生成；
 *   范围页：步骤条、临时范围条件、文档清单与跳过提示；
 *   结果页：正文 + 生成信息 / 覆盖文档侧栏。
 *
 * 生成中用一个浮层展示两阶段进度；取消或失败后进入结果页保留部分内容。
 */
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import {
  createSummaryPlan,
  deleteSummaryPlan,
  getSummaryRun,
  listSummaryPlans,
  listSummaryRuns,
  previewSummary,
  streamSummaryRun,
  SummaryRunError,
  updateSummaryPlan,
} from '@/api/summary'
import { listWorkbenchTags, listWorkbenchTemplates, setWorkbenchItemTags, createWorkbenchTag } from '@/api/workbench'
import { listModels, type ModelConfig } from '@/api/model'
import { TEMPLATE_DOCS, templateLinesToMarkdown } from '@/workbench/templates/template-docs'
import { markdownToPrintHtml, printMarkdown } from '@/workbench/insight-print'
import { buildDocumentExport, type DocExportFormat } from '@/workbench/export/export-doc'
import { saveMarkdownAsWorkbenchDoc } from '@/workbench/insight-export'
import type { WorkbenchTag, WorkbenchTemplateSummary } from '@/types/workbench'
import type {
  SummaryDateField,
  SummaryPlan,
  SummaryPlanPayload,
  SummaryPreviewItem,
  SummaryPreviewResult,
  SummaryRange,
  SummaryRun,
  SummaryRunStatus,
  SummaryRunSummary,
  SummaryTagMode,
} from '@/types/workbench-summary'

const { t } = useI18n()

type Screen = 'plans' | 'scope' | 'result'
type RangeKind = SummaryRange | 'custom'

const screen = ref<Screen>('plans')
/** 方案页顶部 tab：方案卡片 / 最近生成 */
const plansTab = ref<'plans' | 'history'>('plans')
const loading = ref(false)
const plans = ref<SummaryPlan[]>([])
const runs = ref<SummaryRunSummary[]>([])
const currentPlan = ref<SummaryPlan | null>(null)
const activeRun = ref<SummaryRun | SummaryRunSummary | null>(null)
const tags = ref<WorkbenchTag[]>([])
const userTemplates = ref<WorkbenchTemplateSummary[]>([])
const models = ref<ModelConfig[]>([])

/** 简报右上角日期：与最近 / 模板页同一格式（YYYY / MM / DD）。 */
const todayText = computed(() => {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()} / ${pad(now.getMonth() + 1)} / ${pad(now.getDate())}`
})

/** 简报四格汇总：覆盖文档与失败次数都来自「最近生成」列表，不额外请求。 */
const planStats = computed(() => {
  const covered = runs.value.reduce((sum, run) => sum + (run.docs_used ?? 0), 0)
  const failed = runs.value.filter(
    (run) => run.status === 'failed' || run.status === 'cancelled',
  ).length
  return { covered, failed }
})

const dateField = ref<SummaryDateField>('updated_at')
const rangeKind = ref<RangeKind>('week')
const from = ref('')
const to = ref('')
const timezone = computed(() => Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai')

const scopeTagIds = ref<string[]>([])
const scopeTagMode = ref<SummaryTagMode>('any')
const includeSummaryTag = ref(false)

const preview = ref<SummaryPreviewResult | null>(null)
const previewing = ref(false)
const selectedIds = ref<Set<string>>(new Set())
const lastRunDocs = ref<SummaryPreviewItem[]>([])

const running = ref(false)
const progressText = ref('')
const progressPercent = ref(0)
const output = ref('')
const activeController = ref<AbortController | null>(null)
const savingDoc = ref(false)

const editorOpen = ref(false)
const editingId = ref('')
const savingPlan = ref(false)
const builtinKey = ref('weekly-report')
const form = reactive<SummaryPlanPayload>({
  name: '',
  template_source: 'builtin',
  template_id: '',
  template_name: '',
  template_text: '',
  date_field: 'updated_at',
  default_range: 'week',
  tag_mode: 'any',
  tag_ids: [],
  instruction: '',
  output_language: 'zh-CN',
  model_id: '',
})

const renderedOutput = computed(() => markdownToPrintHtml(output.value))
const builtinOptions = computed(() => {
  const labels: Record<string, string> = {
    'weekly-report': t('workbench.summaries.builtin.weeklyReport'),
    'weekly-plan': t('workbench.summaries.builtin.weeklyPlan'),
    'meeting-notes': t('workbench.summaries.builtin.meetingNotes'),
    'project-brief': t('workbench.summaries.builtin.projectBrief'),
    okr: t('workbench.summaries.builtin.okr'),
    'reading-notes': t('workbench.summaries.builtin.readingNotes'),
    'interview-notes': t('workbench.summaries.builtin.interviewNotes'),
    'article-draft': t('workbench.summaries.builtin.articleDraft'),
    retrospective: t('workbench.summaries.builtin.retrospective'),
    'year-end-report': t('workbench.summaries.builtin.yearEndReport'),
    'movie-notes': t('workbench.summaries.builtin.movieNotes'),
    'daily-journal': t('workbench.summaries.builtin.dailyJournal'),
    'character-profile': t('workbench.summaries.builtin.characterProfile'),
    'prose-outline': t('workbench.summaries.builtin.proseOutline'),
    'ai-comic-outline': t('workbench.summaries.builtin.aiComicOutline'),
  }
  return Object.keys(TEMPLATE_DOCS).map((key) => ({ key, label: labels[key] ?? key }))
})

const estimatedChars = computed(() => {
  if (!preview.value) return '0'
  let total = 0
  for (const item of preview.value.items) {
    if (selectedIds.value.has(item.id)) total += Math.min(item.chars, 8000)
  }
  return (total / 10000).toFixed(1)
})

const resultTitle = computed(() => activeRun.value?.title || '')
const resultStatus = computed<SummaryRunStatus>(() => activeRun.value?.status || 'done')
const resultDocsUsed = computed(() => activeRun.value?.docs_used ?? lastRunDocs.value.length)
const resultPlanName = computed(() => activeRun.value?.plan_name || currentPlan.value?.name || '')
const resultTemplateName = computed(() => {
  const plan = planOfActiveRun()
  return plan?.template_name || ''
})
const resultRange = computed(() => {
  const run = activeRun.value
  if (run?.range_start && run?.range_end) return `${run.range_start} ~ ${run.range_end}`
  if (preview.value) return `${preview.value.range_start} ~ ${preview.value.range_end}`
  return ''
})
const resultDateFieldLabel = computed(() =>
  (activeRun.value?.date_field || dateField.value) === 'created_at'
    ? t('workbench.summaries.createdAt')
    : t('workbench.summaries.updatedAt'),
)
const resultTagLabel = computed(() => {
  const plan = planOfActiveRun()
  if (!plan) return '—'
  const names = (plan.tag_ids || []).map(tagName).filter(Boolean)
  return names.length ? `${names.join(' / ')} · ${plan.tag_mode === 'all' ? t('workbench.summaries.tagAll') : t('workbench.summaries.tagAny')}` : '—'
})
const resultLanguageLabel = computed(() => languageLabel(planOfActiveRun()?.output_language || ''))
const resultModelLabel = computed(() => {
  const plan = planOfActiveRun()
  return modelLabel(activeRun.value?.model_id || plan?.model_id || '')
})

onMounted(() => {
  void loadAll()
})

async function loadAll() {
  loading.value = true
  try {
    const [planList, tagList, templateList, modelList] = await Promise.all([
      listSummaryPlans(),
      listWorkbenchTags().catch(() => []),
      listWorkbenchTemplates().catch(() => []),
      listModels('KnowledgeQA').catch(() => [] as ModelConfig[]),
    ])
    plans.value = planList
    tags.value = tagList
    userTemplates.value = templateList
    models.value = modelList
    await loadRuns()
  } catch {
    MessagePlugin.error(t('workbench.summaries.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function loadRuns() {
  runs.value = await listSummaryRuns(100)
}

/** 从方案页进入范围页：带入方案默认值并自动预览。 */
async function goScope(plan: SummaryPlan) {
  currentPlan.value = plan
  dateField.value = plan.date_field
  scopeTagIds.value = [...(plan.tag_ids || [])]
  scopeTagMode.value = plan.tag_mode
  includeSummaryTag.value = false
  applyRange(plan.default_range)
  screen.value = 'scope'
  await loadPreview()
}

function applyRange(kind: SummaryRange) {
  rangeKind.value = kind
  const today = new Date()
  const start = new Date(today)
  const end = new Date(today)
  if (kind === 'week') {
    const offset = (today.getDay() + 6) % 7
    start.setDate(today.getDate() - offset)
    end.setDate(start.getDate() + 6)
  } else if (kind === 'month') {
    start.setDate(1)
    end.setMonth(start.getMonth() + 1, 0)
  }
  from.value = formatDate(start)
  to.value = formatDate(end)
  void loadPreview()
}

function formatDate(date: Date): string {
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${date.getFullYear()}-${month}-${day}`
}

function resetScope() {
  const plan = currentPlan.value
  if (!plan) return
  dateField.value = plan.date_field
  scopeTagIds.value = [...(plan.tag_ids || [])]
  scopeTagMode.value = plan.tag_mode
  includeSummaryTag.value = false
  applyRange(plan.default_range)
}

function toggleScopeTag(id: string) {
  const index = scopeTagIds.value.indexOf(id)
  if (index >= 0) scopeTagIds.value.splice(index, 1)
  else scopeTagIds.value.push(id)
  void loadPreview()
}

function setScopeTagMode(mode: SummaryTagMode) {
  scopeTagMode.value = mode
  void loadPreview()
}

/** 把带「总结」标签的产物加回范围（原型里的“加回产物”）。 */
function includeProducts() {
  includeSummaryTag.value = true
  void loadPreview()
}

async function loadPreview() {
  if (!currentPlan.value) return
  if (!from.value || !to.value) {
    MessagePlugin.warning(t('workbench.summaries.rangeRequired'))
    return
  }
  previewing.value = true
  try {
    const result = await previewSummary({
      plan_id: currentPlan.value.id,
      date_field: dateField.value,
      from: from.value,
      to: to.value,
      timezone: timezone.value,
      tag_ids: scopeTagIds.value,
      tag_mode: scopeTagMode.value,
      include_summary_tag: includeSummaryTag.value,
    })
    preview.value = result
    selectedIds.value = new Set(result.items.filter((item) => item.chars > 0).map((item) => item.id))
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('workbench.summaries.previewFailed'))
  } finally {
    previewing.value = false
  }
}

function toggleItem(id: string) {
  const next = new Set(selectedIds.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  selectedIds.value = next
}

async function startRun() {
  if (!currentPlan.value || running.value) return
  const plan = currentPlan.value
  if (plan.template_missing) {
    MessagePlugin.warning(t('workbench.summaries.templateMissingHint'))
    return
  }
  lastRunDocs.value = (preview.value?.items ?? []).filter((item) => selectedIds.value.has(item.id))
  output.value = ''
  progressText.value = ''
  progressPercent.value = 0
  running.value = true
  activeRun.value = null
  const controller = new AbortController()
  activeController.value = controller
  const localTitle = `${plan.name} · ${from.value} ~ ${to.value}`
  let localStatus: SummaryRunStatus = 'partial'
  try {
    const result = await streamSummaryRun(
      {
        plan_id: plan.id,
        title: '',
        date_field: dateField.value,
        from: from.value,
        to: to.value,
        timezone: timezone.value,
        item_ids: Array.from(selectedIds.value),
      },
      {
        onProgress: (progress) => {
          progressText.value = progress.message
          if (progress.stage === 'compress') {
            progressPercent.value = progress.total
              ? Math.min(60, Math.round((progress.done / progress.total) * 60))
              : 5
          } else {
            progressPercent.value = 85
          }
        },
        onDelta: (text) => {
          output.value += text
          progressPercent.value = 92
        },
      },
      controller.signal,
    )
    progressPercent.value = 100
    localStatus = 'done'
    await loadRuns()
    if (result.runId) {
      const run = await getSummaryRun(result.runId).catch(() => null)
      if (run) activeRun.value = run
      if (run?.content) output.value = run.content
    }
  } catch (error: any) {
    if (error?.name === 'AbortError') {
      localStatus = 'cancelled'
      MessagePlugin.info(t('workbench.summaries.runCancelled'))
    } else if (error instanceof SummaryRunError) {
      localStatus = 'partial'
      MessagePlugin.error(error.message)
      await loadRuns().catch(() => undefined)
    } else {
      localStatus = 'partial'
      MessagePlugin.error(error?.message || t('workbench.summaries.runFailed'))
    }
  } finally {
    running.value = false
    activeController.value = null
    if (!activeRun.value) {
      activeRun.value = {
        id: '',
        plan_id: plan.id,
        plan_name: plan.name,
        title: localTitle,
        status: localStatus,
        message: progressText.value,
        error: '',
        date_field: dateField.value,
        range_start: from.value,
        range_end: to.value,
        docs_total: preview.value?.total ?? 0,
        docs_used: lastRunDocs.value.length,
        model_id: plan.model_id,
        created_at: new Date().toISOString(),
        finished_at: new Date().toISOString(),
      }
    }
    screen.value = 'result'
  }
}

function cancelRun() {
  activeController.value?.abort()
}

function backToPlans() {
  if (running.value) return
  screen.value = 'plans'
  activeRun.value = null
  output.value = ''
  void loadRuns()
}

async function openRun(id: string) {
  try {
    const run = await getSummaryRun(id)
    activeRun.value = run
    currentPlan.value = plans.value.find((plan) => plan.id === run.plan_id) ?? null
    lastRunDocs.value = []
    output.value = run.content
    screen.value = 'result'
  } catch {
    MessagePlugin.error(t('workbench.summaries.loadRunFailed'))
  }
}

function statusLabel(status: SummaryRunStatus): string {
  return t(`workbench.summaries.status.${status}`)
}

function planOfActiveRun(): SummaryPlan | null {
  const planID = activeRun.value?.plan_id
  if (!planID) return currentPlan.value
  return plans.value.find((plan) => plan.id === planID) ?? currentPlan.value
}

async function copyOutput() {
  if (!output.value) return
  try {
    await navigator.clipboard.writeText(output.value)
    MessagePlugin.success(t('workbench.summaries.copied'))
  } catch {
    MessagePlugin.error(t('workbench.summaries.copyFailed'))
  }
}

async function exportOutput(format: DocExportFormat) {
  if (!output.value) return
  const title = resultTitle.value || t('workbench.summaries.outputTitle')
  const result = await buildDocumentExport(format, { title, markdown: output.value })
  const url = URL.createObjectURL(result.blob)
  const link = document.createElement('a')
  link.href = url
  link.download = result.fileName
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}

function printOutput() {
  if (output.value) printMarkdown(resultTitle.value || t('workbench.summaries.outputTitle'), output.value)
}

/** 存为墨匣文档，并自动打普通标签「总结」，方便后续筛选产物。 */
async function saveAsDoc() {
  if (!output.value || savingDoc.value) return
  savingDoc.value = true
  try {
    const saved = await saveMarkdownAsWorkbenchDoc({
      title: resultTitle.value || t('workbench.summaries.outputTitle'),
      markdown: output.value,
    })
    let tag = tags.value.find((row) => row.name === '总结')
    if (!tag) {
      tag = await createWorkbenchTag({ name: '总结' })
      tags.value = [...tags.value, tag]
    }
    if (tag) await setWorkbenchItemTags(saved.itemId, [tag.id])
    MessagePlugin.success(t('workbench.summaries.savedAsDoc', { title: saved.title }))
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('workbench.summaries.saveDocFailed'))
  } finally {
    savingDoc.value = false
  }
}

function openCreate() {
  editingId.value = ''
  builtinKey.value = 'weekly-report'
  Object.assign(form, {
    name: '',
    template_source: 'builtin',
    template_id: '',
    template_name: '',
    template_text: '',
    date_field: 'updated_at',
    default_range: 'week',
    tag_mode: 'any',
    tag_ids: [],
    instruction: '',
    output_language: 'zh-CN',
    model_id: '',
  })
  editorOpen.value = true
}

function openEdit(plan: SummaryPlan) {
  currentPlan.value = plan
  editingId.value = plan.id
  builtinKey.value = findBuiltinKey(plan.template_text)
  Object.assign(form, {
    name: plan.name,
    template_source: plan.template_source,
    template_id: plan.template_id ?? '',
    template_name: plan.template_name,
    template_text: plan.template_text,
    date_field: plan.date_field,
    default_range: plan.default_range,
    tag_mode: plan.tag_mode,
    tag_ids: [...(plan.tag_ids || [])],
    instruction: plan.instruction,
    output_language: plan.output_language,
    model_id: plan.model_id,
  })
  editorOpen.value = true
}

function findBuiltinKey(text: string): string {
  for (const [key, lines] of Object.entries(TEMPLATE_DOCS)) {
    if (templateLinesToMarkdown(lines) === text) return key
  }
  return ''
}

function closeEditor() {
  if (savingPlan.value) return
  editorOpen.value = false
}

function toggleFormTag(id: string) {
  const index = form.tag_ids.indexOf(id)
  if (index >= 0) form.tag_ids.splice(index, 1)
  else form.tag_ids.push(id)
}

async function savePlan() {
  if (!form.name.trim()) {
    MessagePlugin.warning(t('workbench.summaries.nameRequired'))
    return
  }
  const payload: SummaryPlanPayload = { ...form, tag_ids: [...form.tag_ids] }
  if (payload.template_source === 'builtin') {
    if (builtinKey.value) {
      const lines = TEMPLATE_DOCS[builtinKey.value]
      if (!lines) {
        MessagePlugin.warning(t('workbench.summaries.templateRequired'))
        return
      }
      payload.template_id = undefined
      payload.template_name = builtinOptions.value.find((row) => row.key === builtinKey.value)?.label ?? ''
      payload.template_text = templateLinesToMarkdown(lines)
    } else if (!payload.template_text?.trim()) {
      MessagePlugin.warning(t('workbench.summaries.templateRequired'))
      return
    }
  } else if (!payload.template_id) {
    MessagePlugin.warning(t('workbench.summaries.templateRequired'))
    return
  }
  savingPlan.value = true
  try {
    const saved = editingId.value
      ? await updateSummaryPlan(editingId.value, payload)
      : await createSummaryPlan(payload)
    MessagePlugin.success(t('workbench.summaries.planSaved'))
    editorOpen.value = false
    plans.value = await listSummaryPlans()
    currentPlan.value = plans.value.find((row) => row.id === saved.id) ?? saved
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('workbench.summaries.planSaveFailed'))
  } finally {
    savingPlan.value = false
  }
}

function removePlan() {
  const plan = currentPlan.value
  if (!plan) return
  const dialog = DialogPlugin.confirm({
    header: t('workbench.summaries.deleteTitle'),
    body: t('workbench.summaries.deleteBody', { name: plan.name }),
    theme: 'warning',
    confirmBtn: t('workbench.summaries.delete'),
    onConfirm: async () => {
      try {
        await deleteSummaryPlan(plan.id)
        dialog.hide()
        editorOpen.value = false
        plans.value = plans.value.filter((row) => row.id !== plan.id)
        MessagePlugin.success(t('workbench.summaries.planDeleted'))
      } catch {
        MessagePlugin.error(t('workbench.summaries.planDeleteFailed'))
      }
    },
  })
}

function rangeGlyph(range: SummaryRange): string {
  if (range === 'day') return '日'
  if (range === 'month') return '月'
  return '周'
}

function rangeLabel(range: SummaryRange): string {
  if (range === 'day') return t('workbench.summaries.planRange.day')
  if (range === 'month') return t('workbench.summaries.planRange.month')
  return t('workbench.summaries.planRange.week')
}

function tagName(id: string): string {
  return tags.value.find((tag) => tag.id === id)?.name ?? id
}

function modelLabel(id: string): string {
  if (!id) return t('workbench.summaries.defaultModel')
  return models.value.find((model) => model.id === id)?.display_name || models.value.find((model) => model.id === id)?.name || id
}

function languageLabel(language: string): string {
  if (language === 'en-US') return t('workbench.summaries.langEn')
  return t('workbench.summaries.langZh')
}

function formatTime(value: string): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  const now = new Date()
  const hm = `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
  if (date.toDateString() === now.toDateString()) return `${t('workbench.summaries.today')} ${hm}`
  return `${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')} ${hm}`
}
</script>

<style scoped>
.sum-page { display: flex; flex-direction: column; height: 100%; min-height: 0; overflow-y: auto; padding: 20px 24px 32px; }
.page-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; margin-bottom: 18px; }
.page-head h1 { margin: 0; font-size: 21px; font-weight: 650; color: var(--td-text-color-primary); }
.page-head p { margin: 5px 0 0; font-size: 12.5px; color: var(--td-text-color-placeholder); }
.sum-btn { display: inline-flex; align-items: center; gap: 5px; height: 32px; padding: 0 14px; border: 1px solid var(--td-component-stroke); border-radius: 8px; background: var(--td-bg-color-container); color: var(--td-text-color-primary); font-size: 12.5px; cursor: pointer; }
.sum-btn:hover { border-color: var(--td-brand-color); }
.sum-btn.primary { background: var(--td-brand-color); border-color: var(--td-brand-color); color: #fff; }
.sum-btn.sm { height: 28px; padding: 0 12px; font-size: 12px; }
.sum-btn:disabled { opacity: 0.5; cursor: not-allowed; }

/* ---------- 方案页 ---------- */
.plan-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px; }
.plan-card { display: flex; flex-direction: column; gap: 12px; padding: 16px; border: 1px solid var(--td-component-stroke); border-radius: 12px; background: var(--td-bg-color-container); transition: box-shadow 0.16s ease, border-color 0.16s ease; }
.plan-card:hover { border-color: var(--td-brand-color-3); box-shadow: 0 6px 20px rgba(0, 0, 0, 0.05); }
.plan-card.new { align-items: center; justify-content: center; min-height: 168px; border-style: dashed; color: var(--td-text-color-placeholder); cursor: pointer; font-size: 12.5px; }
.plan-card.new:hover { color: var(--td-brand-color); border-color: var(--td-brand-color-3); }
.plan-top { display: flex; align-items: flex-start; gap: 10px; }
.plan-glyph { width: 32px; height: 32px; flex: none; display: grid; place-items: center; border-radius: 9px; background: var(--td-brand-color-1); color: var(--td-brand-color-7); font-size: 13px; font-weight: 600; }
.plan-copy { min-width: 0; }
.plan-copy h3 { margin: 0; font-size: 14px; font-weight: 600; }
.plan-copy p { margin: 4px 0 0; font-size: 11.5px; line-height: 1.5; color: var(--td-text-color-placeholder); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { padding: 2px 8px; border-radius: 99px; background: var(--td-bg-color-secondarycontainer); font-size: 10.5px; color: var(--td-text-color-secondary); }
.chip.tpl { background: var(--td-brand-color-1); color: var(--td-brand-color-7); }
.chip.tag { background: rgba(0, 168, 112, 0.1); color: #00875a; }
.plan-meta { font-size: 11px; color: var(--td-text-color-placeholder); }
.plan-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: auto; padding-top: 4px; }
.link-btn { border: 0; background: transparent; color: var(--td-brand-color); font-size: 12px; cursor: pointer; padding: 0; }
.link-btn.danger { color: var(--td-error-color); }
.history-list { display: flex; flex-direction: column; border: 1px solid var(--td-component-stroke); border-radius: 10px; overflow: hidden; background: var(--td-bg-color-container); }
.hist-row { display: flex; align-items: center; gap: 12px; width: 100%; padding: 11px 14px; border: 0; border-bottom: 1px solid var(--td-component-stroke); background: transparent; cursor: pointer; text-align: left; }
.hist-row:last-child { border-bottom: 0; }
.hist-row:hover { background: var(--td-bg-color-container-hover); }
.hist-title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12.5px; color: var(--td-text-color-primary); }
.hist-time { font-size: 11px; color: var(--td-text-color-placeholder); }
.status { display: inline-flex; padding: 1px 8px; border-radius: 99px; background: var(--td-bg-color-secondarycontainer); font-size: 10.5px; color: var(--td-text-color-secondary); }
.status.done { color: var(--td-success-color); }
.status.partial, .status.cancelled { color: var(--td-warning-color); }
.status.failed { color: var(--td-error-color); }
.empty-block { padding: 40px 12px; text-align: center; font-size: 12px; color: var(--td-text-color-placeholder); }

/* ---------- 范围页 ---------- */
.steps { display: flex; align-items: center; justify-content: center; gap: 10px; margin-bottom: 18px; }
.step { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--td-text-color-placeholder); }
.step i { width: 18px; height: 18px; display: grid; place-items: center; border-radius: 50%; background: var(--td-bg-color-secondarycontainer); font-style: normal; font-size: 10px; }
.step.active { color: var(--td-brand-color); font-weight: 600; }
.step.active i { background: var(--td-brand-color); color: #fff; }
.step.done { color: var(--td-text-color-secondary); }
.step.done i { background: var(--td-brand-color-2); color: var(--td-brand-color-7); }
.step-line { width: 46px; height: 1px; background: var(--td-component-stroke); }
.panel { border: 1px solid var(--td-component-stroke); border-radius: 12px; background: var(--td-bg-color-container); margin-bottom: 14px; }
.panel-head { display: flex; align-items: center; justify-content: space-between; padding: 12px 16px; border-bottom: 1px solid var(--td-component-stroke); font-size: 12.5px; font-weight: 600; }
.panel-body { padding: 16px; }
.filter-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 14px 18px; }
.field { display: flex; flex-direction: column; gap: 6px; font-size: 11.5px; color: var(--td-text-color-placeholder); }
.field > span, .field label { font-weight: 500; color: var(--td-text-color-secondary); }
.field.span2 { grid-column: span 2; }
.field.span3 { grid-column: span 3; }
.inline-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.field select, .field input, .field textarea { border: 1px solid var(--td-component-stroke); border-radius: 8px; padding: 7px 9px; font-size: 12px; background: var(--td-bg-color-container); color: var(--td-text-color-primary); }
.readonly { padding: 7px 9px; border-radius: 8px; background: var(--td-bg-color-secondarycontainer); font-size: 12px; color: var(--td-text-color-secondary); }
.seg { display: flex; gap: 6px; flex-wrap: wrap; }
/* 文字型单选：单行不折行，抽屉变窄时也不会被压成一字一行 */
.seg button { height: 30px; padding: 0 12px; border: 1px solid var(--td-component-stroke); border-radius: 8px; background: transparent; font-size: 12px; color: var(--td-text-color-secondary); white-space: nowrap; cursor: pointer; transition: border-color 0.16s ease, color 0.16s ease, background 0.16s ease; }
.seg button:hover { border-color: var(--td-brand-color-3); color: var(--td-text-color-primary); }
.seg button.on { border-color: var(--td-brand-color); background: var(--td-brand-color-1); color: var(--td-brand-color-7); font-weight: 500; }
.seg button.on:hover { color: var(--td-brand-color-7); }
.tag-picker { display: flex; flex-wrap: wrap; gap: 6px; }
.tag-opt { height: 26px; padding: 0 11px; border: 1px solid var(--td-component-stroke); border-radius: 99px; background: transparent; font-size: 11.5px; color: var(--td-text-color-secondary); cursor: pointer; }
.tag-opt.on { border-color: var(--td-brand-color); background: var(--td-brand-color-1); color: var(--td-brand-color-7); }
.custom-range-row { display: flex; align-items: center; gap: 8px; }
.custom-range-row input { width: 128px; }
.stats { display: grid; grid-template-columns: repeat(4, 1fr); gap: 1px; background: var(--td-component-stroke); border-bottom: 1px solid var(--td-component-stroke); }
.stat { display: flex; flex-direction: column; gap: 2px; padding: 12px 16px; background: var(--td-bg-color-container); }
.stat b { font-size: 18px; font-weight: 650; color: var(--td-text-color-primary); }
.stat span { font-size: 10.5px; color: var(--td-text-color-placeholder); }
.stat.warn b { color: var(--td-warning-color); }
.doc-table-wrap { max-height: 340px; overflow-y: auto; }
.doc-table { width: 100%; border-collapse: collapse; font-size: 12px; }
.doc-table th { position: sticky; top: 0; z-index: 1; padding: 9px 12px; text-align: left; font-weight: 500; font-size: 10.5px; color: var(--td-text-color-placeholder); background: var(--td-bg-color-container); border-bottom: 1px solid var(--td-component-stroke); }
.doc-table td { padding: 9px 12px; border-bottom: 1px solid var(--td-component-stroke); color: var(--td-text-color-primary); }
.doc-table tr:last-child td { border-bottom: 0; }
.doc-table tr.disabled { opacity: 0.55; }
.doc-table tr:hover td { background: var(--td-bg-color-container-hover); }
.doc-title { display: flex; align-items: center; gap: 7px; min-width: 0; }
.doc-title span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.skip-tag { font-style: normal; padding: 0 6px; border-radius: 99px; background: var(--td-warning-color-1, #fff1e9); color: var(--td-warning-color); font-size: 10px; }
.mini-tag { display: inline-block; margin-right: 4px; padding: 0 7px; border-radius: 99px; background: var(--td-bg-color-secondarycontainer); font-size: 10.5px; color: var(--td-text-color-secondary); }
.num { text-align: right; font-variant-numeric: tabular-nums; }
.skip-banner { display: flex; align-items: center; gap: 7px; margin: 0 16px 12px; padding: 9px 12px; border-radius: 8px; background: var(--td-warning-color-1, #fff7e6); font-size: 11.5px; color: var(--td-warning-color); }
.scope-foot { display: flex; align-items: center; gap: 8px; padding: 12px 16px; border-top: 1px solid var(--td-component-stroke); }
.spacer { flex: 1; }

/* ---------- 结果页 ---------- */
.result-head { display: flex; align-items: flex-start; gap: 12px; margin-bottom: 16px; }
.back-btn { width: 30px; height: 30px; flex: none; display: grid; place-items: center; border: 1px solid var(--td-component-stroke); border-radius: 8px; background: var(--td-bg-color-container); color: var(--td-text-color-secondary); cursor: pointer; }
.result-title { flex: 1; min-width: 0; }
.result-title h2 { margin: 0 0 5px; font-size: 18px; font-weight: 650; }
.result-title .meta { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; font-size: 11.5px; color: var(--td-text-color-placeholder); }
.result-actions { display: flex; flex-wrap: wrap; gap: 6px; justify-content: flex-end; }
.result-layout { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 14px; align-items: start; }
.doc-body { padding: 26px 32px; min-height: 420px; }
.md-body { font-size: 13.5px; line-height: 1.8; color: var(--td-text-color-primary); }
.md-body :deep(h1) { margin: 0 0 8px; font-size: 22px; }
.md-body :deep(h2) { margin: 22px 0 8px; font-size: 16px; }
.md-body :deep(h3) { margin: 16px 0 6px; font-size: 14px; }
.md-body :deep(p) { margin: 6px 0; }
.md-body :deep(ul) { margin: 6px 0; padding-left: 20px; }
.md-body :deep(blockquote) { margin: 8px 0; padding-left: 12px; border-left: 3px solid var(--td-brand-color-3); color: var(--td-text-color-secondary); }
.result-side { display: flex; flex-direction: column; gap: 12px; }
.side-card { padding: 14px 16px; }
.side-card h4 { display: flex; align-items: center; justify-content: space-between; margin: 0 0 10px; font-size: 12.5px; font-weight: 600; }
.kv { display: flex; justify-content: space-between; gap: 12px; padding: 4px 0; font-size: 11.5px; }
.kv span { color: var(--td-text-color-placeholder); flex: none; }
.kv b { font-weight: 500; color: var(--td-text-color-primary); text-align: right; word-break: break-all; }
.covered-card { max-height: 360px; overflow-y: auto; }
.side-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 7px; }
.side-list li { display: flex; align-items: center; gap: 7px; font-size: 11.5px; color: var(--td-text-color-secondary); min-width: 0; }
.side-list .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.side-note { margin: 8px 0 0; font-size: 10.5px; line-height: 1.6; }
.muted { font-size: 11px; color: var(--td-text-color-placeholder); }

/* ---------- 生成浮层 ---------- */
.gen-mask { position: fixed; inset: 0; z-index: 80; display: flex; align-items: center; justify-content: center; background: rgba(15, 20, 17, 0.42); }
.gen-card { width: min(360px, 88vw); padding: 26px 24px 20px; border-radius: 14px; background: var(--td-bg-color-container); box-shadow: 0 24px 60px rgba(0, 0, 0, 0.24); text-align: center; }
.gen-ring { width: 34px; height: 34px; margin: 0 auto 12px; border-radius: 50%; border: 3px solid var(--td-brand-color-2); border-top-color: var(--td-brand-color); animation: sum-spin 0.9s linear infinite; }
@keyframes sum-spin { to { transform: rotate(360deg); } }
.gen-card h4 { margin: 0 0 6px; font-size: 14px; }
.gen-card p { margin: 0 0 12px; font-size: 11.5px; color: var(--td-text-color-placeholder); }
.gen-bar { height: 4px; border-radius: 99px; background: var(--td-bg-color-secondarycontainer); overflow: hidden; margin-bottom: 12px; }
.gen-bar i { display: block; height: 100%; background: var(--td-brand-color); transition: width 0.25s ease; }

/* ---------- 抽屉 ---------- */
.drawer-mask { position: fixed; inset: 0; z-index: 90; display: flex; justify-content: flex-end; background: rgba(15, 20, 17, 0.42); }
.drawer { width: min(460px, 94vw); height: 100%; display: flex; flex-direction: column; background: var(--td-bg-color-container); box-shadow: -18px 0 48px rgba(0, 0, 0, 0.18); }
.drawer-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 18px 20px; border-bottom: 1px solid var(--td-component-stroke); }
.drawer-head h3 { margin: 0; font-size: 15px; }
.icon-btn { border: 0; background: transparent; color: var(--td-text-color-placeholder); cursor: pointer; }
.drawer-body { flex: 1; overflow-y: auto; padding: 18px 20px; display: flex; flex-direction: column; gap: 14px; }
.drawer-foot { display: flex; align-items: center; gap: 8px; padding: 12px 20px; border-top: 1px solid var(--td-component-stroke); }
.hint { font-style: normal; font-size: 10.5px; line-height: 1.5; color: var(--td-text-color-placeholder); }

/* ============ 纸感皮肤：只作用于方案列表（.wb-paper 只在 screen==='plans' 时挂上） ============ */
.sum-page.wb-paper {
  background: var(--sop-paper);
}

/* 简报统计：与最近 / 收藏 / 回声同一套 2×2 拼贴马赛克（覆盖范围页的 4 列统计条） */
.sum-page.wb-paper .stats {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-line);
  overflow: hidden;
}

.sum-page.wb-paper .stat {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;
  padding: 12px 13px 11px;
  background: var(--sop-card);
}

.sum-page.wb-paper .stat.is-on {
  background: var(--sop-moss-tint);
}

/* 范围页的 `.stat span` 会把数字也压成 10.5px，这里按标签 / 数值分别复位 */
.sum-page.wb-paper .stat .stat-k {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.1em;
  color: var(--sop-muted);
  white-space: nowrap;
}

.sum-page.wb-paper .stat .stat-v {
  font-family: var(--sop-mono);
  font-size: var(--app-text-4xl);
  font-weight: 500;
  line-height: 1;
  letter-spacing: normal;
  color: var(--sop-ink);
  font-variant-numeric: tabular-nums;
}

.sum-page.wb-paper .stat .stat-v small {
  margin-left: 3px;
  font-family: var(--app-font-family);
  font-size: var(--app-text-2xs);
  font-weight: 400;
  color: var(--sop-muted);
}

.sum-page.wb-paper .stat--all .stat-v {
  color: var(--sop-moss);
}

.sum-page.wb-paper .chips {
  gap: var(--app-space-2);
  margin-top: var(--app-space-3);
}

.sum-page.wb-paper .chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 22px;
  padding: 0 9px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-pill);
  background: var(--sop-card);
  font-size: var(--app-text-2xs);
  color: var(--sop-ink-2);
}

.sum-page.wb-paper .chip.tpl {
  border-color: color-mix(in srgb, var(--sop-moss) 22%, transparent);
  background: var(--sop-moss-tint);
  color: var(--sop-moss);
}

.sum-page.wb-paper .chip.tag {
  border-color: color-mix(in srgb, var(--sop-blue) 20%, transparent);
  background: var(--sop-blue-bg);
  color: var(--sop-blue);
}

/* 方案卡：纸面卡 + 发丝线，悬停只抬一档 */
.sum-page.wb-paper .plan-grid {
  gap: var(--app-space-3);
}

.sum-page.wb-paper .plan-card {
  gap: var(--app-space-3);
  padding: var(--app-space-4);
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  transition: border-color var(--app-motion-base), box-shadow var(--app-motion-base);
}

.sum-page.wb-paper .plan-card:hover {
  border-color: var(--sop-line-2);
  box-shadow: 0 12px 28px -24px rgba(22, 29, 24, 0.6);
}

.sum-page.wb-paper .plan-card.new {
  border: 1px dashed var(--sop-line);
  background: color-mix(in srgb, var(--sop-card) 70%, transparent);
  color: var(--sop-muted);
}

.sum-page.wb-paper .plan-card.new:hover {
  border-color: color-mix(in srgb, var(--sop-moss) 35%, transparent);
  color: var(--sop-moss);
}

.sum-page.wb-paper .plan-glyph {
  width: 30px;
  height: 30px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-sm);
  background: var(--sop-surface-soft);
  color: var(--sop-moss);
  font-family: var(--sop-serif);
  font-size: var(--app-text-sm);
  font-weight: 600;
}

.sum-page.wb-paper .plan-copy h3 {
  font-family: var(--sop-serif);
  font-size: var(--app-text-md);
  font-weight: 600;
  color: var(--sop-ink);
}

.sum-page.wb-paper .plan-copy p {
  color: var(--sop-muted);
}

.sum-page.wb-paper .plan-meta {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.02em;
  color: var(--sop-muted);
}

.sum-page.wb-paper .plan-actions {
  border-top: 1px dashed var(--sop-line);
  padding-top: var(--app-space-2);
}

.sum-page.wb-paper .sum-btn {
  height: 28px;
  padding: 0 11px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
}

.sum-page.wb-paper .sum-btn:hover {
  border-color: var(--sop-line-2);
  color: var(--sop-ink);
}

.sum-page.wb-paper .sum-btn.primary {
  border-color: var(--sop-moss);
  background: var(--sop-moss);
  color: #fff;
}

.sum-page.wb-paper .sum-btn.primary:hover {
  border-color: var(--sop-moss-bright);
  background: var(--sop-moss-bright);
}

/* 方案 / 最近生成：浅底凹槽 + 选中项白底滑块，切换时平滑过渡 */
.sum-page.wb-paper .seg.seg--text {
  position: relative;
  display: inline-flex;
  align-items: center;
  height: 32px;
  padding: 2px;
  overflow: hidden;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-surface-soft);
}

/* 滑块：宽度按两段均分，is-recent 时平移一格 */
.sum-page.wb-paper .seg--text::before {
  content: '';
  position: absolute;
  top: 2px;
  bottom: 2px;
  left: 2px;
  width: calc(50% - 2px);
  border-radius: calc(var(--app-radius-md) - 2px);
  background: var(--sop-card);
  box-shadow:
    0 1px 2px rgba(22, 29, 24, 0.1),
    inset 0 0 0 1px color-mix(in srgb, var(--sop-moss) 18%, transparent);
  transition: transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}

.sum-page.wb-paper .seg--text.is-recent::before {
  transform: translateX(100%);
}

.sum-page.wb-paper .seg--text button {
  position: relative;
  z-index: 1;
  width: auto;
  min-width: 84px;
  height: 26px;
  padding: 0 12px;
  border: 0;
  border-radius: calc(var(--app-radius-md) - 2px);
  background: transparent;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 500;
  color: var(--sop-muted);
  white-space: nowrap;
  cursor: pointer;
  transition: color var(--app-motion-fast);
}

.sum-page.wb-paper .seg--text button + button {
  border-left: 0;
}

.sum-page.wb-paper .seg--text button:hover {
  color: var(--sop-ink);
}

.sum-page.wb-paper .seg--text button.is-on,
.sum-page.wb-paper .seg--text button.is-on:hover {
  color: var(--sop-moss);
  font-weight: 600;
}

.sum-page.wb-paper .seg--text button:focus-visible {
  outline: 2px solid color-mix(in srgb, var(--sop-moss) 45%, transparent);
  outline-offset: -2px;
}

@media (prefers-reduced-motion: reduce) {
  .sum-page.wb-paper .seg--text::before {
    transition: none;
  }
}

/* 最近生成：行列表，发丝分隔 */
.sum-page.wb-paper .history-list {
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-lg);
  background: var(--sop-card);
  overflow: hidden;
}

.sum-page.wb-paper .hist-row {
  gap: var(--app-space-3);
  padding: 11px 8px;
  border-bottom: 1px solid var(--sop-line);
}

.sum-page.wb-paper .hist-row:last-child {
  border-bottom: 0;
}

.sum-page.wb-paper .hist-row:hover {
  background: var(--sop-surface-soft);
}

.sum-page.wb-paper .hist-title {
  font-size: var(--app-text-sm);
  color: var(--sop-ink);
}

.sum-page.wb-paper .hist-time {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  color: var(--sop-muted);
}

.sum-page.wb-paper .empty-block {
  border: 1px dashed var(--sop-line);
  border-radius: var(--app-radius-xl);
  background: color-mix(in srgb, var(--sop-card) 70%, transparent);
  color: var(--sop-muted);
}

@media (max-width: 1080px) {
  .plan-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .result-layout { grid-template-columns: 1fr; }
  .filter-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .field.span2, .field.span3 { grid-column: span 2; }
}
@media (max-width: 720px) {
  .sum-page { padding: 14px; }
  .plan-grid { grid-template-columns: 1fr; }
  .filter-grid { grid-template-columns: 1fr; }
  .field.span2, .field.span3 { grid-column: auto; }
  .stats { grid-template-columns: repeat(2, 1fr); }
  .doc-body { padding: 18px; }
}
</style>
