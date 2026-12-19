<template>
  <aside class="sop-inspector">
    <header class="sop-inspector-head">
      <span class="sop-type" :class="`is-${node.type}`">{{ typeLabel }}</span>
      <t-button size="small" variant="outline" :disabled="readonly" @click="emit('ai-configure', node.id)">
        ✦ {{ $t('sop.insp.aiConfigure') }}
      </t-button>
    </header>

    <label class="sop-field">
      <span>{{ $t('sop.insp.stepName') }}</span>
      <t-input :model-value="node.name" @update:model-value="update('name', $event)" />
    </label>

    <!-- ① 由谁执行（仅智能体节点） -->
    <section v-if="sectionEnabled(node.type, 'executor')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('executor') }}</i>
        <b>{{ $t('sop.insp.step1') }}</b>
      </header>

      <t-radio-group class="sop-choice" :model-value="node.executor.kind" variant="default-filled" :disabled="readonly" @update:model-value="onExecutorChange">
        <t-radio-button value="platform_agent">{{ $t('sop.insp.execAgent') }}</t-radio-button>
        <t-radio-button value="cli">{{ $t('sop.insp.execCli') }}</t-radio-button>
      </t-radio-group>

      <template v-if="node.executor.kind === 'cli'">
        <div class="sop-cols2">
          <label class="sop-field">
            <span>{{ $t('sop.insp.cliKind') }}</span>
            <t-select :model-value="node.executor.cli_kind || ''" :options="cliOptions" :disabled="readonly"
              @update:model-value="updateExecutor('cli_kind', $event)" />
          </label>
          <label class="sop-field">
            <span>
              {{ $t('sop.insp.model') }}
              <SopHelpTip :text="$t('sop.insp.modelTip')" />
            </span>
            <t-select :model-value="node.executor.model || ''" :options="modelOptions" :disabled="readonly"
              @update:model-value="updateExecutor('model', $event)" />
          </label>
        </div>
        <small v-if="cliUnavailable" class="sop-hint">{{ $t('sop.insp.cliEmpty') }}</small>
        <label class="sop-field">
          <span>{{ $t('sop.insp.roleOptional') }}</span>
          <t-select :model-value="node.executor.role_id || ''" :options="roleOptions" clearable :disabled="readonly"
            @update:model-value="updateExecutor('role_id', $event)" />
        </label>
        <div class="sop-cols2">
          <label class="sop-field">
            <span>
              {{ $t('sop.insp.kbScope') }}
              <SopHelpTip :text="$t('sop.insp.kbScopeTip')" />
            </span>
            <t-select :model-value="node.executor.kb_scope || 'project'" :options="kbScopeOptions" :disabled="readonly"
              @update:model-value="updateExecutor('kb_scope', $event)" />
          </label>
          <label v-if="node.executor.kb_scope === 'custom'" class="sop-field">
            <span>{{ $t('sop.insp.kbPick') }}</span>
            <t-select v-model="customKbIds" multiple :options="kbOptions" :disabled="readonly"
              @update:model-value="updateExecutor('kb_ids', $event)" />
          </label>
        </div>
        <small class="sop-hint">{{ $t('sop.insp.privateHome') }}</small>
      </template>

      <template v-else>
        <label class="sop-field">
          <span>{{ $t('sop.insp.role') }}</span>
          <t-select :model-value="node.executor.agent_id || ''" :options="roleOptions" :disabled="readonly"
            @update:model-value="updateExecutor('agent_id', $event)" />
        </label>
        <div v-if="!node.executor.agent_id" class="sop-hint">
          {{ $t('sop.insp.noRoleSkills') }}
        </div>
      </template>
    </section>

    <!-- ② 做什么（仅智能体节点） -->
    <section v-if="sectionEnabled(node.type, 'task')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('task') }}</i>
        <b>{{ $t('sop.insp.step2') }}</b>
        <SopHelpTip :text="$t('sop.insp.step2Tip')" />
      </header>
      <textarea
        class="sop-textarea"
        rows="5"
        :value="node.task_prompt"
        :readonly="readonly"
        :placeholder="$t('sop.insp.taskPromptPlaceholder')"
        @input="update('task_prompt', textValue($event))"
      />
      <label class="sop-field">
        <span>{{ $t('sop.insp.taskRefs') }}</span>
        <SopMultiSelect
          :options="stepOptions"
          :model-value="node.task_refs || []"
          :all-label="$t('sop.insp.taskRefsAll')"
          :placeholder="$t('sop.insp.taskRefsNone')"
          @update:model-value="update('task_refs', $event || [])"
        />
      </label>
    </section>

    <!-- ③ 规则与能力（仅智能体节点） -->
    <section v-if="sectionEnabled(node.type, 'capabilities')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('capabilities') }}</i>
        <b>{{ $t('sop.insp.step3') }}</b>
        <SopHelpTip :text="$t('sop.insp.step3Tip')" />
      </header>
      <div class="sop-rules">
        {{ $t('sop.insp.roleRulesHint') }}
      </div>
      <textarea
        class="sop-textarea"
        rows="3"
        :value="node.extra_rules"
        :readonly="readonly"
        :placeholder="$t('sop.insp.extraRulesPlaceholder')"
        @input="update('extra_rules', textValue($event))"
      />
      <label class="sop-field">
        <span>{{ $t('sop.insp.skills') }}</span>
        <!-- null（历史/后端「角色全部技能」）在界面上按「一个都没勾」呈现，避免默认全选 -->
        <SopMultiSelect
          :options="skillOptions"
          :model-value="node.skills || []"
          :all-label="$t('sop.insp.skillsAll')"
          :placeholder="$t('sop.insp.skillsNone')"
          @update:model-value="update('skills', $event)"
        />
      </label>
      <label class="sop-field">
        <span>{{ $t('sop.insp.mcp') }}</span>
        <SopMultiSelect
          :options="mcpOptions"
          :model-value="node.mcp || []"
          :all-label="$t('sop.insp.mcpAll')"
          :placeholder="$t('sop.insp.mcpNone')"
          @update:model-value="update('mcp', $event || [])"
        />
      </label>
      <!-- 平台智能体走内置联网工具，本机 CLI 通过 Know MCP 的 web_search 工具使用 -->
      <div class="sop-switchrow">
        <t-switch :value="!!node.web_search_enabled" :disabled="readonly"
          @change="update('web_search_enabled', $event)" />
        <span>{{ $t('sop.insp.webSearch') }}</span>
        <SopHelpTip :text="$t('sop.insp.webSearchTip')" />
      </div>
    </section>

    <!-- 脚本节点：只配置脚本本身 -->
    <section v-if="sectionEnabled(node.type, 'script')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('script') }}</i>
        <b>{{ $t('sop.insp.scriptTitle') }}</b>
      </header>
      <div class="sop-cols2">
        <label class="sop-field">
          <span>{{ $t('sop.insp.scriptLanguage') }}</span>
          <t-select :model-value="'shell'" :options="scriptLanguageOptions" disabled />
        </label>
        <label class="sop-field">
          <span>{{ $t('sop.insp.scriptScope') }}</span>
          <t-select :model-value="'run'" :options="scriptScopeOptions" disabled />
        </label>
      </div>
      <textarea
        class="sop-textarea mono"
        rows="8"
        :value="node.script || ''"
        :readonly="readonly"
        placeholder="printf 'passed\n'"
        @input="update('script', textValue($event))"
      />
      <small class="sop-hint">{{ $t('sop.insp.scriptRunHint') }}</small>
    </section>

    <!-- 预览构建：构建命令 + 入口页 -->
    <section v-if="sectionEnabled(node.type, 'previewBuild')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('previewBuild') }}</i>
        <b>{{ $t('sop.insp.previewBuildTitle') }}</b>
      </header>
      <label class="sop-field">
        <span>{{ $t('sop.insp.previewEntry') }}</span>
        <t-input :model-value="node.preview_entry || ''" :disabled="readonly"
          :placeholder="$t('sop.insp.previewEntryPlaceholder')"
          @update:model-value="updatePreviewEntry($event)" />
      </label>
      <label class="sop-field">
        <span>{{ $t('sop.insp.previewBuildCommand') }}</span>
        <textarea
          class="sop-textarea mono"
          rows="5"
          :value="node.script || ''"
          :readonly="readonly"
          placeholder="npm ci && npm run build"
          @input="update('script', textValue($event))"
        />
      </label>
      <small class="sop-hint">{{ $t('sop.insp.previewBuildHint') }}</small>
    </section>

    <!-- 动作节点：确定性外部动作（HTTP / 通知 / 知识库写入） -->
    <section v-if="sectionEnabled(node.type, 'action')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('action') }}</i>
        <b>动作配置</b>
      </header>
      <label class="sop-field">
        <span>动作类型</span>
        <t-select :model-value="actionType" :options="actionTypeOptions" :disabled="readonly"
          @update:model-value="setActionType($event)" />
      </label>
      <template v-if="actionType === 'http_request'">
        <div class="sop-cols2">
          <label class="sop-field">
            <span>请求方法</span>
            <t-select :model-value="node.action?.http?.method || 'GET'" :options="httpMethodOptions"
              :disabled="readonly" @update:model-value="updateActionHttp('method', $event)" />
          </label>
          <label class="sop-field">
            <span>连接凭据</span>
            <t-select :model-value="node.action?.credential_id || ''" :options="credentialOptions" clearable
              :disabled="readonly" @update:model-value="updateAction('credential_id', $event || '')" />
          </label>
        </div>
        <label class="sop-field">
          <span>请求地址（支持 input.xxx 占位符）</span>
          <t-input :model-value="node.action?.http?.url || ''" :disabled="readonly"
            placeholder="https://api.example.com/notify" @update:model-value="updateActionHttp('url', $event)" />
        </label>
        <label class="sop-field">
          <span>请求体</span>
          <textarea class="sop-textarea mono" rows="4" :value="node.action?.http?.body || ''" :readonly="readonly"
            @input="updateActionHttp('body', textValue($event))" />
        </label>
      </template>
      <template v-else-if="actionType === 'notify'">
        <label class="sop-field">
          <span>通知标题</span>
          <t-input :model-value="node.action?.notify?.title || ''" :disabled="readonly"
            placeholder="例如：周度巡检已完成" @update:model-value="updateActionNotify('title', $event)" />
        </label>
        <label class="sop-field">
          <span>通知正文（支持 input.xxx 占位符）</span>
          <textarea class="sop-textarea" rows="3" :value="node.action?.notify?.body || ''" :readonly="readonly"
            @input="updateActionNotify('body', textValue($event))" />
        </label>
        <label class="sop-field">
          <span>发送渠道</span>
          <t-select :model-value="node.action?.notify?.channel || 'both'" :options="notifyChannelOptions"
            :disabled="readonly" @update:model-value="updateActionNotify('channel', $event)" />
        </label>
        <small class="sop-hint">收件人留空时默认通知运行创建者；系统定时轮次会回落到事项负责人。</small>
      </template>
      <template v-else-if="actionType === 'kb_ingest'">
        <label class="sop-field">
          <span>目标知识库 ID（支持 input.kb_id）</span>
          <t-input :model-value="node.action?.kb_ingest?.kb_id || ''" :disabled="readonly"
            placeholder="知识库 ID，或占位符 input 参数" @update:model-value="updateActionKBIngest('kb_id', $event)" />
        </label>
        <label class="sop-field">
          <span>文档标题</span>
          <t-input :model-value="node.action?.kb_ingest?.title || ''" :disabled="readonly"
            placeholder="例如：周度项目巡检报告" @update:model-value="updateActionKBIngest('title', $event)" />
        </label>
        <label class="sop-field">
          <span>上游文件名（与正文二选一）</span>
          <t-input :model-value="node.action?.kb_ingest?.file || ''" :disabled="readonly"
            placeholder="例如：weekly-inspection.md" @update:model-value="updateActionKBIngest('file', $event)" />
        </label>
        <label class="sop-field">
          <span>正文（可选）</span>
          <textarea class="sop-textarea" rows="3" :value="node.action?.kb_ingest?.content || ''" :readonly="readonly"
            @input="updateActionKBIngest('content', textValue($event))" />
        </label>
      </template>
      <div class="sop-cols2">
        <label class="sop-field">
          <span>成功分支标签（route）</span>
          <t-input :model-value="node.action?.route_on_success || ''" :disabled="readonly"
            placeholder="可选，如 ok" @update:model-value="updateAction('route_on_success', $event)" />
        </label>
        <label class="sop-field">
          <span>失败分支标签（route）</span>
          <t-input :model-value="node.action?.route_on_failure || ''" :disabled="readonly"
            placeholder="可选，如 failed" @update:model-value="updateAction('route_on_failure', $event)" />
        </label>
      </div>
      <small class="sop-hint">动作节点是确定性步骤：不调用模型，按配置执行并把结果写入运行证据；配置分支标签后可在出边按条件路由。</small>
    </section>

    <!-- 人工关口：需要确认什么 -->
    <section v-if="sectionEnabled(node.type, 'confirm')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('confirm') }}</i>
        <b>{{ $t('sop.insp.confirmTitle') }}</b>
      </header>
      <label class="sop-field">
        <span>{{ $t('sop.insp.confirmWhat') }}</span>
        <textarea
          class="sop-textarea"
          rows="5"
          :value="node.approver_hint || ''"
          :readonly="readonly"
          :placeholder="$t('sop.insp.confirmWhatPlaceholder')"
          @input="update('approver_hint', textValue($event))"
        />
      </label>
      <small class="sop-hint">{{ $t('sop.insp.approvalHint') }}</small>
    </section>

    <!-- 人工关口：默认打回与超时 -->
    <section v-if="sectionEnabled(node.type, 'approvalPolicy')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('approvalPolicy') }}</i>
        <b>{{ $t('sop.insp.approvalPolicy') }}</b>
      </header>
      <label class="sop-field">
        <span>{{ $t('sop.insp.approverUsers') }}</span>
        <SopMultiSelect
          :options="memberOptions"
          :model-value="node.approver_user_ids || []"
          :all-label="$t('sop.insp.approverAll')"
          :placeholder="$t('sop.insp.approverNone')"
          @update:model-value="update('approver_user_ids', $event || [])"
        />
      </label>
      <small class="sop-hint">{{ $t('sop.insp.approverUsersHint') }}</small>
      <label class="sop-field">
        <span>{{ $t('sop.insp.escalateTo') }}</span>
        <SopMultiSelect
          :options="memberOptions"
          :model-value="node.escalate_to || []"
          :all-label="$t('sop.insp.approverAll')"
          :placeholder="$t('sop.insp.escalateNone')"
          @update:model-value="update('escalate_to', $event || [])"
        />
      </label>
      <small class="sop-hint">{{ $t('sop.insp.escalateToHint') }}</small>
      <label class="sop-field">
        <span>{{ $t('sop.insp.defaultRejectTo') }}</span>
        <t-select :model-value="node.reject_to || ''" :options="rejectTargetOptions" clearable :disabled="readonly"
          @update:model-value="update('reject_to', $event || '')" />
      </label>
      <small class="sop-hint">{{ $t('sop.insp.defaultRejectToHint') }}</small>
      <div class="sop-cols2">
        <label class="sop-field">
          <span>{{ $t('sop.insp.approvalTimeout') }}</span>
          <t-input-number :model-value="node.approval_timeout_hours || 0" :min="0" :disabled="readonly"
            @update:model-value="update('approval_timeout_hours', Number($event) || 0)" />
        </label>
        <label class="sop-field">
          <span>{{ $t('sop.insp.approvalAction') }}</span>
          <t-select :model-value="node.approval_timeout_action || 'notify'" :options="approvalActionOptions"
            :disabled="readonly" @update:model-value="update('approval_timeout_action', $event)" />
        </label>
      </div>
    </section>

    <!-- 子流程：要跑的 SOP -->
    <section v-if="sectionEnabled(node.type, 'childSop')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('childSop') }}</i>
        <b>{{ $t('sop.insp.childSopTitle') }}</b>
      </header>
      <label class="sop-field">
        <span>{{ $t('sop.insp.childTemplate') }}</span>
        <t-select :model-value="node.child_template_id || ''" :options="templateOptions" clearable :disabled="readonly"
          @update:model-value="update('child_template_id', $event)" />
      </label>
      <small class="sop-hint">{{ $t('sop.insp.childSopHint') }}</small>
    </section>

    <!-- 产物：智能体/脚本是「产出」，子流程是「交给下一步」；人工关口不渲染 -->
    <section v-if="sectionEnabled(node.type, 'artifacts')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('artifacts') }}</i>
        <b>{{ artifactsTitle }}</b>
        <SopHelpTip :text="isHandoff ? $t('sop.insp.handoffArtifactsHint') : $t('sop.insp.step4Tip')" />
      </header>

      <!-- 完成状态说明：执行器上报只作为快速通道，最终结论由产物与内容校验决定 -->
      <div v-if="node.type === 'agent'" class="sop-card">
        <div class="sop-card-title">{{ $t('sop.insp.reportStatus') }}</div>
        <small class="sop-hint">{{ $t('sop.insp.reportStatusHint') }}</small>
      </div>

      <div class="sop-card">
        <div class="sop-card-title">
          {{ $t('sop.insp.artifacts') }}
          <t-button size="small" variant="text" :disabled="readonly" @click="addArtifact">＋</t-button>
        </div>
        <div v-for="(artifact, index) in node.artifact_outputs || []" :key="index" class="sop-artifact">
          <t-input :model-value="artifact.name" :disabled="readonly" :placeholder="$t('sop.insp.artifactName')"
            @update:model-value="updateArtifact(index, 'name', $event)" />
          <t-select :model-value="artifact.media_type || 'text/markdown'" :options="formatOptions" :disabled="readonly"
            @update:model-value="updateArtifact(index, 'media_type', $event)" />
          <!-- 子流程交给下一步：只关心格式与是否必需，不做门禁校验 -->
          <label v-if="isHandoff" class="sop-inline-check">
            <t-checkbox :checked="artifact.required !== false" :disabled="readonly"
              @change="updateArtifactRequired(index, $event)" />
            <span>{{ $t('sop.insp.artifactRequired') }}</span>
          </label>
          <!-- 脚本/预览：文件由脚本自己写，路径必须可填 -->
          <t-input v-else-if="node.type !== 'agent'" :model-value="artifact.path" :disabled="readonly"
            :placeholder="$t('sop.insp.artifactPath')"
            @update:model-value="updateArtifactPath(index, $event)" />
          <template v-else>
            <small class="sop-hint sop-artifact-path">
              {{ $t('sop.insp.artifactPathPreview', { path: artifact.path }) }}
            </small>
            <label class="sop-inline-check">
              <t-checkbox :checked="artifact.judge !== false" :disabled="readonly"
                @change="updateArtifactJudge(index, $event)" />
              <span>{{ $t('sop.insp.artifactJudge') }}</span>
            </label>
            <!-- 存量模板的旧校验方式：行为不变，仅提示，不再提供编辑 -->
            <small v-if="legacyCheckNote(artifact)" class="sop-hint">{{ legacyCheckNote(artifact) }}</small>
          </template>
          <t-button size="small" variant="text" theme="danger" :disabled="readonly" @click="removeArtifact(index)">
            {{ $t('common.remove') }}
          </t-button>
        </div>
        <div v-if="!(node.artifact_outputs || []).length" class="sop-hint">
          {{ isHandoff ? $t('sop.insp.handoffArtifactsHint') : $t('sop.insp.noArtifacts') }}
        </div>
      </div>

      <template v-if="!isHandoff">
        <div v-if="node.type === 'agent'" class="sop-card">
          <div class="sop-card-title">
            {{ $t('sop.insp.acceptanceTitle') }}
            <t-button size="small" variant="text" :disabled="readonly" @click="addCriterion">＋</t-button>
          </div>
          <div v-for="(criterion, index) in node.acceptance_criteria || []" :key="index" class="sop-artifact">
            <t-input :model-value="criterion" :disabled="readonly"
              :placeholder="$t('sop.insp.acceptancePlaceholder')"
              @update:model-value="updateCriterion(index, $event)" />
            <t-button size="small" variant="text" theme="danger" :disabled="readonly" @click="removeCriterion(index)">
              {{ $t('common.remove') }}
            </t-button>
          </div>
          <div v-if="!(node.acceptance_criteria || []).length" class="sop-hint">
            {{ $t('sop.insp.acceptanceEmpty') }}
          </div>
        </div>

        <div class="sop-switchrow">
          <!-- TDesign Switch 用 :value 时只发 update:value/change，不发 update:model-value，必须监听 change -->
          <t-switch :value="!!node.auto_ingest" :disabled="readonly" @change="update('auto_ingest', $event)" />
          <span>{{ $t('sop.insp.autoIngest') }}</span>
        </div>
      </template>
    </section>

    <!-- 汇合策略：条件分支后的汇聚节点如何启动 -->
    <section v-if="sectionEnabled(node.type, 'failure') && incomingCount > 1" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">·</i>
        <b>汇合策略</b>
      </header>
      <label class="sop-field">
        <span>多个上游分支汇合时</span>
        <t-select :model-value="node.join_policy || 'all_success'" :options="joinPolicyOptions" :disabled="readonly"
          @update:model-value="update('join_policy', $event)" />
      </label>
      <small class="sop-hint">条件分支后的汇合节点建议选「至少一个成功且没有失败」，否则未选中分支被跳过时汇合节点也会被跳过。</small>
    </section>

    <!-- 失败后：人工关口不适用（由确认人当场决定） -->
    <section v-if="sectionEnabled(node.type, 'failure')" class="sop-step">
      <header class="sop-step-head">
        <i class="sop-step-no">{{ stepNo('failure') }}</i>
        <b>{{ $t('sop.insp.step5') }}</b>
        <SopHelpTip :text="failureHelpText(node.on_failure)" />
      </header>
      <div class="sop-fail-grid">
        <button
          v-for="option in failureOptions"
          :key="option.value"
          type="button"
          class="sop-fail-card"
          :class="{ on: node.on_failure === option.value }"
          :disabled="readonly"
          @click="update('on_failure', option.value)"
        >
          <b>{{ option.icon }} {{ option.label }}</b>
          <span>{{ option.hint }}</span>
        </button>
      </div>

      <div v-if="node.on_failure === 'loop' && node.type !== 'sop'" class="sop-cols2">
        <label class="sop-field">
          <span>{{ $t('sop.insp.maxAttempts') }}</span>
          <t-input-number :model-value="node.max_attempts" :min="1" :max="10" :disabled="readonly"
            @update:model-value="update('max_attempts', Number($event) || 3)" />
        </label>
      </div>

      <div v-if="node.on_failure === 'reject'" class="sop-field">
        <span>{{ $t('sop.insp.rejectTo') }}</span>
        <t-select :model-value="node.reject_to || ''" :options="candidates" :disabled="readonly"
          @update:model-value="update('reject_to', $event)" />
      </div>

      <div class="sop-cols2">
        <label class="sop-field">
          <span>{{ $t('sop.insp.maxReworks') }}</span>
          <t-input-number :model-value="node.max_reworks" :min="0" :max="10" :disabled="readonly"
            @update:model-value="update('max_reworks', Number($event) || 0)" />
        </label>
        <label v-if="node.type !== 'sop'" class="sop-field">
          <span>{{ $t('sop.insp.timeout') }}</span>
          <t-input-number :model-value="node.timeout_minutes" :min="1" :max="1440" :disabled="readonly"
            @update:model-value="update('timeout_minutes', Number($event) || 60)" />
        </label>
      </div>

      <div v-if="node.type === 'agent'" class="sop-switchrow">
        <t-switch :value="!!node.carry_over" :disabled="readonly" @change="update('carry_over', $event)" />
        <span>{{ $t('sop.insp.carryOver') }}</span>
      </div>
    </section>
  </aside>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { storeToRefs } from 'pinia';
