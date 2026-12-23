<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  downloadCompileSkill,
  generateCompileSkill,
  getCompileSkillStatus,
  installCompileSkill,
  listCompileSkills,
} from '@/api/compile'
import type {
  CompileAsset,
  CompileSkill,
  CompileSkillInstallResponse,
  CompileSkillStatus,
} from '@/api/compile/types'
import { isNamedSandboxBackend, listSandboxConfigs } from '@/api/system'
import type { SandboxConfigRecord } from '@/api/system'
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities'
import { hostSkillTargetRecord, hostSkillsOnly } from '@/utils/skillTarget'

const props = defineProps<{ spaceId: string; assets: CompileAsset[] }>()

const skills = ref<CompileSkill[]>([])
const selectedAssetId = ref('')
const busy = ref(false)

// Skill 自动安装到沙箱配置（P2-B）
const deploymentCapabilities = useDeploymentCapabilitiesStore()
const hostOnly = computed(() =>
  hostSkillsOnly(
    deploymentCapabilities.isSupported('settings.sandbox.remote'),
    deploymentCapabilities.isSupported('settings.sandbox.host'),
  ),
)
const installSkillId = ref('')
const installTargets = ref<SandboxConfigRecord[]>([])
const installSelectedIds = ref<string[]>([])
const installLoading = ref(false)
const installSubmitting = ref(false)
const installResults = ref<Record<string, CompileSkillInstallResponse>>({})
const skillStatuses = ref<Record<string, CompileSkillStatus>>({})
const statusLoadingId = ref('')

const loadSkillStatus = async (skillId: string) => {
  statusLoadingId.value = skillId
  try {
    const resp = await getCompileSkillStatus(skillId)
    skillStatuses.value = { ...skillStatuses.value, [skillId]: resp }
  } catch {
    // 状态查询失败不阻塞面板使用
  } finally {
    statusLoadingId.value = ''
  }
}

const loadAllStatuses = async () => {
  for (const skill of skills.value) {
    try {
      const resp = await getCompileSkillStatus(skill.id)
      skillStatuses.value = { ...skillStatuses.value, [skill.id]: resp }
    } catch {
      // 忽略单个 Skill 状态失败
    }
  }
}

const openInstall = async (skill: CompileSkill) => {
  if (installSkillId.value === skill.id) {
    installSkillId.value = ''
    return
  }
  installSkillId.value = skill.id
  installSelectedIds.value = []
  installLoading.value = true
  try {
    await deploymentCapabilities.ensureLoaded()
    if (hostOnly.value) {
      installTargets.value = [hostSkillTargetRecord('本机')]
    } else {
      const res: any = await listSandboxConfigs()
      const list: SandboxConfigRecord[] = res?.data || []
      installTargets.value = list.filter((cfg) => isNamedSandboxBackend(cfg.sandbox_type))
    }
    if (installTargets.value.length === 0) {
      MessagePlugin.warning('请先在系统设置中配置沙箱')
    }
  } catch {
    installTargets.value = []
  } finally {
    installLoading.value = false
  }
}

const toggleInstallTarget = (configId: string, checked: boolean) => {
  if (checked) {
    if (!installSelectedIds.value.includes(configId)) installSelectedIds.value.push(configId)
  } else {
    installSelectedIds.value = installSelectedIds.value.filter((id) => id !== configId)
  }
}

const confirmInstall = async (skill: CompileSkill) => {
  if (installSelectedIds.value.length === 0) {
    MessagePlugin.warning('请选择至少一个沙箱配置')
    return
  }
  installSubmitting.value = true
  try {
    const resp = await installCompileSkill(skill.id, [...installSelectedIds.value])
    installResults.value = { ...installResults.value, [skill.id]: resp }
    void loadSkillStatus(skill.id)
    if (resp.success) {
      MessagePlugin.success('已开始安装，成功后 Agent 可在沙箱内使用该 Skill')
    } else {
      MessagePlugin.warning(`有 ${resp.failed?.length || 0} 个沙箱未启动安装，注意查看失败原因`)
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '安装失败')
  } finally {
    installSubmitting.value = false
  }
}

