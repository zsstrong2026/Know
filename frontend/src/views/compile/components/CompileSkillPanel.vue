<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { downloadCompileSkill, generateCompileSkill, listCompileSkills } from '@/api/compile'
import type { CompileAsset, CompileSkill } from '@/api/compile/types'

const props = defineProps<{ spaceId: string; assets: CompileAsset[] }>()

const skills = ref<CompileSkill[]>([])
const selectedAssetId = ref('')
const busy = ref(false)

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
    <div v-for="skill in skills" :key="skill.id" class="skill-item">
      <div class="skill-info">
        <div class="skill-name">{{ skill.name }}</div>
        <div class="skill-meta">
          更新于 {{ new Date(skill.updated_at).toLocaleString() }}
          <span v-if="skill.catalog_id">· 已注册技能目录</span>
        </div>
      </div>
      <button class="btn small" @click="downloadSkill(skill)">下载</button>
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
.skill-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  padding: 8px;
  border: 1px solid #f3f4f6;
  border-radius: 8px;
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
