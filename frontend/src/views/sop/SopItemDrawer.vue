<template>
  <t-drawer
    class="sop-item-drawer"
    :visible="!!itemId"
    size="min(680px, 100vw)"
    placement="right"
    :on-close="close"
    @close="close"
  >
    <template #header>
      <div v-if="item" class="sop-dh">
        <div class="sop-dh-row">
          <span class="sop-dh-no">{{ item.no }}</span>
          <!-- 状态悬停说明下一站，避免把「运行完成」和「事项状态」混为一谈 -->
          <t-tooltip :content="ITEM_STATUS_HINTS[item.status] || ''">
            <span class="sop-pill" :class="statusPillClass">{{ ITEM_STATUS_LABELS[item.status] || item.status }}</span>
          </t-tooltip>
          <span class="sop-pill sop-pill--gray">{{ item.priority }}</span>
          <span class="sop-pill sop-pill--plain">{{ SOURCE_LABELS[item.source] || item.source }}</span>
          <!-- 独立事项是默认关的例外态：抽屉顶部给可见标记，避免对着没区别的内容纳闷 -->
          <span v-if="item.context_isolated" class="sop-pill sop-pill--blue" :title="$t('sop.isolated.hint')">
            {{ $t('sop.isolated.tag') }}
          </span>
        </div>
        <h2 class="sop-dh-title">{{ item.title }}</h2>
        <!-- 副行：负责人 / 模板 / 更新时间；缺哪项就整段省略，不留空占位 -->
        <div class="sop-dh-sub">
          <template v-if="item.proposer">
            <span>{{ $t('sop.drawer.proposer') }} <b>{{ item.proposer }}</b></span>
            <i v-if="boundTemplateLabel" class="sop-dh-dot" />
          </template>
          <template v-if="boundTemplateLabel">
            <span>{{ $t('sop.items.colTemplate') }} <b>{{ boundTemplateLabel }}</b></span>
            <i class="sop-dh-dot" />
          </template>
          <span>{{ formatTime(item.updated_at) }}</span>
        </div>
      </div>
      <span v-else>{{ $t('sop.drawer.title') }}</span>
    </template>

    <div v-if="item" class="sop-drawer">
      <div class="sop-drawer-tabs">
        <button
          v-for="tab in tabs"
          :key="tab.key"
          type="button"
          class="sop-drawer-tab"
          :class="{ on: activeTab === tab.key }"
          @click="activeTab = tab.key"
        >
          {{ tab.label }}
          <span v-if="tab.count" class="badge" :class="{ hot: tab.hot }">{{ tab.count }}</span>
        </button>
      </div>

      <!-- 概览 -->
      <section v-if="activeTab === 'overview'" class="sop-pane">
        <!-- 运行状态：状态、进度、动作合并为一张卡 -->
        <div class="sop-run" :class="`sop-run--${runTone}`">
          <div class="sop-run-head">
            <template v-if="latestRun">
              <span class="sop-pill" :class="runPillClass">{{ runStatusLabel(latestRun.status) }}</span>
              <b class="sop-run-title">{{ $t('sop.drawer.latestRun') }}</b>
              <div class="sop-run-actions">
                <t-button size="small" variant="outline" @click="openRunDetail(latestRun.id)">
                  {{ $t('sop.drawer.investigate') }}
                </t-button>
                <!-- 手动事项（不挂模板）不提供触发入口：先绑定模板才能执行 SOP -->
                <t-button
                  v-if="isManualItem"
                  size="small"
                  variant="outline"
                  @click="startEditingOverview"
                >
                  {{ $t('sop.create.tpl.bindTemplate') }}
                </t-button>
                <!-- 终态事项不再提供「整条重触发」：先重新打开才符合状态机语义 -->
                <t-button
                  v-else-if="!isTerminalStatus(item.status)"
                  size="small"
                  variant="outline"
                  :loading="busy"
                  @click="relaunch"
                >
                  {{ $t('sop.drawer.relaunch') }}
                </t-button>
                <t-button
                  v-else
                  size="small"
                  variant="outline"
                  :loading="busy"
                  @click="reopenCurrent"
                >
                  {{ $t('sop.items.actionReopen') }}
                </t-button>
              </div>
            </template>
            <span v-else class="sop-muted">{{ $t('sop.drawer.noRun') }}</span>
          </div>
          <div v-if="latestRun" class="sop-run-prog">
            <span class="k">{{ $t('sop.drawer.runProgress') }}</span>
            <span class="sop-bar">
              <i :class="{ fail: latestRun.status === 'failed' }" :style="{ width: `${runPercent}%` }" />
            </span>
            <b>{{ progressText(runProgress.done, runProgress.total) }}</b>
          </div>
          <!-- 运行成功但事项尚未闭环：直接把「验收通过」这个出口放在卡片里 -->
          <div v-if="canAcceptRun" class="sop-accept">
            <span>{{ $t('sop.drawer.successPendingAccept') }}</span>
            <t-button size="small" theme="primary" :loading="busy" @click="acceptRun">
              {{ $t('sop.drawer.acceptRun') }}
            </t-button>
          </div>
          <div v-if="latestRun?.status === 'failed'" class="sop-retry">
            <div v-if="latestRunError" class="sop-run-error">
              <span class="k">{{ $t('sop.drawer.failReason') }}</span>
              <span class="v">{{ latestRunError }}</span>
            </div>
            <textarea
              v-model="retryContext"
              class="sop-textarea"
              rows="3"
              :placeholder="$t('sop.drawer.retryContextPlaceholder')"
            />
            <div class="sop-retry-foot">
              <t-button size="small" theme="primary" :loading="busy" @click="retryLatestRun">
                {{ $t('sop.drawer.retryWithContext') }}
              </t-button>
            </div>
          </div>
        </div>

        <!-- 字段：未执行时可编辑，执行后只读（口径已冻结进运行快照） -->
        <div class="sop-sec">
          <div class="sop-sec-h">
            <h4>{{ $t('sop.drawer.fields') }}</h4>
            <template v-if="editingOverview">
              <t-button size="small" variant="text" style="margin-left: auto" @click="editingOverview = false">
                {{ $t('common.cancel') }}
              </t-button>
              <t-button size="small" theme="primary" :loading="busy" @click="saveOverview">
                {{ $t('common.save') }}
              </t-button>
            </template>
            <t-button
              v-else-if="canEditOverview"
              size="small"
              variant="text"
              style="margin-left: auto"
              @click="startEditingOverview"
            >
              {{ $t('sop.drawer.editOverview') }}
            </t-button>
          </div>

          <!-- 编辑态：标题/来源/提出人/优先级/类型/模板/描述 -->
          <div v-if="editingOverview" class="sop-fields">
            <div class="sop-fld sop-fld--wide">
              <span class="k">{{ $t('sop.items.colTitle') }}</span>
              <t-input v-model="overviewDraft.title" size="small" :placeholder="$t('sop.create.titlePlaceholder')" />
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.items.colSource') }}</span>
              <t-select v-model="overviewDraft.source" size="small" :options="sourceOptions" />
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.drawer.proposer') }}</span>
              <t-input v-model="overviewDraft.proposer" size="small" />
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.items.colPriority') }}</span>
              <t-select v-model="overviewDraft.priority" size="small" :options="priorityOptions" />
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.drawer.kind') }}</span>
              <t-select v-model="overviewDraft.kind" size="small" :options="kindOptions" />
            </div>
            <div class="sop-fld sop-fld--wide">
              <span class="k">{{ $t('sop.items.colTemplate') }}</span>
              <t-select
                v-model="overviewDraft.template_binding"
                class="sop-template-select"
                size="small"
                :options="templateOptions"
              />
            </div>
            <div class="sop-fld sop-fld--wide">
              <span class="k">{{ $t('sop.isolated.label') }}</span>
              <t-switch v-model="overviewDraft.context_isolated" size="small" :disabled="item.is_big" />
              <small class="sop-hint">{{ $t('sop.isolated.hint') }}</small>
            </div>
            <div class="sop-fld sop-fld--wide">
              <span class="k">{{ $t('sop.drawer.description') }}</span>
              <textarea v-model="overviewDraft.description" class="sop-textarea" rows="8" />
            </div>
          </div>

          <div v-else class="sop-fields">
            <div class="sop-fld">
              <span class="k">{{ $t('sop.items.colSource') }}</span>
              <span class="v">{{ SOURCE_LABELS[item.source] || item.source }}</span>
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.drawer.proposer') }}</span>
              <span class="v">{{ item.proposer || '—' }}</span>
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.items.colPriority') }}</span>
              <span class="v">{{ item.priority }}</span>
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.drawer.kind') }}</span>
              <span class="v">{{ KIND_LABELS[item.kind] || item.kind }}</span>
            </div>
            <div class="sop-fld sop-fld--wide">
              <span class="k">{{ $t('sop.items.colTemplate') }}</span>
              <t-select
                :model-value="templateBindingOf(item)"
                class="sop-template-select"
                size="small"
                :options="templateOptions"
                @update:model-value="changeTemplate"
              />
            </div>
            <div class="sop-fld sop-fld--wide">
              <span class="k">{{ $t('sop.isolated.label') }}</span>
              <div class="sop-isolated-view">
                <t-switch
                  :value="item.context_isolated"
                  :loading="busy"
                  :disabled="item.is_big"
                  size="small"
                  @change="toggleIsolated"
                />
                <span class="sop-isolated-hints">
                  <small class="sop-hint">{{ $t('sop.isolated.hint') }}</small>
                  <small class="sop-hint">{{ $t('sop.isolated.kbRisk') }}</small>
                </span>
              </div>
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.drawer.kb') }}</span>
              <span class="v">{{ item.kb_id || $t('sop.settings.kbUnbound') }}</span>
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.drawer.repos') }}</span>
              <span class="v">{{ repoSummary }}</span>
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.drawer.createdAt') }}</span>
              <span class="v mono">{{ formatTime(item.created_at) }}</span>
            </div>
          </div>
        </div>

        <!-- 所属大项：子项面包屑 -->
        <div v-if="parentItem" class="sop-sec">
          <div class="sop-sec-h"><h4>{{ $t('sop.split.parentTitle') }}</h4></div>
          <div class="sop-parent">
            <span class="sop-pill sop-pill--blue">{{ $t('sop.split.parentLabel') }}</span>
            <button type="button" class="sop-link" @click="openItemById(parentItem.id)">
              {{ parentItem.no }} {{ parentItem.title }}
            </button>
          </div>
        </div>

        <!-- 大项：子项汇总 -->
        <div v-if="item.is_big" class="sop-sec">
          <div class="sop-sec-h"><h4>{{ $t('sop.split.childProgress') }}</h4></div>
          <div class="sop-fields">
            <div class="sop-fld">
              <span class="k">{{ $t('sop.items.colProgress') }}</span>
              <span class="v">{{ childProgressText(childStats.done, childStats.total) }}</span>
            </div>
            <div class="sop-fld">
              <span class="k">{{ $t('sop.settings.statProgress') }}</span>
              <span class="v">{{ EXEC_STATE_LABELS[childStats.exec] }}</span>
            </div>
          </div>
          <div class="sop-sec-actions">
            <t-button size="small" variant="outline" @click="activeTab = 'children'">
              {{ $t('sop.split.tabChildren') }}
            </t-button>
          </div>
        </div>

        <!-- AI 分析结论：结论内联留在抽屉里 -->
        <div class="sop-sec">
          <div class="sop-sec-h">
            <h4>{{ $t('sop.drawer.aiAnalysis') }}</h4>
            <span v-if="aiAnalysis" class="hint">{{ $t('sop.drawer.aiAnalysisAt', { time: formatTime(aiAnalysisAt) }) }}</span>
            <button v-if="aiAnalysis" type="button" class="sop-fold" @click="aiCollapsed = !aiCollapsed">
              {{ aiCollapsed ? $t('common.expand') : $t('common.collapse') }}
            </button>
          </div>
          <template v-if="aiAnalysis">
            <div v-show="!aiCollapsed" class="sop-sec-b">
              <PmMarkdown :content="aiAnalysis" />
              <div class="sop-sec-actions">
                <t-button size="small" variant="outline" @click="openAnalysisDialog(false)">
                  {{ $t('sop.drawer.continueAnalysis') }}
                </t-button>
              </div>
            </div>
          </template>
          <p v-else class="sop-muted">{{ $t('sop.drawer.noAiAnalysis') }}</p>
        </div>

        <!-- 描述（编辑态统一收进字段表单，这里只看不写） -->
        <div v-if="!editingOverview" class="sop-sec">
          <div class="sop-sec-h">
            <h4>{{ $t('sop.drawer.description') }}</h4>
            <button v-if="item.description" type="button" class="sop-fold" @click="descCollapsed = !descCollapsed">
              {{ descCollapsed ? $t('common.expand') : $t('common.collapse') }}
            </button>
          </div>
          <div v-if="item.description" v-show="!descCollapsed" class="sop-sec-b">
            <PmMarkdown :content="item.description" />
          </div>
          <p v-else class="sop-muted">{{ $t('sop.drawer.noDescription') }}</p>
        </div>
      </section>

      <!-- 执行进展 -->
      <section v-if="activeTab === 'progress'" class="sop-pane">
        <div v-if="!nodeRuns.length" class="sop-empty">{{ $t('sop.drawer.noProgress') }}</div>
        <template v-else>
          <div class="sop-pane-head">
            <span class="sop-pill" :class="runPillClass">{{ latestRun ? runStatusLabel(latestRun.status) : '—' }}</span>
            <span class="sop-muted">{{ progressText(runProgress.done, runProgress.total) }}</span>
            <t-button v-if="latestRunId" size="small" variant="outline" style="margin-left: auto" @click="openRunDetail(latestRunId)">
              {{ $t('sop.drawer.viewInRun') }}
            </t-button>
          </div>
          <ol class="sop-tl">
            <li v-for="node in nodeRuns" :key="node.id" class="sop-tl-item">
              <span class="sop-tl-dot" :class="nodeDotClass(node.status)" />
              <div class="sop-tl-bd">
                <div class="sop-tl-row">
                  <b>{{ nodeName(node.node_id) }}</b>
                  <span class="sop-pill" :class="nodePillClass(node.status)">
                    {{ NODE_STATUS_LABELS[node.status] || node.status }}
                  </span>
                  <span class="sop-tl-dur">{{ durationText(node) }}</span>
                </div>
                <div class="sop-tl-meta">
                  <span>attempt {{ node.attempt }}</span>
                  <span v-if="node.rework_count">rework {{ node.rework_count }}</span>
                  <span v-if="node.gate_result">{{ $t('sop.drawer.gate') }}：{{ node.gate_result }}</span>
                </div>
                <p v-if="node.error" class="sop-error">{{ node.error }}</p>
              </div>
            </li>
          </ol>
        </template>
      </section>

      <!-- 产物：行列表，点行或「全屏查看」都开独立大弹窗 -->
      <section v-if="activeTab === 'artifacts'" class="sop-pane">
        <div v-if="!artifacts.length" class="sop-empty">{{ $t('sop.drawer.noArtifacts') }}</div>
        <ul v-else class="sop-arts">
          <li v-for="art in artifacts" :key="art.id" class="sop-art-row" @click="previewArtifact(art)">
            <span class="sop-art-ic">{{ artifactExt(art.path) }}</span>
            <div class="sop-art-bd">
              <div class="sop-art-name">
                {{ art.name }}
                <span v-if="art.knowledge_id" class="sop-pill sop-pill--green">{{ $t('sop.drawer.ingested') }}</span>
              </div>
              <div class="sop-art-path">{{ art.path }} · {{ formatBytes(art.size) }} · {{ shortSha(art.sha256) }}</div>
            </div>
            <t-button size="small" variant="outline" @click.stop="previewArtifact(art)">
              {{ $t('sop.drawer.openPreview') }}
            </t-button>
          </li>
        </ul>
      </section>

      <!-- 会话 -->
      <section v-if="activeTab === 'sessions'" class="sop-pane">
        <div v-if="!sessions.length" class="sop-empty">{{ $t('sop.drawer.sessionsEmpty') }}</div>
        <ul v-else class="sop-list">
          <li v-for="sess in sessions" :key="sess.id">
            <span class="sop-list-time">{{ formatTime(sess.updated_at || sess.created_at) }}</span>
            <span class="sop-pill" :class="sess.kind === 'analysis' ? 'sop-pill--blue' : 'sop-pill--gray'">
              {{ sess.kind === 'analysis' ? $t('sop.drawer.sessionAnalysis') : $t('sop.drawer.sessionNode') }}
            </span>
            <span class="sop-list-text">
              {{ sess.title || sess.id }}
              <span v-if="sess.node_name" class="sop-muted">· {{ sess.node_name }}</span>
            </span>
            <button type="button" class="sop-link" @click="openSession(sess.id)">
              {{ $t('sop.drawer.openChat') }}
            </button>
          </li>
        </ul>
      </section>

      <!-- 子事项（仅大项） -->
      <section v-if="activeTab === 'children'" class="sop-pane">
        <div v-if="!children.length" class="sop-empty">{{ $t('sop.split.childrenEmpty') }}</div>
        <template v-else>
          <div class="sop-pane-head">
            <span class="sop-muted">{{ childProgressText(childStats.done, childStats.total) }}</span>
            <t-button size="small" theme="primary" style="margin-left: auto" :loading="busy" @click="launchChildren">
              {{ $t('sop.split.launchAll') }}
            </t-button>
          </div>
          <ul class="sop-kids">
            <li v-for="kid in children" :key="kid.id">
              <div class="sop-kid-head">
                <span class="sop-kid-no">{{ kid.no }}</span>
                <b class="sop-kid-title">{{ kid.title }}</b>
              </div>
              <div class="sop-kid-meta">
                <span class="sop-pill sop-pill--gray">{{ ITEM_STATUS_LABELS[kid.status] || kid.status }}</span>
                <span>{{ progressText(kid.progress_done || 0, kid.progress_total || 0) }}</span>
                <div class="sop-kid-actions">
                  <t-button size="small" variant="text" @click="openItemById(kid.id)">
                    {{ $t('sop.split.openChild') }}
                  </t-button>
                  <t-button
                    v-if="!isTerminalStatus(kid.status)"
                    size="small"
                    variant="text"
                    :loading="launchingChildId === kid.id"
                    @click="launchChild(kid)"
                  >
                    {{ $t('sop.items.actionLaunch') }}
                  </t-button>
                  <t-button
                    v-else
                    size="small"
                    variant="text"
                    :loading="reopeningChildId === kid.id"
                    @click="reopenChild(kid)"
                  >
                    {{ $t('sop.items.actionReopen') }}
                  </t-button>
                  <t-button size="small" variant="text" theme="danger" @click="askDetach(kid)">
                    {{ $t('sop.split.detach') }}
                  </t-button>
                </div>
              </div>
            </li>
          </ul>
        </template>
      </section>

      <!-- 澄清 -->
      <section v-if="activeTab === 'clarify'" class="sop-pane">
        <div class="sop-pane-head">
          <span class="sop-muted">{{ openClarifications }} / {{ clarifications.length }}</span>
          <t-button size="small" variant="outline" style="margin-left: auto" :loading="busy" @click="generateClarificationsForItem">
            {{ $t('sop.drawer.aiClarify') }}
          </t-button>
        </div>
        <div v-if="!clarifications.length" class="sop-empty">{{ $t('sop.drawer.noClarify') }}</div>
        <div v-for="entry in clarifications" :key="entry.id" class="sop-clarify">
          <div class="sop-clarify-head">
            <span class="sop-pill" :class="entry.status === 'open' ? 'sop-pill--amber' : 'sop-pill--gray'">
              {{ entry.status === 'open' ? $t('sop.drawer.open') : $t('sop.drawer.answered') }}
            </span>
          </div>
          <div class="sop-clarify-q">
            <span class="sop-clarify-tag">Q</span>
            <div class="sop-clarify-text">
              <p
                v-for="(line, index) in questionLines(entry.question)"
                :key="index"
                :class="{ 'is-answer': isAnswerLine(line) }"
              >
                {{ line }}
              </p>
            </div>
          </div>
          <div v-if="entry.answer" class="sop-clarify-a">
            <span class="sop-clarify-tag sop-clarify-tag--a">A</span>
            <div class="sop-clarify-text">
              <!-- AI 答案自带「1. 问题… / 回答：…」换行，逐行渲染才能问、答各占一行 -->
              <p
                v-for="(line, index) in clarifyLines(entry.answer)"
                :key="index"
                :class="{ 'is-answer': isAnswerLine(line), 'is-item': isQaItem(line) }"
              >
                {{ line }}
              </p>
            </div>
          </div>
          <div v-else class="sop-clarify-form">
            <t-input v-model="answerDrafts[entry.id]" :placeholder="$t('sop.drawer.answerPlaceholder')" />
            <t-button size="small" theme="primary" :disabled="!answerDrafts[entry.id]" @click="submitAnswer(entry.id)">
              {{ $t('common.confirm') }}
            </t-button>
          </div>
        </div>
      </section>

      <!-- 交付 -->
      <section v-if="activeTab === 'delivery'" class="sop-pane">
        <div class="sop-sec">
          <div class="sop-sec-h"><h4>{{ $t('sop.drawer.outcome') }}</h4></div>
          <p>{{ outcomeSummary(item.outcome) }}</p>
        </div>
        <div class="sop-sec">
          <div class="sop-sec-h">
            <h4>{{ $t('sop.drawer.tabArtifacts') }}</h4>
            <span class="hint">{{ artifacts.length }}</span>
          </div>
          <div v-if="!artifacts.length" class="sop-empty">{{ $t('sop.drawer.noArtifacts') }}</div>
          <ul v-else class="sop-arts">
            <li v-for="art in artifacts" :key="art.id" class="sop-art-row" @click="previewArtifact(art)">
              <span class="sop-art-ic">{{ artifactExt(art.path) }}</span>
              <div class="sop-art-bd">
                <div class="sop-art-name">
                  {{ art.name }}
                  <span v-if="art.knowledge_id" class="sop-pill sop-pill--green">{{ $t('sop.drawer.ingested') }}</span>
                </div>
                <div class="sop-art-path">{{ art.path }} · {{ formatBytes(art.size) }}</div>
              </div>
              <t-button size="small" variant="outline" @click.stop="previewArtifact(art)">
                {{ $t('sop.drawer.openPreview') }}
              </t-button>
            </li>
          </ul>
        </div>
      </section>

      <!-- 验收 -->
      <section v-if="activeTab === 'accept'" class="sop-pane">
        <div class="sop-sec">
          <div class="sop-sec-h"><h4>{{ $t('sop.drawer.acceptance') }}</h4></div>
          <div class="sop-fld">
            <span class="k">{{ $t('sop.drawer.valueAchieved') }}</span>
            <t-radio-group class="sop-choice" variant="outline" v-model="outcomeForm.value_achieved">
              <t-radio-button value="achieved">{{ $t('sop.drawer.achieved') }}</t-radio-button>
              <t-radio-button value="partial">{{ $t('sop.drawer.partial') }}</t-radio-button>
              <t-radio-button value="not_achieved">{{ $t('sop.drawer.notAchieved') }}</t-radio-button>
            </t-radio-group>
          </div>
          <label class="sop-fld">
            <span class="k">{{ $t('sop.drawer.summary') }}</span>
            <textarea v-model="outcomeForm.summary" class="sop-textarea" rows="4" />
          </label>
          <div class="sop-sec-actions sop-sec-actions--end">
            <t-button size="small" theme="primary" :loading="busy" @click="saveOutcome">
              {{ $t('common.save') }}
            </t-button>
          </div>
        </div>
      </section>

      <!-- 活动 -->
      <section v-if="activeTab === 'activity'" class="sop-pane">
        <div class="sop-pane-head">
          <span class="sop-muted">{{ activityList.length }}</span>
          <t-button size="small" variant="outline" style="margin-left: auto" @click="mergedView = !mergedView">
            {{ mergedView ? $t('sop.drawer.businessOnly') : $t('sop.drawer.mergedView') }}
          </t-button>
        </div>
        <div v-if="!activityList.length" class="sop-empty">{{ $t('sop.drawer.noActivity') }}</div>
        <ul v-else class="sop-list">
          <li v-for="(entry, index) in activityList" :key="index">
            <span class="sop-list-time">{{ formatTime(activityTime(entry)) }}</span>
            <span class="sop-pill" :class="entry.kind === 'audit' ? 'sop-pill--gray' : 'sop-pill--blue'">
              {{ activityKindLabel(String(entry.kind || '')) }}
            </span>
            <span class="sop-list-text">{{ activityDetailText(entry) }}</span>
            <span class="sop-muted">{{ activityActorLabel(String(entry.actor || '')) }}</span>
          </li>
        </ul>
      </section>

      <!-- 操作日志 -->
      <section v-if="activeTab === 'audit'" class="sop-pane">
        <ul class="sop-list">
          <li v-for="(entry, index) in auditActivities" :key="index">
            <span class="sop-list-time">{{ formatTime(activityTime(entry)) }}</span>
            <span class="sop-list-text">{{ activityDetailText(entry) }}</span>
            <span class="sop-muted">{{ activityActorLabel(String(entry.actor || '')) }}</span>
          </li>
        </ul>
        <div v-if="!auditActivities.length" class="sop-empty">{{ $t('sop.drawer.noAudit') }}</div>
      </section>
      <SopDocPreview
        v-model:visible="docPreviewVisible"
        :artifact="docPreview"
        :run-id="docPreview?.run_id || latestRunId"
        :knowledge-allowed="!!projectKbId"
        @ingested="onDocIngested"
      />
      <SopAiAnalysisDialog
        v-model:visible="analysisVisible"
        :item-id="item.id"
        :item-label="`${item.no} ${item.title}`"
        :initial-content="aiAnalysis"
        :initial-session-id="analysisSessionId"
        :auto-start="analysisAutoStart"
        @updated="onAnalysisUpdated"
      />
    </div>

    <!-- 底部常驻动作条：滚动时始终可达 -->
    <template #footer>
      <div v-if="item" class="sop-drawer-foot">
        <t-button size="small" theme="primary" @click="openAnalysisDialog(true)">
          ✦ {{ $t('sop.drawer.aiAnalyze') }}
        </t-button>
        <!-- 从事项发起会议：带上事项上下文，讨论结果可回填到本条事项 -->
        <t-button size="small" variant="outline" @click="startMeeting">
          {{ $t('sop.drawer.startMeeting') }}
        </t-button>
        <t-button size="small" variant="outline" @click="activeTab = 'clarify'">
          {{ $t('sop.drawer.tabClarify') }}
          <span v-if="openClarifications" class="sop-foot-badge">{{ openClarifications }}</span>
        </t-button>
        <span class="sop-spacer" />
        <!-- 终态事项已关闭：底部动作从「关闭事项」换成「重新打开」，避免无效操作 -->
        <t-button v-if="!isTerminalStatus(item.status)" size="small" variant="outline" :loading="busy" @click="closeItem">
          {{ $t('sop.drawer.closeItem') }}
        </t-button>
        <t-button v-else size="small" variant="outline" :loading="busy" @click="reopenCurrent">
          {{ $t('sop.items.actionReopen') }}
        </t-button>
        <t-button size="small" variant="text" theme="danger" @click="askDelete">
          {{ $t('common.delete') }}
        </t-button>
      </div>
    </template>
  </t-drawer>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import { MessagePlugin } from 'tdesign-vue-next';