import type { SopArtifactOutput, SopDefinition, SopNode, SopNodeAction } from '@/api/sop';
import { listConnectionCredentials, type SopConnectionCredential } from '@/api/sop';
import { fetchAllTenantMembers, type TenantMember } from '@/api/tenant/members';
import { useAuthStore } from '@/stores/auth';
import { useSopStore } from '@/stores/sop';
import SopHelpTip from './SopHelpTip.vue';
import SopMultiSelect from './SopMultiSelect.vue';
import { ARTIFACT_FORMATS, defaultArtifactPath, failureHelpText, rejectCandidates } from '../inspector/defaults';
import {
  nodeTypeSpec,
  sectionEnabled,
  type FailureOption,
  type NodeSectionId,
} from '../inspector/nodeTypes';

const props = defineProps<{
  node: SopNode;
  def: SopDefinition;
  readonly: boolean;
  /** 角色/技能/MCP/知识库清单（设计器从真实 API 取，取不到时为空）。 */
  inventory?: {
    roles?: { value: string; label: string; skillCount?: number }[];
    skills?: { value: string; label: string }[];
    mcps?: { value: string; label: string }[];
    models?: { value: string; label: string }[];
    kbs?: { value: string; label: string }[];
    templates?: { value: string; label: string }[];
    /** 可执行的本地 CLI（已安装且已配置凭据）；undefined=未加载，退回全量清单。 */
    clis?: { value: string; label: string }[];
  };
}>();

