<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  downloadCompileSkill,
  generateCompileSkill,
  getCompileSkillStatus,
  installCompileSkill,
  listCompileOfficialSkills,
  listCompileSkills,
} from '@/api/compile'
import type {
  CompileAsset,
  CompileOfficialSkill,
  CompileSkill,
  CompileSkillInstallResponse,
  CompileSkillStatus,
} from '@/api/compile/types'
import { isNamedSandboxBackend, listSandboxConfigs } from '@/api/system'
import type { SandboxConfigRecord } from '@/api/system'
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities'
import { hostSkillTargetRecord, hostSkillsOnly } from '@/utils/skillTarget'
import { formatDateTime } from '../utils'

const props = defineProps<{ spaceId: string; assets: CompileAsset[]; readonly?: boolean }>()

const skills = ref<CompileSkill[]>([])
const officialSkills = ref<CompileOfficialSkill[]>([])
const selectedAssetId = ref('')
// 数据模式：embedded=自包含数据包（含 Schema 与实例快照）；query_only=仅指令包（在线查询）
const dataMode = ref<'embedded' | 'query_only'>('embedded')
const busy = ref(false)

const loadOfficialSkills = async () => {
  try {
    const resp = await listCompileOfficialSkills()
    officialSkills.value = resp.skills || []
  } catch {
    officialSkills.value = []
  }
}

