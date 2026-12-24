<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  listCompileSpaceShares,
  removeCompileSpaceShare,
  shareCompileSpace,
} from '@/api/compile'
import type { CompileSpaceShare } from '@/api/compile/types'
import { listMyOrganizations } from '@/api/organization'
import type { Organization } from '@/api/organization'
import { formatDateTime } from '../utils'

const props = defineProps<{
  visible: boolean
  spaceId: string
  spaceName?: string
}>()
const emit = defineEmits<{ (e: 'close'): void }>()

const loading = ref(false)
const submitting = ref(false)
const removingId = ref('')
const shares = ref<CompileSpaceShare[]>([])
const organizations = ref<Organization[]>([])
const selectedOrgId = ref('')

// 只有当前工作区在组织中为 admin / editor 时才能共享
const availableOrganizations = computed(() =>
  organizations.value.filter(
    (org) =>
      ['admin', 'editor'].includes(org.my_role || '') &&
      !shares.value.some((s) => s.organization_id === org.id),
  ),
)

const load = async () => {
  if (!props.spaceId) return
  loading.value = true
  try {
    const [shareResp, orgResp] = await Promise.all([
      listCompileSpaceShares(props.spaceId),
      listMyOrganizations(),
    ])
    shares.value = shareResp.shares || []
    organizations.value = orgResp?.data?.organizations || []
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载组织共享配置失败')
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.visible, props.spaceId],
  ([visible]) => {
    if (visible && props.spaceId) {
      selectedOrgId.value = ''
      load()
    }
  },
)

const submitShare = async () => {
  if (!selectedOrgId.value) {
    MessagePlugin.warning('请选择要共享的组织')
    return
  }
  submitting.value = true
  try {
    await shareCompileSpace(props.spaceId, selectedOrgId.value)
    MessagePlugin.success('已共享到组织（只读可见已发布资产）')
    selectedOrgId.value = ''
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '共享失败')
  } finally {
    submitting.value = false
  }
}

const removeShare = async (share: CompileSpaceShare) => {
  if (!window.confirm(`确认移除共享到「${share.organization_name || share.organization_id}」？接收方将立即不可见。`)) return
  removingId.value = share.id
  try {
    await removeCompileSpaceShare(props.spaceId, share.id)
    MessagePlugin.success('已移除共享，接收方将不可见')
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '移除共享失败')
  } finally {
    removingId.value = ''
  }
}
</script>

<template>
  <div class="drawer-mask" :class="{ 'is-on': props.visible }" @click.self="emit('close')">
    <aside class="drawer drawer--narrow" role="dialog" aria-modal="true" aria-label="组织共享">
      <div class="drawer__head">
        <div class="drawer__head-row">
          <div style="min-width: 0">
            <div class="eyebrow"><i class="pulse"></i>Sharing · 组织共享</div>
            <h3>组织共享 · {{ props.spaceName || '编译空间' }}</h3>
            <p class="drawer__sub">共享后组织内其他工作区只读可见已发布资产；草稿与未发布内容不可见。</p>
          </div>
          <div class="drawer__acts">
            <button class="drawer__close" type="button" aria-label="关闭" @click="emit('close')">✕</button>
          </div>
        </div>
      </div>
      <div class="drawer__body">
        <div class="share-form">
          <label class="add-field">
            <span>共享到组织</span>
            <select v-model="selectedOrgId" class="field">
              <option value="">选择组织（需为管理员或编辑者）</option>
              <option v-for="org in availableOrganizations" :key="org.id" :value="org.id">{{ org.name }}</option>
            </select>
          </label>
          <button class="btn btn--moss" type="button" :disabled="submitting || !selectedOrgId" @click="submitShare">
            {{ submitting ? '共享中…' : '共享到组织' }}
          </button>
        </div>
        <div v-if="!loading && availableOrganizations.length === 0" class="rp-muted">
          暂无可共享的组织（已共享的组织或当前工作区无管理权限的组织不会出现在列表中）。
        </div>

        <div class="dsec">
          <span class="dsec__k">Shared</span><b>当前共享</b>
          <span class="dsec__meta">{{ shares.length }} 个组织</span>
        </div>
        <div v-if="loading" class="rp-muted" style="padding: 12px; text-align: center">加载中…</div>
        <div v-else-if="shares.length === 0" class="rp-muted">尚未共享到任何组织</div>
        <div v-else>
          <div v-for="share in shares" :key="share.id" class="share-item">
            <div class="share-item__main">
              <div class="share-item__org">{{ share.organization_name || share.organization_id }}</div>
              <div class="share-item__meta">只读可见已发布资产 · 共享于 {{ formatDateTime(share.created_at) }}</div>
            </div>
            <button class="btn btn--sm btn--danger" type="button" style="margin-left: 0" :disabled="removingId === share.id" @click="removeShare(share)">
              {{ removingId === share.id ? '处理中…' : '移除共享' }}
            </button>
          </div>
        </div>

        <div class="dsec"><span class="dsec__k">Rules</span><b>共享说明</b></div>
        <ul class="guide-list">
          <li>共享空间仅暴露<b>已发布资产</b>；草稿与未发布内容不可见。</li>
          <li>接收方为<b>只读</b>：可查看实例、图谱、质量报告与导出，不可新增、编辑或发布。</li>
          <li>移除共享后，接收方立即不可见；已导出文件不受影响。</li>
          <li>仅空间所属工作区 <b>Owner</b> 可管理共享配置。</li>
        </ul>
      </div>
    </aside>
  </div>
</template>