const emit = defineEmits<{ change: [Partial<SopNode>]; 'ai-configure': [string] }>();

const { t } = useI18n();
const store = useSopStore();
const auth = useAuthStore();
const { templates } = storeToRefs(store);
const customKbIds = ref<string[]>(props.node.executor?.kb_ids || []);

// 子流程下拉需要模板清单：直接打开设计器时列表页可能还没拉过。
onMounted(() => {
  if (!templates.value.length) void store.loadTemplates();
  void loadCredentialOptions();
  void loadMemberOptions();
});

// 审批人/升级对象下拉：取租户成员（user_id 为准）；拉取失败时保留已配置 id 回显。
const tenantMembers = ref<TenantMember[]>([]);
async function loadMemberOptions() {
  const tenantId = Number(auth.currentTenantId);
  if (!Number.isFinite(tenantId) || tenantId <= 0) return;
  try {
    const members = await fetchAllTenantMembers(tenantId);
    tenantMembers.value = members.filter((member) => member.status !== 'suspended');
  } catch {
    tenantMembers.value = [];
  }
}
const memberOptions = computed(() => {
  const options = tenantMembers.value.map((member) => ({
    value: member.user_id,
    label: member.username
      ? `${member.username}${member.email ? `（${member.email}）` : ''}`
      : member.email || member.user_id,
  }));
  // 已配置但不在成员清单里的 id 也保留回显，避免下拉显示空白导致误以为没配
  const selected = [...(props.node.approver_user_ids || []), ...(props.node.escalate_to || [])];
  for (const id of selected) {
    if (id && !options.some((option) => option.value === id)) {
      options.push({ value: id, label: t('sop.insp.memberUnavailable', { id }) });
    }
  }
  return options;
});