import {
  addHumanContext,
  answerClarification,
  bulkLaunchItems,
  closeItem as apiCloseItem,
  createRun,
  deleteItem,
  relaunch as apiRelaunch,
  detachChild,
  listChildren,
  generateClarifications,
  getItem,
  getRun,
  listActivities,
  listClarifications,
  listItemSessions,
  listRuns,
  setItemStatus,
  setOutcome as apiSetOutcome,
  updateItem,
  type SopArtifact,
  type SopItem,
  type SopItemActivity,
  type SopItemSession,
  type SopItemWithDerived,
  type SopItemClarification,
  type SopNodeRun,
} from '@/api/sop';
import {
  EXEC_STATE_LABELS,
  ITEM_STATUS_HINTS,
  ITEM_STATUS_LABELS,
  KIND_LABELS,
  NODE_STATUS_LABELS,
  RUN_STATUS_LABELS,
  SOURCE_LABELS,
  activityActorLabel,
  activityDetailText,
  activityKindLabel,
  childProgressText,
  deriveParentExecState,
  formatBytes,
  isTerminalItemStatus,
  mergeActivities,
  outcomeSummary,
  progressText,
  reopenItemPath,
  shortSha,
  type MergeableActivity,
} from '@/api/sop/helpers';
import PmMarkdown from '@/views/pm/components/PmMarkdown.vue';
import { useSopStore } from '@/stores/sop';
import { useConfirmDelete } from '@/components/settings/useConfirmDelete';
import SopDocPreview from './components/SopDocPreview.vue';
import SopAiAnalysisDialog from './components/SopAiAnalysisDialog.vue';

