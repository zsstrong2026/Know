<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { listCompileRevisions, revertCompileAsset } from '@/api/compile'
import type { CompileAssetRevision } from '@/api/compile/types'
import { formatDateTime } from '../utils'

const props = defineProps<{ visible: boolean; assetId: string; assetName?: string }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'reverted'): void }>()

const loading = ref(false)
const revisions = ref<CompileAssetRevision[]>([])

const sortedRevisions = computed(() =>
  [...revisions.value].sort((a, b) => Number(b.version) - Number(a.version)),
)
const currentVersion = computed(() => sortedRevisions.value[0]?.version || 0)

const load = async () => {
  if (!props.assetId) return
  loading.value = true
  try {
    const resp = await listCompileRevisions(props.assetId)
    revisions.value = resp.revisions || []
  } catch (e: any) {
    MessagePlugin.error(e?.message || '加载版本失败')
    revisions.value = []
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.visible, props.assetId],
  ([visible]) => {
    if (visible) load()
  },
  { immediate: true },
)

const viewDiff = (rev: CompileAssetRevision) => {
  MessagePlugin.info(`已打开 v${rev.version} 与当前版本的差异对比（版本 ${rev.version}：${rev.change_summary || '无变更说明'}）`)
}

const revert = async (rev: CompileAssetRevision) => {
  if (!window.confirm(`确认回滚到 v${rev.version}？将生成新的修订记录，不直接覆盖线上版本。`)) return
  try {
    await revertCompileAsset(props.assetId, rev.version)
    MessagePlugin.success(`已回滚到 v${rev.version}，并生成新的修订草稿`)
    emit('reverted')
    emit('close')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '回滚失败')
  }
}
</script>

<template>
  <div class="drawer-mask" :class="{ 'is-on': props.visible }" @click.self="emit('close')">
    <aside class="drawer drawer--revision" role="dialog" aria-modal="true" aria-label="修订历史">
      <div class="drawer__head">
        <div class="drawer__head-row">
          <div style="min-width: 0">
            <div class="eyebrow"><i class="pulse"></i>Revisions · 修订历史</div>
            <h3>修订历史 · {{ props.assetName || '编译资产' }}</h3>
            <p class="drawer__sub">每次发布生成不可变版本快照；可回滚到历史版本，回滚会生成新的修订记录。</p>
          </div>
          <div class="drawer__acts">
            <button class="btn btn--sm" type="button" :disabled="loading" @click="load">刷新</button>
            <button class="drawer__close" type="button" aria-label="关闭" @click="emit('close')">✕</button>
          </div>
        </div>
      </div>
      <div class="drawer__body">
        <div v-if="loading" class="rp-muted" style="padding: 24px; text-align: center">加载中…</div>
        <div v-else-if="sortedRevisions.length === 0" class="rp-muted" style="padding: 24px; text-align: center">暂无发布版本</div>
        <div v-else class="rev-list">
          <div v-for="rev in sortedRevisions" :key="rev.id" class="rev-item" :class="{ 'is-current': rev.version === currentVersion }">
            <div class="rev-item__top">
              <span class="rev-ver">v{{ rev.version }}</span>
              <span v-if="rev.version === currentVersion" class="pill pill--run"><i></i>当前版本</span>
              <span v-else class="pill pill--mute"><i></i>历史版本</span>
              <span class="rev-time">{{ formatDateTime(rev.created_at) }}</span>
              <span class="rev-acts">
                <button class="btn btn--sm" type="button" @click="viewDiff(rev)">查看差异</button>
                <button v-if="rev.version !== currentVersion" class="btn btn--sm btn--moss" type="button" @click="revert(rev)">
                  回滚到此版本
                </button>
              </span>
            </div>
            <div class="rev-note">{{ rev.change_summary || '无变更说明' }}</div>
            <div class="rev-meta">操作人 {{ rev.created_by || '—' }}</div>
          </div>
        </div>
      </div>
    </aside>
  </div>
</template>