const credentials = ref<SopConnectionCredential[]>([]);
async function loadCredentialOptions() {
  try {
    credentials.value = await listConnectionCredentials();
  } catch {
    credentials.value = [];
  }
}
const credentialOptions = computed(() => [
  { value: '', label: '不使用凭据' },
  ...credentials.value.map((c) => ({ value: c.id, label: `${c.name}（${c.kind}）` })),
]);
const actionTypeOptions = [
  { value: 'http_request', label: 'HTTP 请求' },
  { value: 'notify', label: '发送通知（站内 + IM）' },
  { value: 'kb_ingest', label: '写入知识库' },
];
const httpMethodOptions = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'].map((m) => ({ value: m, label: m }));
const joinPolicyOptions = [
  { value: 'all_success', label: '所有上游都成功（默认）' },
  { value: 'none_failed_min_one_success', label: '至少一个成功且没有失败' },
];
const incomingCount = computed(() =>
  (props.def.edges || []).filter((e) => e.target === props.node.id).length,
);
const notifyChannelOptions = [
  { value: 'both', label: '站内 + IM' },
  { value: 'inapp', label: '仅站内' },
  { value: 'im', label: '仅 IM' },
];
const actionType = computed(() => props.node.action?.type || 'http_request');
function setActionType(type: string) {
  if (props.readonly) return;
  const current = props.node.action || { type: '' };
  const next: SopNodeAction = { ...current, type };
  if (type === 'http_request' && !next.http) next.http = { method: 'GET', url: '', body: '' };
  if (type === 'notify' && !next.notify) next.notify = { title: '', body: '', channel: 'both', user_ids: [] };
  if (type === 'kb_ingest' && !next.kb_ingest) next.kb_ingest = { kb_id: '', title: '', file: '', content: '' };
  update('action', next);
}
function updateAction<K extends keyof SopNodeAction>(key: K, value: SopNodeAction[K]) {
  if (props.readonly) return;
  const current: SopNodeAction = props.node.action || { type: actionType.value };
  update('action', { ...current, [key]: value });
}
function updateActionHttp(key: string, value: unknown) {
  if (props.readonly) return;
  const current: SopNodeAction = props.node.action || { type: 'http_request' };
  update('action', { ...current, http: { ...(current.http || { url: '' }), [key]: value } as any });
}
function updateActionNotify(key: string, value: unknown) {
  if (props.readonly) return;
  const current: SopNodeAction = props.node.action || { type: 'notify' };
  update('action', { ...current, notify: { ...(current.notify || { title: '' }), [key]: value } as any });
}
function updateActionKBIngest(key: string, value: unknown) {
  if (props.readonly) return;
  const current: SopNodeAction = props.node.action || { type: 'kb_ingest' };
  update('action', { ...current, kb_ingest: { ...(current.kb_ingest || { kb_id: '' }), [key]: value } as any });
}