type DrawerTab =
  | 'overview'
  | 'progress'
  | 'artifacts'
  | 'sessions'
  | 'children'
  | 'clarify'
  | 'delivery'
  | 'accept'
  | 'activity'
  | 'audit';

const props = defineProps<{ itemId: string | null }>();
const emit = defineEmits<{ close: []; changed: []; open: [id: string] }>();

const router = useRouter();
const { t } = useI18n();
const confirmDanger = useConfirmDelete();
const store = useSopStore();

const item = ref<(SopItem & Partial<SopItemWithDerived>) | null>(null);

// 发起会议：跳回会议室并预填事项上下文；长描述走路由 state，避免塞进 URL 查询串被截断。
function startMeeting() {
  const it = item.value;
  if (!it) return;
  void router.push({
    name: 'meetingList',
    query: {
      title: it.title,
      source_kind: 'sop_item',
      source_id: it.id,
    },
    state: {
      meetingPrefillDescription: it.description || '',
    },
  });
}
const nodeRuns = ref<SopNodeRun[]>([]);
// 最近运行的节点快照：执行进展要显示可读节点名，而不是节点 id。
const runNodeNames = ref<Record<string, string>>({});
const artifacts = ref<SopArtifact[]>([]);
const latestRunId = ref('');
const latestRunStatus = ref('');
const latestRunError = ref('');
const clarifications = ref<SopItemClarification[]>([]);
const businessActivities = ref<SopItemActivity[]>([]);
const auditActivities = ref<SopItemActivity[]>([]);
const activeTab = ref<DrawerTab>('overview');
const mergedView = ref(false);
const busy = ref(false);
const retryContext = ref('');
const answerDrafts = reactive<Record<string, string>>({});
const children = ref<SopItemWithDerived[]>([]);
const parentItem = ref<SopItem | null>(null);
const launchingChildId = ref('');
/** 正在重新打开的子事项 id：按钮 loading，避免重复提交 */
const reopeningChildId = ref('');
const outcomeForm = reactive({ value_achieved: '', summary: '' });
const sessions = ref<SopItemSession[]>([]);
// 分析会话 id：本次分析刚建的那条，或从会话清单里取最新的分析会话。
const analysisSessionId = ref('');
// 概览的分区折叠：结论与描述都偏长，默认展开、可一键收起。
const aiCollapsed = ref(false);
const descCollapsed = ref(false);
// 概览编辑：只有未执行的事项可以改口径（含描述），执行后字段冻结进运行快照。
const editingOverview = ref(false);
const overviewDraft = reactive({
  title: '',
  description: '',
  source: '',
  proposer: '',
  priority: '',
  kind: '',
  /** 模板方式下拉绑定值：__default__ / __none__ / 模板 id */
  template_binding: '',
  /** 独立事项开关（默认关=共享）。 */
  context_isolated: false,
});
// AI 分析对话弹窗：autoStart 用于底部「AI 分析」入口直接跑一轮。
const analysisVisible = ref(false);
const analysisAutoStart = ref(false);