const targetName = (configId: string) => {
  if (configId === 'host') return '本机'
  const cfg = installTargets.value.find((item) => item.id === configId)
  return cfg?.name || configId
}

// 只有已发布的实例资产（本体实例 / 知识图谱）才能生成轻量指令包
const publishedOntologyAssets = computed(() =>
  props.assets.filter(
    (a) => (a.kind === 'ontology' || a.kind === 'knowledge_graph') && a.status === 'published',
  ),
)

const loadSkills = async () => {
  if (!props.spaceId) return
  try {
    const resp = await listCompileSkills(props.spaceId)
    skills.value = resp.skills || []
    await loadAllStatuses()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载 Skill 列表失败')
  }
}

const generateSkill = async () => {
  if (!selectedAssetId.value) {
    MessagePlugin.warning('请选择已发布的本体实例资产')
    return
  }
  busy.value = true
  try {
    await generateCompileSkill(props.spaceId, selectedAssetId.value)
    MessagePlugin.success('轻量 Skill 指令包已生成并注册到技能目录')
    await loadSkills()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '生成失败')
  } finally {
    busy.value = false
  }
}

const downloadSkill = async (skill: CompileSkill) => {
  try {
    await downloadCompileSkill(skill.id, skill.name)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '下载失败')
  }
}

watch(() => props.spaceId, loadSkills)
onMounted(loadSkills)
defineExpose({ loadSkills })
</script>