/** 当前节点类型定义：决定渲染哪些配置分区。 */
const spec = computed(() => nodeTypeSpec(props.node.type));
const isHandoff = computed(() => spec.value.artifactMode === 'handoff');

/** 可见分区（按类型定义顺序），用于计算步骤序号。 */
const visibleSections = computed<NodeSectionId[]>(() =>
  spec.value.sections.filter((section) => sectionEnabled(props.node.type, section)),
);

function stepNo(section: NodeSectionId): number {
  const index = visibleSections.value.indexOf(section);
  return index < 0 ? 0 : index + 1;
}

const typeLabel = computed(() => t(spec.value.labelKey));

const artifactsTitle = computed(() => {
  if (isHandoff.value) return t('sop.insp.handoffArtifacts');
  if (props.node.type === 'script') return t('sop.insp.optionalArtifacts');
  return t('sop.insp.step4');
});

const cliOptions = computed(() => {
  // 未拿到可用清单（未加载/探测失败）时保留全量候选，避免误清空用户配置
  if (!props.inventory?.clis) {
    return ['opencode', 'cursor-agent', 'agy', 'kimi', 'pi', 'dsh', 'zcode', 'claude', 'codebuddy', 'codex']
      .map((kind) => ({ value: kind, label: kind }));
  }
  const options = props.inventory.clis.map((cli) => ({ value: cli.value, label: cli.label }));
  // 已保存的 CLI 可能后来被卸载或删了凭据：保留回显，但标注不可用
  const selected = (props.node.executor?.cli_kind || '').trim();
  if (selected && !options.some((option) => option.value === selected)) {
    options.unshift({ value: selected, label: t('sop.insp.cliUnavailable', { kind: selected }) });
  }
  return options;
});