// Skill 自动安装到沙箱配置（复用现有技能安装链路）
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
    installSelectedIds.value = []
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
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可安装 Skill')
    return
  }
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
  if (props.readonly) {
    MessagePlugin.warning('组织共享空间为只读，不可生成 Skill')
    return
  }
  if (!selectedAssetId.value) {
    MessagePlugin.warning('请选择已发布的本体实例资产')
    return
  }
  busy.value = true
  try {
    await generateCompileSkill(props.spaceId, selectedAssetId.value, dataMode.value)
    MessagePlugin.success(
      dataMode.value === 'embedded'
        ? '自包含 Skill 数据包已生成并注册到技能目录'
        : '轻量 Skill 指令包已生成并注册到技能目录',
    )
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

const modeLabel = (skill: CompileSkill) =>
  skill.description?.includes('自包含') ? '自包含数据' : '在线查询'

watch(() => props.spaceId, loadSkills)
onMounted(() => {
  loadOfficialSkills()
  loadSkills()
})
defineExpose({ loadSkills })
</script>

<template>
  <div class="skill-panel">
    <div class="panel__eyebrow">Official Skills</div>
    <div class="panel__title">官方 Skill <small>编译模板 · 行业模板</small></div>
    <p class="skill-desc">内置编译模板与行业模板的官方 Skill，可在步骤 02「调用 Skill（可选）」选用，指令会注入本次编译。</p>
    <div v-if="officialSkills.length === 0" class="rp-muted">暂无官方 Skill</div>
    <div v-else class="official-list">
      <details v-for="skill in officialSkills" :key="skill.id" class="official-item">
        <summary>
          <b>{{ skill.name }}</b>
          <span class="pill pill--mute"><i></i>{{ skill.template === 'graph' ? '知识图谱' : '本体语义' }}</span>
        </summary>
        <div class="official-body">
          {{ skill.description }}
          <template v-if="skill.usage"><br />{{ skill.usage }}</template>
          <template v-if="skill.recommended_prompt"><br /><b>推荐目标：</b>{{ skill.recommended_prompt }}</template>
          <template v-if="skill.schema">
            <br /><b>预置 Schema：</b>{{ skill.schema.objects?.length || 0 }} 对象 / {{ skill.schema.relations?.length || 0 }} 关系
          </template>
          <template v-if="skill.instructions"><br /><b>注入指令：</b>{{ skill.instructions }}</template>
        </div>
      </details>
    </div>

    <div class="notes-k" style="margin-top: 4px">Custom Skills · 自定义 Skill</div>
    <p class="skill-desc">
      自包含数据包含 Schema 与已发布实例快照，可离线检索；仅指令包只含 SKILL.md，通过在线标准查询入口获取数据。
    </p>
    <div class="skill-form">
      <select v-model="selectedAssetId" class="field field--sm" aria-label="选择已发布实例资产">
        <option value="">选择已发布实例资产</option>
        <option v-for="asset in publishedOntologyAssets" :key="asset.id" :value="asset.id">
          {{ asset.name }}（v{{ asset.current_version }}）
        </option>
      </select>
      <select v-model="dataMode" class="field field--sm" aria-label="数据模式">
        <option value="embedded">自包含数据包</option>
        <option value="query_only">仅指令包</option>
      </select>
      <button class="btn btn--sm btn--pri" type="button" :disabled="busy || !!props.readonly" @click="generateSkill">
        {{ busy ? '生成中…' : '生成 Skill' }}
      </button>
    </div>
    <div v-if="skills.length === 0" class="rp-muted">暂无自定义 Skill 指令包</div>
    <div v-else class="skill-list">
      <div v-for="skill in skills" :key="skill.id" class="skill-item">
        <div class="skill-item__top">
          <span class="skill-item__name">{{ skill.name }}</span>
          <span class="pill pill--blue" style="height: 18px; font-size: 9px"><i></i>{{ modeLabel(skill) }}</span>
        </div>
        <div class="skill-item__meta">
          更新于 {{ formatDateTime(skill.updated_at) }}{{ skill.catalog_id ? ' · 已注册技能目录' : '' }}
        </div>
        <div v-if="skill.description" class="skill-item__desc">{{ skill.description }}</div>
        <div class="skill-item__acts">
          <button class="btn btn--sm" type="button" @click="downloadSkill(skill)">下载</button>
          <button class="btn btn--sm" type="button" :disabled="statusLoadingId === skill.id" @click="loadSkillStatus(skill.id)">
            刷新状态
          </button>
          <button class="btn btn--sm btn--moss" type="button" @click="openInstall(skill)">
            {{ installSkillId === skill.id ? '收起安装' : '安装到沙箱' }}
          </button>
        </div>
        <div v-if="skillStatuses[skill.id]?.installations?.length" class="skill-status-list">
          <div v-for="inst in skillStatuses[skill.id].installations" :key="`${inst.skill_id}-${inst.sandbox_config_id}`" class="skill-status-row">
            <span class="skill-status-target">
              {{ inst.sandbox_config_name || inst.sandbox_config_id }}
              <em>{{ inst.sandbox_type || '' }}</em>
            </span>
            <span class="pill pill--run" style="height: 18px; font-size: 9px"><i></i>{{ inst.status }}</span>
            <span class="skill-status-ver">
              {{ inst.version ? `v${inst.version}` : '' }}{{ inst.served_version ? ` · 服务 v${inst.served_version}` : '' }}
            </span>
            <span v-if="inst.error" class="skill-item__desc" :title="inst.error">{{ inst.error }}</span>
          </div>
        </div>
        <div v-if="installSkillId === skill.id" class="skill-install-box">
          <div v-if="installLoading" class="skill-install-label">加载沙箱配置中…</div>
          <template v-else-if="installTargets.length > 0">
            <div class="skill-install-label">选择安装目标（安装成功后 Agent 可在对应沙箱内使用）</div>
            <label v-for="target in installTargets" :key="target.id" class="skill-install-target">
              <input
                type="checkbox"
                :checked="installSelectedIds.includes(target.id)"
                @change="toggleInstallTarget(target.id, ($event.target as HTMLInputElement).checked)"
              />
              <span>{{ target.name }}</span>
              <em>{{ target.sandbox_type }}</em>
            </label>
          </template>
          <div v-else class="skill-install-label">暂无可用的沙箱配置</div>
          <div v-if="installResults[skill.id]" class="skill-install-label">
            <template v-if="installResults[skill.id].success">
              已启动安装：{{ installResults[skill.id].started.map(targetName).join('、') }}
            </template>
            <template v-else>
              未启动安装的沙箱：{{ (installResults[skill.id].failed || []).join('、') }}
            </template>
          </div>
          <div class="skill-install-foot">
            <button
              class="btn btn--sm btn--pri"
              type="button"
              :disabled="installSubmitting || installSelectedIds.length === 0 || installTargets.length === 0"
              @click="confirmInstall(skill)"
            >
              {{ installSubmitting ? '安装中…' : '开始安装' }}
            </button>
            <button class="btn btn--sm" type="button" @click="openInstall(skill)">取消</button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