/** 是否允许编辑概览：未执行（且非终态）时可改口径；执行后字段已冻结进运行快照。 */
const canEditOverview = computed(() => {
  const it = item.value;
  if (!it) return false;
  if (isTerminalItemStatus(it.status)) return false;
  const state = it.exec_state;
  if (state) return state === 'none';
  return !latestRunId.value;
});

const sourceOptions = computed(() =>
  Object.entries(SOURCE_LABELS).map(([value, label]) => ({ value, label })),
);

const priorityOptions = computed(() =>
  ['P0', 'P1', 'P2', 'P3'].map((value) => ({ value, label: value })),
);

const kindOptions = computed(() =>
  Object.entries(KIND_LABELS).map(([value, label]) => ({ value, label })),
);

const latestRun = computed(() =>
  latestRunId.value ? { id: latestRunId.value, status: latestRunStatus.value } : null,
);

/** 运行进度：按最近一次运行的节点状态现算（列表派生值在详情里可能已过期）。 */
const runProgress = computed(() => {
  const done = nodeRuns.value.filter(
    (node) => node.status === 'succeeded' || node.status === 'skipped',
  ).length;
  return { done, total: nodeRuns.value.length };
});

/** 进度条百分比：没有节点时给 0，避免 NaN 撑坏样式。 */
const runPercent = computed(() => {
  const { done, total } = runProgress.value;
  if (!total) return 0;
  return Math.round((done / total) * 100);
});

