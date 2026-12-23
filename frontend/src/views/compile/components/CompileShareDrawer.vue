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
    MessagePlugin.success('已共享到组织，组织成员可只读查看已发布资产')
    selectedOrgId.value = ''
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '共享失败')
  } finally {
    submitting.value = false
  }
}

const removeShare = async (share: CompileSpaceShare) => {
  if (!window.confirm(`确认取消共享到「${share.organization_name || share.organization_id}」？`)) return
  removingId.value = share.id
  try {
    await removeCompileSpaceShare(props.spaceId, share.id)
    MessagePlugin.success('已取消共享')
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '取消共享失败')
  } finally {
    removingId.value = ''
  }
}

const close = () => emit('close')
</script>

<template>
  <div v-if="props.visible" class="drawer-mask" @click.self="close">
    <div class="drawer-panel">
      <div class="drawer-head">
        <div>
          <div class="drawer-title">组织共享 · {{ props.spaceName || '编译空间' }}</div>
          <div class="drawer-sub">
            共享后组织内其他工作区可只读查看本空间的已发布资产；草稿与未发布内容不可见，且不可修改。
          </div>
        </div>
        <div class="drawer-actions">
          <button class="btn small" :disabled="loading" @click="load">刷新</button>
          <button class="btn small" @click="close">关闭</button>
        </div>
      </div>

      <div class="share-form">
        <select v-model="selectedOrgId" class="input select">
          <option value="">选择组织（需在组织中为管理员或编辑者）</option>
          <option v-for="org in availableOrganizations" :key="org.id" :value="org.id">
            {{ org.name }}
          </option>
        </select>
        <button class="btn primary" :disabled="submitting || !selectedOrgId" @click="submitShare">
          {{ submitting ? '共享中…' : '共享到组织' }}
        </button>
      </div>
      <div v-if="!loading && availableOrganizations.length === 0" class="hint">
        暂无可共享的组织（已共享的组织或当前工作区无管理权限的组织不会出现在列表中）。
      </div>

      <div v-if="loading" class="placeholder">加载中…</div>
      <div v-else-if="shares.length === 0" class="placeholder">尚未共享到任何组织</div>
      <div v-else class="share-list">
        <div v-for="share in shares" :key="share.id" class="share-item">
          <div class="share-info">
            <div class="share-org">{{ share.organization_name || share.organization_id }}</div>
            <div class="share-meta">
              权限：只读 · 共享于 {{ new Date(share.created_at).toLocaleString() }}
            </div>
          </div>
          <button
            class="btn small danger"
            :disabled="removingId === share.id"
            @click="removeShare(share)"
          >
            {{ removingId === share.id ? '处理中…' : '取消共享' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.drawer-mask {
  position: fixed;
  inset: 0;
  background: rgba(17, 24, 39, 0.35);
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding: 64px 24px;
  z-index: 1250;
  overflow-y: auto;
}
.drawer-panel {
  width: 560px;
  max-width: 100%;
  background: #fff;
  border-radius: 12px;
  padding: 18px 20px;
  box-shadow: 0 18px 48px rgba(15, 23, 42, 0.18);
  color: #1f2937;
}
.drawer-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 14px;
}
.drawer-title {
  font-size: 16px;
  font-weight: 600;
}
.drawer-sub {
  margin-top: 3px;
  font-size: 12px;
  color: #6b7280;
  line-height: 1.6;
}
.drawer-actions {
  display: flex;
  gap: 6px;
  flex-shrink: 0;
}
.share-form {
  display: flex;
  gap: 8px;
  margin-bottom: 8px;
}
.input.select {
  height: 30px;
  padding: 0 8px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  background: #fff;
  font-size: 12px;
  outline: none;
  flex: 1;
  min-width: 0;
}
.hint {
  font-size: 11px;
  color: #9ca3af;
  margin-bottom: 8px;
}
.placeholder {
  padding: 20px;
  text-align: center;
  color: #9ca3af;
  font-size: 13px;
}
.share-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.share-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  padding: 10px;
  border: 1px solid #e5e7eb;
  border-radius: 8px;
}
.share-org {
  font-size: 13px;
  font-weight: 600;
}
.share-meta {
  margin-top: 3px;
  font-size: 11px;
  color: #9ca3af;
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
.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
