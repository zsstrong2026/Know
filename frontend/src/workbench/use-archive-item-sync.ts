/**
 * 归档后「识别待办 → 写入候选池 → 提示用户」的统一入口。
 *
 * 四个归档入口（条目详情页、Journals、条目列表、章节文档列表/批量归档）共用同一口径：
 *   - AI 关闭时直接跳过；
 *   - 识别/写入失败静默，不影响已完成的归档；
 *   - 有结果时刷新左侧角标并提示「去确认」，按批次汇总调用一次。
 */
import { computed, h } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { NotifyPlugin } from 'tdesign-vue-next'
import { stageItemsAfterArchive, type ItemCandidateSourceType } from './item-extract'
import { useWorkbenchPrefs } from './use-workbench-prefs'
import { useWorkbenchStore } from '@/stores/workbench'

export interface ArchiveItemSyncOptions {
  /** 来源类型：墨匣条目 / 章节文档任务；缺省按条目处理。 */
  sourceType?: ItemCandidateSourceType
  /** 条目 id 或章节文档任务 id。 */
  sourceId: string
  sourceTitle: string
  sourceVersion: number
  /** 条目来源的归档正文；章节文档留空由服务端渲染。 */
  markdown?: string
}

export function useArchiveItemSync() {
  const { t } = useI18n()
  const router = useRouter()
  const store = useWorkbenchStore()
  const { aiPrefs } = useWorkbenchPrefs()

  /** AI 同时受个人偏好与发布门禁控制。 */
  const canRecognize = computed(() => aiPrefs.value.enabled && store.features.ai)
  /** 识别使用的智能体；空串表示由服务端取默认。 */
  const recognizeAgentId = computed(() => aiPrefs.value.defaultAgentId || '')

  /** 识别并写入候选池；返回本次新增/更新的候选数（失败或未开启 AI 返回 0）。 */
  async function stageAfterArchive(options: ArchiveItemSyncOptions): Promise<number> {
    if (!canRecognize.value) return 0
    const outcome = await stageItemsAfterArchive({
      ...options,
      agentId: aiPrefs.value.defaultAgentId || undefined,
    })
    if (outcome.error) return 0
    return outcome.inserted + outcome.updated
  }

  /** 刷新待确认角标并弹出「去确认」通知；count<=0 时什么也不做。 */
  async function notifyRecognized(count: number): Promise<void> {
    if (count <= 0) return
    await store.fetchPendingCandidateCount()
    NotifyPlugin.info({
      title: t('workbench.candidates.toastTitle'),
      content: t('workbench.candidates.toastContent', { count }),
      duration: 8000,
      closeBtn: true,
      footer: () =>
        h(
          't-button',
          {
            size: 'small',
            variant: 'text',
            onClick: () => {
              // 不在事项页时先跳过去；标记由事项页加载后消费。
              store.requestOpenCandidates()
              void router.push({ name: 'workbenchDatabases' })
            },
          },
          () => t('workbench.candidates.toastAction'),
        ),
    })
  }

  return { canRecognize, recognizeAgentId, stageAfterArchive, notifyRecognized }
}