/** 运行卡的色调：失败红、待确认黄、成功绿、其余中性。 */
const runTone = computed(() => {
  const status = latestRun.value?.status || '';
  if (status === 'failed') return 'fail';
  if (status === 'waiting') return 'wait';
  if (status === 'succeeded') return 'ok';
  if (status === 'running' || status === 'paused' || status === 'queued') return 'run';
  return 'idle';
});

const runPillClass = computed(() => {
  const tone = runTone.value;
  if (tone === 'fail') return 'sop-pill--red';
  if (tone === 'wait') return 'sop-pill--amber';
  if (tone === 'ok') return 'sop-pill--green';
  if (tone === 'run') return 'sop-pill--blue';
  return 'sop-pill--gray';
});

/** 事项状态药丸配色：终态灰、受阻红、完成绿、其余蓝。 */
const statusPillClass = computed(() => {
  const status = item.value?.status || '';
  if (status === 'blocked') return 'sop-pill--red';
  if (status === 'done' || status === 'closed') return 'sop-pill--green';
  if (status === 'in_progress' || status === 'in_review') return 'sop-pill--blue';
  return 'sop-pill--gray';
});

/** 运行已成功、事项仍在进行中/待验收：给出明确的「验收通过」出口。 */
const canAcceptRun = computed(
  () =>
    latestRun.value?.status === 'succeeded' &&
    (item.value?.status === 'in_progress' || item.value?.status === 'in_review'),
);

const openClarifications = computed(
  () => clarifications.value.filter((entry) => entry.status === 'open').length,
);

/** 模板下拉的两个非模板占位值：跟随项目默认 / 不挂模板（手动事项）。 */
const TEMPLATE_DEFAULT = '__default__';
const TEMPLATE_NONE = '__none__';

/** 项目默认模板（仅已发布可用）。 */
const drawerDefaultTemplate = computed(() => {
  const id = store.currentProject?.default_template_id || '';
  if (!id) return null;
  return store.templates.find((tpl) => tpl.id === id && tpl.status === 'published') || null;
});

/** 可关联的 SOP 模板 + 跟随项目默认 + 不挂模板（手动事项）。 */
const templateOptions = computed(() => {
  const current = item.value?.template_id || '';
  const published = store.templates
    .filter((tpl) => tpl.status === 'published' || tpl.id === current)
    .map((tpl) => ({ value: tpl.id, label: tpl.name }));
  const def = drawerDefaultTemplate.value;
  const options: any[] = [
    {
      value: TEMPLATE_DEFAULT,
      label: def
        ? t('sop.create.tpl.modeDefault', { name: def.name })
        : t('sop.create.tpl.modeDefaultUnset'),
      disabled: !def,
    },
    { value: TEMPLATE_NONE, label: t('sop.create.tpl.modeNone') },
  ];
  if (published.length) {
    options.push({ group: t('sop.create.tpl.modeCustomGroup'), children: published });
  }
  return options;
});

/** 事项当前模板方式 → 下拉绑定值（存量缺失 mode 时按 template_id 是否为空兼容）。 */
function templateBindingOf(it: { template_id?: string; template_mode?: string } | null): string {
  if (!it) return TEMPLATE_NONE;
  const mode = it.template_mode || (it.template_id ? 'custom' : 'default');
  if (mode === 'none') return TEMPLATE_NONE;
  if (mode === 'default') return TEMPLATE_DEFAULT;
  return it.template_id || TEMPLATE_DEFAULT;
}

