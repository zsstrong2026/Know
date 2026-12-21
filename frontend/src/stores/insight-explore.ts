/**
 * 个性探索 store：方向、数据完整度、结果生成与轮询。
 *
 * 约定与 insight store 一致：只保存服务端状态，不拼 URL、不判断错误码；
 * 所有请求都经 @/api/insight。
 */
import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import {
  cancelExploreResult,
  createExploreDirection,
  deleteExploreDirection,
  deleteExploreResult,
  generateExplore,
  getExploreOverview,
  getExploreResult,
  listExploreResults,
  restoreBuiltinExploreDirections,
  suggestExploreDirections,
  updateExploreDirection,
  type ExploreCompleteness,
  type ExploreDirection,
  type ExploreDirectionPayload,
  type ExploreIntent,
  type ExploreResultSummary,
  type ExploreResultView,
} from '@/api/insight'

export const useInsightExploreStore = defineStore('insightExplore', () => {
  const completeness = ref<ExploreCompleteness>({
    reports_completed: 0,
    reports_total: 6,
    self_ready: false,
    self_updated_at: null,
    profile_dims: 0,
    can_generate: false,
  })
  const directions = ref<ExploreDirection[]>([])
  const overviewLoading = ref(false)
  /** 当前打开的结果（详情页）；生成中时轮询它。 */
  const result = ref<ExploreResultView | null>(null)
  const history = ref<ExploreResultSummary[]>([])
  const historyLoading = ref(false)
  /** 正在生成的结果 id → 所属方向 id，用于取消与轮询。 */
  const generatingId = ref('')
  const generatingDirectionId = ref('')
  let pollTimer: number | null = null

  const canGenerate = computed(() => completeness.value.can_generate)

  async function loadOverview() {
    overviewLoading.value = true
    try {
      const data = await getExploreOverview()
      completeness.value = data.completeness
      directions.value = data.directions ?? []
    } finally {
      overviewLoading.value = false
    }
  }

  function directionById(id: string) {
    return directions.value.find((d) => d.id === id) ?? null
  }

  async function addDirection(payload: ExploreDirectionPayload) {
    const dir = await createExploreDirection(payload)
    await loadOverview()
    return dir
  }

  async function editDirection(id: string, payload: ExploreDirectionPayload) {
    const dir = await updateExploreDirection(id, payload)
    await loadOverview()
    return dir
  }

  async function removeDirection(id: string) {
    await deleteExploreDirection(id)
    if (generatingDirectionId.value === id) stopPolling()
    await loadOverview()
  }

  async function restoreBuiltin() {
    const data = await restoreBuiltinExploreDirections()
    completeness.value = data.completeness
    directions.value = data.directions ?? []
  }

  async function loadHistory(directionId: string) {
    historyLoading.value = true
    try {
      history.value = await listExploreResults(directionId)
    } finally {
      historyLoading.value = false
    }
  }

  function stopPolling() {
    if (pollTimer !== null) {
      window.clearTimeout(pollTimer)
      pollTimer = null
    }
  }

  /** 打开一份已有结果（详情页）。 */
  async function openResult(resultId: string) {
    stopPolling()
    result.value = await getExploreResult(resultId)
    return result.value
  }

  /**
   * 开始探索：创建生成中任务并立即进入结果页，随后轮询直到 ready / failed / cancelled。
   * 轮询在 store 里，切换页签或暂时离开组件不会中断。
   */
  async function startExplore(directionId: string, web: boolean, onDone?: () => void) {
    stopPolling()
    const created = await generateExplore(directionId, web)
    result.value = created
    generatingId.value = created.id
    generatingDirectionId.value = directionId
    if (created.status !== 'generating') {
      generatingId.value = ''
      generatingDirectionId.value = ''
      return created
    }
    const poll = async () => {
      const id = generatingId.value
      if (!id) return
      try {
        const next = await getExploreResult(id)
        // 期间可能已切换或取消：只更新仍指向同一 id 的结果。
        if (generatingId.value !== id) return
        result.value = next
        if (next.status === 'generating') {
          pollTimer = window.setTimeout(poll, 1500)
        } else {
          generatingId.value = ''
          generatingDirectionId.value = ''
          pollTimer = null
          await loadOverview()
          onDone?.()
        }
      } catch {
        // 单次轮询失败不终止，下一次继续；连续失败由用户手动取消或离开页面兜底。
        pollTimer = window.setTimeout(poll, 2500)
      }
    }
    pollTimer = window.setTimeout(poll, 800)
    return created
  }

  /** 接管一个正在生成的结果（例如离开后回来）：只恢复轮询，不改 result。 */
  function attachPolling(resultId: string, directionId: string, onDone?: () => void) {
    if (generatingId.value === resultId) return
    stopPolling()
    generatingId.value = resultId
    generatingDirectionId.value = directionId
    const poll = async () => {
      const id = generatingId.value
      if (!id) return
      try {
        const next = await getExploreResult(id)
        if (generatingId.value !== id) return
        if (result.value && result.value.id === id) result.value = next
        if (next.status === 'generating') {
          pollTimer = window.setTimeout(poll, 1500)
        } else {
          generatingId.value = ''
          generatingDirectionId.value = ''
          pollTimer = null
          await loadOverview()
          onDone?.()
        }
      } catch {
        pollTimer = window.setTimeout(poll, 2500)
      }
    }
    pollTimer = window.setTimeout(poll, 800)
  }

  async function cancelGenerating() {
    const id = generatingId.value
    if (!id) return
    await cancelExploreResult(id)
    stopPolling()
    generatingId.value = ''
    generatingDirectionId.value = ''
    if (result.value && result.value.id === id) {
      result.value = await getExploreResult(id)
    }
    await loadOverview()
  }

  async function removeResult(resultId: string) {
    await deleteExploreResult(resultId)
    await loadOverview()
  }

  async function suggest(scope: ExploreIntent) {
    return suggestExploreDirections(scope)
  }

  return {
    completeness,
    directions,
    overviewLoading,
    result,
    history,
    historyLoading,
    generatingId,
    generatingDirectionId,
    canGenerate,
    loadOverview,
    directionById,
    addDirection,
    editDirection,
    removeDirection,
    restoreBuiltin,
    loadHistory,
    openResult,
    startExplore,
    attachPolling,
    cancelGenerating,
    stopPolling,
    removeResult,
    suggest,
  }
})