<template>
  <div class="skill-panel">
    <div class="panel-title">轻量 Skill 指令包</div>
    <div class="skill-desc">仅含 SKILL.md，说明如何通过 MCP / REST 工具查询已发布资产；离线数据请导出 ZIP。</div>
    <div class="skill-form">
      <select v-model="selectedAssetId" class="input select">
        <option value="">选择已发布实例资产</option>
        <option v-for="asset in publishedOntologyAssets" :key="asset.id" :value="asset.id">
          {{ asset.name }}（v{{ asset.current_version }}）
        </option>
      </select>
      <button class="btn primary" :disabled="busy" @click="generateSkill">生成指令包</button>
    </div>
    <div v-if="skills.length === 0" class="empty-inline">暂无 Skill 指令包</div>
    <div v-for="skill in skills" :key="skill.id" class="skill-item-wrap">
      <div class="skill-item">
        <div class="skill-info">
          <div class="skill-name">{{ skill.name }}</div>
          <div class="skill-meta">
            更新于 {{ new Date(skill.updated_at).toLocaleString() }}
            <span v-if="skill.catalog_id">· 已注册技能目录</span>
          </div>
        </div>
        <div class="skill-actions">
          <button class="btn small" @click="downloadSkill(skill)">下载</button>
          <button class="btn small" :disabled="statusLoadingId === skill.id" @click="loadSkillStatus(skill.id)">
            刷新状态
          </button>
          <button class="btn small primary" @click="openInstall(skill)">
            {{ installSkillId === skill.id ? '收起安装' : '安装到沙箱' }}
          </button>
        </div>
      </div>

      <div v-if="skillStatuses[skill.id]?.installations?.length" class="status-list">
        <div v-for="inst in skillStatuses[skill.id].installations" :key="inst.skill_id" class="status-row">
          <span class="status-target">
            {{ inst.sandbox_config_name || inst.sandbox_config_id }}
            <span v-if="inst.sandbox_type" class="status-type">{{ inst.sandbox_type }}</span>
          </span>
          <span class="status-badge" :class="inst.status">{{ inst.status }}</span>
          <span v-if="inst.version" class="status-version">v{{ inst.version }}</span>
          <span v-if="inst.served_version" class="status-served">当前服务 v{{ inst.served_version }}</span>
          <span v-if="inst.error" class="status-error" :title="inst.error">{{ inst.error }}</span>
        </div>
      </div>

      <div v-if="installSkillId === skill.id" class="install-box">
        <div v-if="installLoading" class="install-hint">加载沙箱配置中…</div>
        <template v-else-if="installTargets.length > 0">
          <div class="install-label">选择安装目标（安装成功后 Agent 可在对应沙箱内使用）</div>
          <label v-for="target in installTargets" :key="target.id" class="install-target">
            <input
              type="checkbox"
              :checked="installSelectedIds.includes(target.id)"
              @change="toggleInstallTarget(target.id, ($event.target as HTMLInputElement).checked)"
            />
            <span>{{ target.name }}</span>
            <span class="install-target-type">{{ target.sandbox_type }}</span>
          </label>
          <button
            class="btn primary"
            :disabled="installSubmitting || installSelectedIds.length === 0"
            @click="confirmInstall(skill)"
          >
            {{ installSubmitting ? '安装中…' : '开始安装' }}
          </button>
        </template>
        <div v-else class="install-hint">暂无可用的沙箱配置</div>

        <div v-if="installResults[skill.id]" class="install-result">
          <div v-if="installResults[skill.id].success" class="result-line success">
            已启动安装：{{ installResults[skill.id].started.map(targetName).join('、') }}
          </div>
          <div v-else class="result-line error">
            <div>未启动安装的沙箱：</div>
            <div v-for="item in installResults[skill.id].failed || []" :key="item" class="failed-item">
              {{ item }}
            </div>
          </div>
          <div v-if="installResults[skill.id].rollback_note" class="rollback-note">
            {{ installResults[skill.id].rollback_note }}
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.skill-panel {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.panel-title {
  font-weight: 600;
  font-size: 14px;
}
.skill-desc {
  font-size: 11px;
  color: #6b7280;
  line-height: 1.5;
}
.skill-form {
  display: flex;
  gap: 6px;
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
  min-width: 0;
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
.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
.skill-item-wrap {
  border: 1px solid #f3f4f6;
  border-radius: 8px;
  padding: 8px;
}
.skill-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}
.skill-actions {
  display: flex;
  gap: 4px;
  flex-shrink: 0;
}
.status-list {
  margin-top: 6px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.status-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 11px;
  color: #4b5563;
  background: #f9fafb;
  border-radius: 6px;
  padding: 4px 6px;
}
.status-type {
  margin-left: 4px;
  color: #9ca3af;
}
.status-badge {
  padding: 1px 6px;
  border-radius: 999px;
  background: #e5e7eb;
  color: #374151;
}
.status-badge.ready {
  background: #ecfdf5;
  color: #047857;
}
.status-badge.failed {
  background: #fee2e2;
  color: #b91c1c;
}
.status-version {
  color: #6b7280;
}
.status-served {
  color: #92400e;
}
.status-error {
  color: #b91c1c;
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.install-box {
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px dashed #e5e7eb;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.install-label {
  font-size: 11px;
  color: #6b7280;
}
.install-hint {
  font-size: 11px;
  color: #9ca3af;
}
.install-target {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #374151;
  cursor: pointer;
}
.install-target-type {
  font-size: 10px;
  color: #9ca3af;
}
.install-box .btn {
  align-self: flex-start;
}
.install-result {
  margin-top: 4px;
  padding: 8px;
  border-radius: 6px;
  background: #f9fafb;
  font-size: 11px;
  line-height: 1.6;
}
.result-line.success {
  color: #047857;
}
.result-line.error {
  color: #b91c1c;
}
.failed-item {
  margin-top: 2px;
  word-break: break-all;
}
.rollback-note {
  margin-top: 4px;
  color: #92400e;
}
.skill-info {
  min-width: 0;
}
.skill-name {
  font-size: 12px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.skill-meta {
  font-size: 11px;
  color: #9ca3af;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.empty-inline {
  padding: 8px;
  text-align: center;
  color: #9ca3af;
  font-size: 12px;
}
</style>