/** 下拉绑定值 → 提交的模板方式与模板 id。 */
function templatePayloadOf(binding: string): { template_mode: 'custom' | 'default' | 'none'; template_id: string } {
  if (binding === TEMPLATE_NONE) return { template_mode: 'none', template_id: '' };
  if (binding === TEMPLATE_DEFAULT) return { template_mode: 'default', template_id: '' };
  return { template_mode: 'custom', template_id: binding };
}

/** 手动事项（明确不挂模板）：不可触发 SOP，详情主操作是绑定模板。 */
const isManualItem = computed(() => {
  const it = item.value;
  if (!it || it.is_big) return false;
  return (it.template_mode || (it.template_id ? 'custom' : 'default')) === 'none';
});

/** 头部副行展示的模板方式标签：手动事项 / 跟随默认 / 模板名。 */
const boundTemplateLabel = computed(() => {
  const it = item.value;
  if (!it || it.is_big) return '';
  const mode = it.template_mode || (it.template_id ? 'custom' : 'default');
  if (mode === 'none') return t('sop.items.templateManual');
  if (mode === 'default') return t('sop.items.templateDefault');
  const current = it.template_id || '';
  if (!current) return '';
  return templateOptions.value.find((opt) => opt.value === current)?.label || '';
});

/** 改绑模板方式（指定模板 / 跟随默认 / 不挂模板）。 */
async function changeTemplate(value: any) {
  if (!item.value) return;
  const binding = String(value || TEMPLATE_NONE);
  busy.value = true;
  try {
    const updated = await updateItem(item.value.id, templatePayloadOf(binding));
    item.value = { ...item.value, ...updated };
    MessagePlugin.success(t('sop.items.templateUpdated'));
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.templateUpdateFailed'));
  } finally {
    busy.value = false;
  }
}

/** 切换独立事项开关：只影响下一次运行（在途 run 已冻结创建时的取值）。 */
async function toggleIsolated(value: boolean) {
  const it = item.value;
  if (!it) return;
  busy.value = true;
  try {
    const updated = await updateItem(it.id, { context_isolated: !!value });
    item.value = { ...it, ...updated };
    MessagePlugin.success(t('sop.isolated.updated'));
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.isolated.updateFailed'));
  } finally {
    busy.value = false;
  }
}

/** 代码仓库：事项本身没有仓库字段，跟随项目绑定（项目配置里维护）。 */
const repoSummary = computed(() => {
  const repos = store.currentProject?.repos || [];
  if (!repos.length) return '—';
  return repos.map((repo) => repo.name || repo.url).join('、');
});

const projectKbId = computed(() => store.currentProject?.kb_id || '');

/** 事项上最近一次 AI 分析结论（后端回写在 domain_data.ai_analysis）。 */
const aiAnalysis = computed(() => {
  const value = item.value?.domain_data?.ai_analysis;
  return typeof value === 'string' ? value.trim() : '';
});

const aiAnalysisAt = computed(() => {
  const value = item.value?.domain_data?.ai_analysis_at;
  return typeof value === 'string' ? value : '';
});

const childStats = computed(() => {
  const done = children.value.filter(
    (kid) => kid.status === 'done' || kid.status === 'closed',
  ).length;
  return {
    total: children.value.length,
    done,
    exec: deriveParentExecState(children.value.map((kid) => kid.exec_state)),
  };
});

const tabs = computed<{ key: DrawerTab; label: string; count?: number; hot?: boolean }[]>(() => {
  const list: { key: DrawerTab; label: string; count?: number; hot?: boolean }[] = [
    { key: 'overview', label: t('sop.drawer.tabOverview') },
    { key: 'progress', label: t('sop.drawer.tabProgress') },
    { key: 'artifacts', label: t('sop.drawer.tabArtifacts'), count: artifacts.value.length },
  ];
  // 「子事项」只对大项出现（独立事项没有子项，多一个空 tab 只会添乱）
  if (item.value?.is_big) {
    list.push({ key: 'children', label: t('sop.split.tabChildren'), count: children.value.length });
  }
  list.push(
    { key: 'sessions', label: t('sop.drawer.tabSessions') },
    { key: 'clarify', label: t('sop.drawer.tabClarify'), count: openClarifications.value, hot: true },
    { key: 'delivery', label: t('sop.drawer.tabDelivery') },
    { key: 'accept', label: t('sop.drawer.tabAccept') },
    { key: 'activity', label: t('sop.drawer.tabActivity') },
    { key: 'audit', label: t('sop.drawer.tabAudit') },
  );
  return list;
});

const activityList = computed<MergeableActivity[]>(() =>
  mergedView.value
    ? mergeActivities(businessActivities.value as any, auditActivities.value as any)
    : (businessActivities.value as any),
);

function runStatusLabel(status: string): string {
  return (RUN_STATUS_LABELS as Record<string, string>)[status] || status || '—';
}

/** 执行进展节点圆点：成功绿、执行中蓝、失败红，其余灰。 */
function nodeDotClass(status: string): string {
  if (status === 'succeeded' || status === 'skipped') return 'ok';
  if (status === 'failed' || status === 'cancelled') return 'fail';
  if (status === 'running' || status === 'waiting_approval' || status === 'pending_input') return 'run';
  return '';
}

function nodePillClass(status: string): string {
  if (status === 'succeeded' || status === 'skipped') return 'sop-pill--green';
  if (status === 'failed' || status === 'cancelled') return 'sop-pill--red';
  if (status === 'running' || status === 'waiting_approval' || status === 'pending_input') return 'sop-pill--blue';
  return 'sop-pill--gray';
}

function nodeName(nodeId: string): string {
  return runNodeNames.value[nodeId] || nodeId || '—';
}

function durationText(node: SopNodeRun): string {
  if (!node.started_at || !node.finished_at) return '';
  const ms = new Date(node.finished_at).getTime() - new Date(node.started_at).getTime();
  if (!Number.isFinite(ms) || ms < 0) return '';
  return `${Math.round(ms / 1000)}s`;
}

/** 产物图标上的扩展名文字：取路径后缀大写，没有后缀就退回通用符号。 */
function artifactExt(path: string): string {
  const match = /\.([a-z0-9]{1,4})$/i.exec(path || '');
  return match ? match[1].toUpperCase() : '▤';
}

function formatTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString();
}

function activityTime(entry: MergeableActivity): string {
  return String(entry.at || entry.created_at || '');
}

function close() {
  emit('close');
}

async function load() {
  const id = props.itemId;
  if (!id) return;
  // 抽屉里的「关联 SOP」下拉依赖模板清单；从其它入口直接打开时可能还没加载过
  if (!store.templates.length) {
    await store.loadTemplates().catch(() => undefined);
  }
  const detail = await getItem(id).catch(() => null);
  if (!detail) {
    MessagePlugin.error(t('sop.drawer.loadFailed'));
    return;
  }
  item.value = detail;
  outcomeForm.value_achieved = String(detail.outcome?.value_achieved || '');
  outcomeForm.summary = String(detail.outcome?.summary || '');
  latestRunId.value = detail.last_run_id || '';
  latestRunStatus.value = '';
  latestRunError.value = '';
  nodeRuns.value = [];
  artifacts.value = [];
  sessions.value = [];
  analysisSessionId.value = '';
  runNodeNames.value = {};
  // 旧数据可能没回写 last_run_id：按事项查一次最近运行兜底，否则详情会误报「尚未执行」。
  if (!latestRunId.value) {
    const runs = await listRuns({ item_id: id }).catch(() => []);
    if (runs.length) latestRunId.value = runs[0].id;
  }
  if (latestRunId.value) {
    const run = await getRun(latestRunId.value).catch(() => null);
    if (run) {
      nodeRuns.value = run.node_runs || [];
      artifacts.value = run.artifacts || [];
      latestRunStatus.value = run.run.status;
      latestRunError.value = run.run.error || '';
      // 快照里带节点名：执行进展用可读名展示，取不到才退回节点 id。
      const names: Record<string, string> = {};
      for (const node of run.run.workflow_snapshot?.nodes || []) {
        if (node.id) names[node.id] = node.name || node.id;
      }
      runNodeNames.value = names;
    }
  }
  await loadRelations(detail);
  const [cls, biz, audit, sess] = await Promise.all([
    listClarifications(id).catch(() => []),
    listActivities(id, 'business').catch(() => []),
    listActivities(id, 'audit').catch(() => []),
    listItemSessions(id).catch(() => []),
  ]);
  clarifications.value = cls;
  businessActivities.value = biz;
  auditActivities.value = audit;
  sessions.value = sess;
  // 结论卡片上的「继续追问」指向最新一条分析会话。
  analysisSessionId.value = sess.find((entry) => entry.kind === 'analysis')?.id || '';
}