/** 没有任何「已安装 + 已配置」的 CLI 时提示去设置页处理。 */
const cliUnavailable = computed(() => !!props.inventory?.clis && props.inventory.clis.length === 0);

const modelOptions = computed(() => [
  { value: '', label: t('sop.insp.modelDefault') },
  ...(props.inventory?.models || []),
]);

/** 当前执行器已选的角色（CLI 用 role_id，平台智能体用 agent_id）。 */
const currentRoleId = computed(() =>
  props.node.executor?.kind === 'cli'
    ? props.node.executor?.role_id || ''
    : props.node.executor?.agent_id || '',
);

const roleOptions = computed(() => {
  const options = [
    { value: '', label: t('sop.insp.roleNone') },
    ...(props.inventory?.roles || []),
  ];
  // 已保存的角色可能被删除或属于内置智能体，保留回显避免下拉显示空白
  if (currentRoleId.value && !options.some((option) => option.value === currentRoleId.value)) {
    options.push({ value: currentRoleId.value, label: currentRoleId.value });
  }
  return options;
});

const kbScopeOptions = computed(() => [
  { value: 'project', label: t('sop.insp.kbProject') },
  { value: 'custom', label: t('sop.insp.kbCustom') },
  { value: 'all', label: t('sop.insp.kbAll') },
]);