/** 父项/子项关系：子项取父项做面包屑，大项取子项做 tab。 */
async function loadRelations(detail: SopItem) {
  children.value = [];
  parentItem.value = null;
  if (detail.is_big) {
    children.value = await listChildren(detail.id).catch(() => []);
    return;
  }
  if (detail.parent_id) {
    parentItem.value = await getItem(detail.parent_id).catch(() => null);
  }
}

/** 在同一个抽屉里切到另一条事项（父项 ↔ 子项）：由父级换 id 触发重载。 */
function openItemById(id: string) {
  emit('open', id);
}

/** 大项批量触发：走后端 bulk-launch 一次请求，子项模板与跳过口径都由后端判定。 */
async function launchChildren() {
  if (!item.value) return;
  // 终态子事项不参与批量触发（需先重新打开），提前提示避免误解为「运行中跳过」
  const terminal = children.value.filter((kid) => isTerminalItemStatus(kid.status));
  if (terminal.length) {
    MessagePlugin.info(t('sop.items.bulkSkippedTerminal', { n: terminal.length }));
  }
  const ids = children.value
    .filter((kid) => !isTerminalItemStatus(kid.status))
    .map((kid) => kid.id);
  if (!ids.length) return;
  busy.value = true;
  try {
    const result = await bulkLaunchItems(ids);
    if (result.started.length) {
      MessagePlugin.success(t('sop.items.bulkStarted', { n: result.started.length }));
    }
    const skipped = result.skipped.length + result.failed.length;
    if (skipped) MessagePlugin.info(t('sop.items.bulkSkipped', { n: skipped }));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.launchFailed'));
  } finally {
    busy.value = false;
  }
}

async function launchChild(kid: SopItemWithDerived) {
  const mode = kid.template_mode || (kid.template_id ? 'custom' : 'default');
  if (mode === 'none') {
    MessagePlugin.warning(t('sop.items.manualCannotLaunch'));
    return;
  }
  const templateId = mode === 'custom' ? kid.template_id : store.currentProject?.default_template_id || '';
  if (!templateId) {
    MessagePlugin.warning(t('sop.items.noTemplate'));
    return;
  }
  launchingChildId.value = kid.id;
  try {
    await createRun({ item_id: kid.id, template_id: templateId });
    MessagePlugin.success(t('sop.items.launchStarted', { no: kid.no || kid.title }));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.launchFailed'));
  } finally {
    launchingChildId.value = '';
  }
}

/** 终态子事项（已完成/已关闭）不能直接触发，需先重新打开。 */
const isTerminalStatus = isTerminalItemStatus;

/** 重新打开子事项：按状态机最短路径回到 todo（done 需先经 closed）。 */
async function reopenChild(kid: SopItemWithDerived) {
  reopeningChildId.value = kid.id;
  try {
    for (const step of reopenItemPath(kid.status)) {
      await setItemStatus(kid.id, step);
    }
    MessagePlugin.success(t('sop.items.reopenStarted', { no: kid.no || kid.title }));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.reopenFailed'));
  } finally {
    reopeningChildId.value = '';
  }
}

function askDetach(kid: SopItemWithDerived) {
  if (!item.value) return;
  confirmDanger({
    title: t('sop.split.detach'),
    body: t('sop.split.detachConfirm'),
    confirmText: t('sop.split.detach'),
    onConfirm: async () => {
      try {
        await detachChild(item.value!.id, kid.id);
        MessagePlugin.success(t('sop.split.detached'));
        await load();
        emit('changed');
      } catch (error: any) {
        MessagePlugin.error(error?.message || t('sop.split.detachFailed'));
      }
    },
  });
}

watch(
  () => props.itemId,
  async (id) => {
    activeTab.value = 'overview';
    mergedView.value = false;
    retryContext.value = '';
    aiCollapsed.value = false;
    descCollapsed.value = false;
    editingOverview.value = false;
    analysisVisible.value = false;
    if (id) await load();
    else item.value = null;
  },
  { immediate: true },
);

/**
 * AI 分析：统一走内嵌对话弹窗（首轮分析 + 多轮追问），不再跳到平台通用对话页。
 * autoStart=true 时弹窗打开即重跑一轮分析（底部「AI 分析」入口）。
 */
function openAnalysisDialog(autoStart: boolean) {
  analysisAutoStart.value = autoStart;
  analysisVisible.value = true;
}

/** 弹窗首轮分析已回写事项：同步卡片结论并刷新会话清单。 */
function onAnalysisUpdated(content: string) {
  if (!item.value) return;
  item.value = {
    ...item.value,
    domain_data: { ...(item.value.domain_data || {}), ai_analysis: content },
  };
  emit('changed');
  void listItemSessions(item.value.id)
    .then((list) => {
      sessions.value = list;
      analysisSessionId.value = list.find((entry) => entry.kind === 'analysis')?.id || analysisSessionId.value;
    })
    .catch(() => undefined);
}

/** 进入概览编辑：把当前值灌进草稿，取消时原值不受影响。 */
function startEditingOverview() {
  const it = item.value;
  if (!it) return;
  overviewDraft.title = it.title || '';
  overviewDraft.description = it.description || '';
  overviewDraft.source = it.source || '';
  overviewDraft.proposer = it.proposer || '';
  overviewDraft.priority = it.priority || '';
  overviewDraft.kind = it.kind || '';
  overviewDraft.template_binding = templateBindingOf(it);
  overviewDraft.context_isolated = !!it.context_isolated;
  editingOverview.value = true;
}

/** 保存概览字段：一次 PATCH 提交，成功后以服务端回包为准刷新。 */
async function saveOverview() {
  const it = item.value;
  if (!it) return;
  const title = overviewDraft.title.trim();
  if (!title) {
    MessagePlugin.warning(t('sop.create.titleRequired'));
    return;
  }
  busy.value = true;
  try {
    const updated = await updateItem(it.id, {
      title,
      description: overviewDraft.description,
      source: overviewDraft.source,
      proposer: overviewDraft.proposer.trim(),
      priority: overviewDraft.priority,
      kind: overviewDraft.kind,
      ...templatePayloadOf(overviewDraft.template_binding),
      context_isolated: overviewDraft.context_isolated,
    });
    item.value = { ...it, ...updated };
    editingOverview.value = false;
    MessagePlugin.success(t('sop.drawer.overviewSaved'));
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.drawer.overviewSaveFailed'));
  } finally {
    busy.value = false;
  }
}

/** 打开一条会话（分析/节点会话都用现有对话页，不另造页面）。 */
function openSession(sessionId: string) {
  if (!sessionId) return;
  emit('close');
  void router.push({ name: 'chat', params: { chatid: sessionId } });
}

function openRunDetail(runId: string) {
  void router.push({ name: 'sopRunDetail', params: { id: runId } });
}

/** 失败重试：把补充上下文写进运行，再让引擎重试（后端 retry 即从失败节点续跑）。 */
async function retryLatestRun() {
  if (!latestRunId.value) return;
  busy.value = true;
  try {
    if (retryContext.value.trim()) {
      await addHumanContext(latestRunId.value, retryContext.value.trim());
    }
    const { retryRun } = await import('@/api/sop');
    await retryRun(latestRunId.value);
    MessagePlugin.success(t('sop.drawer.retryStarted'));
    retryContext.value = '';
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.drawer.retryFailed'));
  } finally {
    busy.value = false;
  }
}

/** 重新打开当前事项（终态 → todo），成功后即可再次触发。 */
async function reopenCurrent() {
  if (!item.value) return;
  busy.value = true;
  try {
    for (const step of reopenItemPath(item.value.status)) {
      await setItemStatus(item.value.id, step);
    }
    MessagePlugin.success(t('sop.items.reopenStarted', { no: item.value.no || item.value.title }));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.reopenFailed'));
  } finally {
    busy.value = false;
  }
}

/** 整条重触发：新 run 冻结新快照，旧 run 保留为历史。大项由后端 400 拦截。 */
async function relaunch() {
  if (!item.value) return;
  // 终态事项不能直接重触发（后端同样会拒绝），先引导重新打开
  if (isTerminalStatus(item.value.status)) {
    MessagePlugin.warning(t('sop.items.reopenFirst'));
    return;
  }
  if ((item.value.template_mode || (item.value.template_id ? 'custom' : 'default')) === 'none') {
    MessagePlugin.warning(t('sop.items.manualCannotLaunch'));
    return;
  }
  busy.value = true;
  try {
    await apiRelaunch(item.value.id);
    MessagePlugin.success(t('sop.drawer.relaunched'));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.items.launchFailed'));
  } finally {
    busy.value = false;
  }
}

const docPreview = ref<SopArtifact | null>(null);
const docPreviewVisible = ref(false);

function previewArtifact(artifact: SopArtifact) {
  docPreview.value = artifact;
  docPreviewVisible.value = true;
}

function onDocIngested(updated: SopArtifact) {
  artifacts.value = artifacts.value.map((art) => (art.id === updated.id ? updated : art));
  docPreview.value = updated;
}

/** 澄清问答按行拆开：AI 答案是一段带换行的「1. 问题… / 回答：…」，整段直出会糊成一坨。 */
function clarifyLines(text: string): string[] {
  return (text || '')
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
}

/** 「回答：」行：缩进显示，和上面的问题行配成一组。 */
function isAnswerLine(line: string): boolean {
  return /^回答\s*[:：]/.test(line) || line.startsWith('（推测答案：');
}

/** 待答复的 Q 会把 AI 推测答案括在问题末尾，拆出来单独一行，避免问题和答案挤成一段。 */
function questionLines(text: string): string[] {
  const raw = (text || '').trim();
  const guessAt = raw.indexOf('（推测答案：');
  if (guessAt <= 0) return clarifyLines(raw);
  return [raw.slice(0, guessAt).trim(), raw.slice(guessAt)];
}

/** 「1. / 2.」编号行：作为一条问答的起点，前面留出组间距。 */
function isQaItem(line: string): boolean {
  return /^\d+\s*[.、]/.test(line);
}

async function submitAnswer(clarificationId: string) {
  if (!item.value) return;
  const answer = (answerDrafts[clarificationId] || '').trim();
  if (!answer) return;
  busy.value = true;
  try {
    await answerClarification(item.value.id, clarificationId, answer);
    answerDrafts[clarificationId] = '';
    MessagePlugin.success(t('sop.drawer.answeredDone'));
    await load();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.drawer.answerFailed'));
  } finally {
    busy.value = false;
  }
}

async function generateClarificationsForItem() {
  if (!item.value) return;
  busy.value = true;
  try {
    await generateClarifications(item.value.id);
    await load();
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.drawer.clarifyFailed'));
  } finally {
    busy.value = false;
  }
}

async function saveOutcome() {
  if (!item.value) return;
  busy.value = true;
  try {
    await apiSetOutcome(item.value.id, {
      value_achieved: outcomeForm.value_achieved,
      summary: outcomeForm.summary.trim(),
    });
    MessagePlugin.success(t('sop.drawer.outcomeSaved'));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.drawer.outcomeFailed'));
  } finally {
    busy.value = false;
  }
}

function askDelete() {
  if (!item.value) return;
  const target = item.value;
  confirmDanger({
    title: t('sop.drawer.deleteTitle'),
    body: t('sop.drawer.deleteConfirm', { title: target.title }),
    confirmText: t('common.delete'),
    onConfirm: async () => {
      try {
        await deleteItem(target.id);
        MessagePlugin.success(t('sop.drawer.deleted'));
        emit('changed');
        emit('close');
      } catch (error: any) {
        MessagePlugin.error(error?.message || t('sop.drawer.deleteFailed'));
      }
    },
  });
}

/** 验收通过：把事项推进到「已完成」（状态机允许 in_progress/in_review → done）。 */
async function acceptRun() {
  if (!item.value) return;
  busy.value = true;
  try {
    await setItemStatus(item.value.id, 'done');
    MessagePlugin.success(t('sop.drawer.accepted'));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.drawer.acceptFailed'));
  } finally {
    busy.value = false;
  }
}

/** 快捷关闭：后端按状态机最短合法路径推进到 closed，失败时透出白话原因。 */
async function closeItem() {
  if (!item.value) return;
  busy.value = true;
  try {
    await apiCloseItem(item.value.id);
    MessagePlugin.success(t('sop.drawer.closed'));
    await load();
    emit('changed');
  } catch (error: any) {
    MessagePlugin.error(error?.message || t('sop.drawer.closeFailed'));
  } finally {
    busy.value = false;
  }
}
</script>

<style lang="less" scoped src="./sopItemDrawer.less"></style>

<style lang="less">
/* 抽屉外壳由 TDesign 渲染（Teleport 到 body），scoped 样式够不到，外壳尺寸与内外边距在这里统一 */
.sop-item-drawer {
  border-left: 1px solid var(--sop-line-2);

  .t-drawer__header {
    align-items: flex-start;
    min-height: auto;
    /* 右侧留出关闭按钮的位置，避免长标题被图标压住 */
    padding: 16px 46px 13px 24px;
    margin-bottom: 0;
    border-bottom: 1px solid var(--sop-line);
  }

  /* 抽屉内容自己排版（标签条 + 分页面板），body 不再加内边距 */
  .t-drawer__body {
    padding: 0;
  }

  /* 头部是三段式，关闭按钮跟顶部对齐而不是按固定头高居中 */
  .t-drawer__close-btn {
    top: 15px;
    right: 18px;
    width: var(--app-space-6);
    height: var(--app-space-6);
    border-radius: var(--app-radius-sm);
    color: var(--sop-muted);

    &:hover {
      background: var(--sop-surface-mute);
      color: var(--sop-ink);
    }
  }

  .t-drawer__footer {
    padding: 11px 24px;
    border-top: 1px solid var(--sop-line);

    .t-button {
      margin-left: 0;
    }
  }
}
</style>