const kbOptions = computed(() => props.inventory?.kbs || []);

const skillOptions = computed(() => props.inventory?.skills || []);

const mcpOptions = computed(() => props.inventory?.mcps || [{ value: 'know-kb', label: 'know-kb' }]);

/** 直接上游：有连线指向本节点（口径同后端 engine.Upstreams）。 */
const upstreamIds = computed(() => {
  const ids = new Set<string>();
  for (const edge of props.def.edges || []) {
    if (edge.target === props.node.id && edge.source) ids.add(edge.source);
  }
  return ids;
});

/**
 * 额外参考的候选步骤 = 除自己与直接上游外的节点。
 * 直接上游产物每次执行都会自动带进任务书，再勾选只会重复注入；
 * 但历史模板里已勾选的上游仍保留回显，便于用户看到并手动取消。
 */
const stepOptions = computed(() => {
  const selected = new Set(props.node.task_refs || []);
  return (props.def.nodes || [])
    .filter((node) => node.id !== props.node.id)
    .filter((node) => !upstreamIds.value.has(node.id) || selected.has(node.id))
    .map((node) => ({ value: node.id, label: node.name || node.id }));
});

const templateOptions = computed(() =>
  (templates.value || [])
    .filter((tpl) => tpl.status === 'published')
    .map((tpl) => ({ value: tpl.id, label: tpl.name })),
);

/** 脚本语言/执行范围是固定口径，用只读下拉展示，避免落一批无意义字段。 */
const scriptLanguageOptions = computed(() => [{ value: 'shell', label: 'Shell' }]);
const scriptScopeOptions = computed(() => [{ value: 'run', label: t('sop.insp.scriptScopeRun') }]);

/** 格式候选：格式决定扩展名，也就决定了路径的最后一段。 */
const formatOptions = computed(() =>
  ARTIFACT_FORMATS.map((format) => ({ value: format.value, label: t(format.labelKey) })),
);

const approvalActionOptions = computed(() => [
  { value: 'notify', label: t('sop.insp.approvalNotify') },
  { value: 'fail', label: t('sop.insp.approvalFail') },
]);

const baseFailureOptions = computed(() => [
  { value: 'loop', icon: '⟳', label: t('sop.designer.failLoop'), hint: t('sop.insp.failLoopHint') },
  { value: 'reject', icon: '↩', label: t('sop.designer.failReject'), hint: t('sop.insp.failRejectHint') },
  { value: 'human', icon: '⏸', label: t('sop.designer.failHuman'), hint: t('sop.insp.failHumanHint') },
  { value: 'fail', icon: '✕', label: t('sop.designer.failFail'), hint: t('sop.insp.failFailHint') },
]);

/** 失败策略只展示当前类型支持的选项（人工关口为空，整段不渲染）。 */
const failureOptions = computed(() =>
  baseFailureOptions.value.filter((option) =>
    spec.value.failureOptions.includes(option.value as FailureOption),
  ),
);

const candidates = computed(() =>
  rejectCandidates(props.def, props.node.id).map((node) => ({ value: node.id, label: node.name })),
);

/** 人工关口默认打回目标：额外给一个「不指定」，确认时再由确认人选择。 */
const rejectTargetOptions = computed(() => [
  { value: '', label: t('sop.insp.defaultRejectToNone') },
  ...candidates.value,
]);

function update<K extends keyof SopNode>(key: K, value: SopNode[K]) {
  if (props.readonly) return;
  emit('change', { [key]: value } as Partial<SopNode>);
}

/** 模板里统一从 textarea 取值，避免在模板表达式中写类型断言。 */
function textValue(event: Event): string {
  return (event.target as HTMLTextAreaElement).value;
}

/**
 * 入口页与产物声明联动：改入口页时把「预览入口」这条产物的路径一起改掉，
 * 否则门禁会按旧路径校验，构建成功也判失败。
 */
function updatePreviewEntry(value: string) {
  if (props.readonly) return;
  const previous = props.node.preview_entry || '';
  const outputs = (props.node.artifact_outputs || []).map((item) => (
    item.name === '预览入口' || item.path === previous
      ? { ...item, path: value, media_type: 'text/html', judge: false }
      : item
  ));
  emit('change', { preview_entry: value, artifact_outputs: outputs });
}

function updateExecutor(key: string, value: unknown) {
  if (props.readonly) return;
  emit('change', { executor: { ...props.node.executor, [key]: value === '' ? undefined : value } });
}

function onExecutorChange(kind: string) {
  if (props.readonly) return;
  emit('change', { executor: { ...props.node.executor, kind } });
}

function addArtifact() {
  if (props.readonly) return;
  const current = props.node.artifact_outputs || [];
  // 新交付物默认 Markdown，路径由名称与格式派生，用户只需改名称
  const name = t('sop.insp.artifactDefaultName', { n: current.length + 1 });
  const mediaType = 'text/markdown';
  const outputs: SopArtifactOutput[] = [
    ...current,
    {
      name,
      path: defaultArtifactPath(name, mediaType, current.map((item) => item.path)),
      media_type: mediaType,
      required: true,
      check: { type: 'exists' },
      judge: true,
    },
  ];
  update('artifact_outputs', outputs);
}

/**
 * 名称与格式是路径的来源：任一变更都要重算路径。
 * 仅智能体节点适用（脚本/预览写什么文件由脚本决定，路径保持用户填写的值）。
 * 存量模板里手改过的路径（与旧口径派生值不同）保留不覆盖，避免破坏旧模板。
 */
function updateArtifact(index: number, key: 'name' | 'media_type', value: string) {
  const current = props.node.artifact_outputs || [];
  const outputs = current.map((item, i): SopArtifactOutput => {
    if (i !== index) return item;
    const next = key === 'name' ? { ...item, name: value } : { ...item, media_type: value };
    if (props.node.type !== 'agent') return next;
    const taken = current.filter((_, j) => j !== index).map((other) => other.path);
    const derived = defaultArtifactPath(next.name, next.media_type, taken);
    // 旧值仍是「按当前字段派生」的结果时跟随更新；否则视为用户/历史自定义，保持原值
    const before = defaultArtifactPath(item.name, item.media_type, taken);
    return { ...next, path: item.path === before ? derived : item.path };
  });
  update('artifact_outputs', outputs);
}

/** 脚本/预览节点仍可手填路径（文件由脚本写出，系统无从推导）。 */
function updateArtifactPath(index: number, value: string) {
  const outputs = (props.node.artifact_outputs || []).map((item, i) =>
    i === index ? { ...item, path: value } : item,
  );
  update('artifact_outputs', outputs);
}

function updateArtifactJudge(index: number, value: boolean) {
  const outputs = (props.node.artifact_outputs || []).map((item, i) =>
    i === index ? { ...item, judge: !!value } : item,
  );
  update('artifact_outputs', outputs);
}

/** 存量模板的旧校验方式提示：行为保留，编辑器不再提供修改入口。 */
function legacyCheckNote(artifact: SopArtifactOutput): string {
  const type = artifact.check?.type;
  if (type === 'contains') return t('sop.insp.legacyCheckContains');
  if (type === 'command') return t('sop.insp.legacyCheckCommand');
  return '';
}

function updateArtifactRequired(index: number, value: boolean) {
  const outputs = (props.node.artifact_outputs || []).map((item, i) =>
    i === index ? { ...item, required: !!value } : item,
  );
  update('artifact_outputs', outputs);
}

function addCriterion() {
  if (props.readonly) return;
  update('acceptance_criteria', [...(props.node.acceptance_criteria || []), '']);
}

function updateCriterion(index: number, value: string) {
  const current = props.node.acceptance_criteria || [];
  update('acceptance_criteria', current.map((item, i) => (i === index ? value : item)));
}

function removeCriterion(index: number) {
  update('acceptance_criteria', (props.node.acceptance_criteria || []).filter((_, i) => i !== index));
}

function removeArtifact(index: number) {
  update('artifact_outputs', (props.node.artifact_outputs || []).filter((_, i) => i !== index));
}
</script>

<style lang="less" scoped src="./sopInspector.less"></style>
