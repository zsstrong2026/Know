/**
 * 洞察 store：主题、运行、证据、报告与自我洞悉。
 *
 * 约定与 workbench store 一致：只保存服务端状态，不拼 URL、不判断错误码；
 * 所有请求都经 @/api/insight。
 */
import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import {
  askInsightReport,
  askInsightSelf,
  askInsightSelfChange,
  cancelInsightRun,
  confirmInsightRun,
  createInsightTheme,
  deleteInsightReport,
  deleteInsightRun,
  deleteInsightSelfVersion,
  deleteInsightTheme,
  excludeInsightEvidence,
  generateInsightSelf,
  generateInsightSelfChange,
  getInsightCheckup,
  getInsightPrivacy,
  getInsightReport,
  getInsightRun,
  getInsightSelf,
  getInsightSelfChange,
  getInsightSelfVersion,
  listInsightEvidence,
  listInsightReportMessages,
  listInsightReports,
  listInsightRuns,
  listInsightSelfChangeMessages,
  listInsightSelfMessages,
  listInsightThemes,
  startInsightRun,
  suggestInsightTheme,
  updateInsightPrivacy,
  updateInsightTheme,
  type CreateThemePayload,
  type InsightCheckup,
  type InsightEvidence,
  type InsightPrivacy,
  type InsightReportDetail,
  type InsightReportMessage,
  type InsightReportSummary,
  type InsightRun,
  type InsightScope,
  type InsightSelf,
  type InsightSelfChange,
  type InsightSelfChangeMessage,
  type InsightSelfMessage,
  type InsightSelfVersionDetail,
  type InsightTheme,
  type StartRunPayload,
} from '@/api/insight'

/** 服务端在「从未保存过」时字段可能是 null；统一成空数组，调用方无需判空。 */
function normalizePrivacy(input: InsightPrivacy | null | undefined): InsightPrivacy {
  return {
    persons: input?.persons ?? [],
    organizations: input?.organizations ?? [],
    projects: input?.projects ?? [],
    hide_evidence_quotes: !!input?.hide_evidence_quotes,
  }
}

export const useInsightStore = defineStore('insight', () => {
  const themes = ref<InsightTheme[]>([])
  const docCount = ref(0)
  const selectedId = ref('')
  const reports = ref<InsightReportSummary[]>([])
  const checkup = ref<InsightCheckup | null>(null)
  const runs = ref<InsightRun[]>([])
  const run = ref<InsightRun | null>(null)
  const evidence = ref<InsightEvidence[]>([])
  const evidenceTotal = ref(0)
  const evidenceExcluded = ref(0)
  const report = ref<InsightReportDetail | null>(null)
  const reportMessages = ref<InsightReportMessage[]>([])
  const self = ref<InsightSelf | null>(null)
  const selfVersion = ref<InsightSelfVersionDetail | null>(null)
  const selfMessages = ref<InsightSelfMessage[]>([])
  const selfChange = ref<InsightSelfChange | null>(null)
  const selfChangeMessages = ref<InsightSelfChangeMessage[]>([])
  /** 导出层脱敏设置；页面展示与追问不读它。 */
  const privacy = ref<InsightPrivacy>({
    persons: [],
    organizations: [],
    projects: [],
    hide_evidence_quotes: false,
  })
  const loading = ref(false)

  const selected = computed(() => themes.value.find((t) => t.id === selectedId.value) ?? null)
  const builtinThemes = computed(() => themes.value.filter((t) => t.builtin))
  const customThemes = computed(() => themes.value.filter((t) => !t.builtin))
  const reportCount = computed(() => themes.value.reduce((sum, t) => sum + t.report_count, 0))
  const validEvidence = computed(() => evidenceTotal.value - evidenceExcluded.value)

  async function loadThemes() {
    loading.value = true
    try {
      const data = await listInsightThemes()
      themes.value = data.themes ?? []
      docCount.value = data.stats?.doc_count ?? 0
      if (!selectedId.value && themes.value.length) selectedId.value = themes.value[0].id
    } finally {
      loading.value = false
    }
  }

  async function selectTheme(id: string) {
    selectedId.value = id
    report.value = null
    await loadReports(id)
  }

  async function loadReports(themeId = selectedId.value) {
    if (!themeId) {
      reports.value = []
      return
    }
    reports.value = await listInsightReports(themeId)
  }

  async function loadCheckup(themeId = selectedId.value, scope?: Partial<InsightScope>) {
    checkup.value = await getInsightCheckup(themeId, scope)
    return checkup.value
  }

  async function loadRuns(themeId = selectedId.value) {
    if (!themeId) {
      runs.value = []
      return []
    }
    runs.value = await listInsightRuns(themeId)
    return runs.value
  }

  /** 删除单次运行及其证据；报告保留可读。 */
  async function removeRun(runId: string) {
    await deleteInsightRun(runId)
    await loadRuns()
    await loadThemes()
  }

  /** AI 辅助创建：只生成草稿，落库仍走 createTheme。 */
  async function suggestTheme(requirement: string) {
    return suggestInsightTheme(requirement)
  }

  async function createTheme(payload: CreateThemePayload) {
    const theme = await createInsightTheme(payload)
    await loadThemes()
    selectedId.value = theme.id
    await loadReports(theme.id)
    return theme
  }

  async function updateTheme(id: string, payload: CreateThemePayload) {
    const theme = await updateInsightTheme(id, payload)
    await loadThemes()
    return theme
  }

  async function removeTheme(id: string) {
    await deleteInsightTheme(id)
    if (selectedId.value === id) selectedId.value = ''
    await loadThemes()
  }

  async function beginRun(payload: StartRunPayload) {
    const created = await startInsightRun(selectedId.value, payload)
    run.value = created
    evidence.value = []
    evidenceTotal.value = 0
    evidenceExcluded.value = 0
    return created
  }

  async function refreshRun(runId?: string) {
    const id = runId ?? run.value?.id
    if (!id) return null
    run.value = await getInsightRun(id)
    return run.value
  }

  /** 接管一次既有运行：关页或换页后重新回到过程页时使用。 */
  async function resumeRun(runId: string) {
    run.value = await getInsightRun(runId)
    return run.value
  }

  async function cancelRun() {
    if (!run.value) return
    await cancelInsightRun(run.value.id)
    await refreshRun()
  }

  async function loadEvidence() {
    if (!run.value) return
    const data = await listInsightEvidence(run.value.id)
    evidence.value = data.items ?? []
    evidenceTotal.value = data.total ?? 0
    evidenceExcluded.value = data.excluded ?? 0
  }

  async function setEvidenceExcluded(ids: string[], excluded: boolean) {
    if (!run.value) return
    await excludeInsightEvidence(run.value.id, ids, excluded)
    const target = new Set(ids)
    evidence.value = evidence.value.map((item) =>
      target.has(item.id) ? { ...item, excluded } : item,
    )
    evidenceExcluded.value = evidence.value.filter((item) => item.excluded).length
  }

  /** 确认证据并进入阶段二；必须已有运行上下文，缺上下文时报错而不是静默无反应。 */
  async function confirmEvidence(runId?: string) {
    const id = runId ?? run.value?.id
    if (!id) throw new Error('没有进行中的运行，请从运行记录重新进入')
    await confirmInsightRun(id)
    await refreshRun(id)
  }

  async function openReport(reportId: string, themeName: string) {
    report.value = await getInsightReport(reportId)
    if (report.value && !report.value.theme_name) report.value.theme_name = themeName
    await loadReportMessages(reportId)
    return report.value
  }

  async function loadReportMessages(reportId: string) {
    try {
      reportMessages.value = await listInsightReportMessages(reportId)
    } catch {
      // 会话记录失败不影响报告正文
      reportMessages.value = []
    }
  }

  /** 追问：服务端上下文限定为这份报告 + 它的证据集。 */
  async function askReport(reportId: string, question: string) {
    const answer = await askInsightReport(reportId, question)
    await loadReportMessages(reportId)
    return answer
  }

  async function removeReport(reportId: string) {
    await deleteInsightReport(reportId)
    await loadReports()
    await loadThemes()
  }

  async function loadSelf() {
    self.value = await getInsightSelf()
    return self.value
  }

  /** 拉取脱敏设置；失败时保持空词表，导出仍可用（只是不替换）。 */
  async function loadPrivacy() {
    try {
      privacy.value = normalizePrivacy(await getInsightPrivacy())
    } catch {
      privacy.value = normalizePrivacy(undefined)
    }
  }

  async function savePrivacy(next: InsightPrivacy) {
    privacy.value = normalizePrivacy(await updateInsightPrivacy(next))
    return privacy.value
  }

  /** 打开一个历史版本：取完整内容并加载该版本的追问记录。 */
  async function openSelfVersion(versionId: string) {
    selfVersion.value = await getInsightSelfVersion(versionId)
    await loadSelfMessages(versionId)
    return selfVersion.value
  }

  async function loadSelfMessages(versionId: string) {
    try {
      selfMessages.value = await listInsightSelfMessages(versionId)
    } catch {
      // 会话记录失败不影响说明书正文
      selfMessages.value = []
    }
  }

  /** 自我洞悉追问：服务端上下文限定为这一版说明书 + 它引用的报告摘要。 */
  async function askSelf(versionId: string, question: string) {
    const answer = await askInsightSelf(versionId, question)
    await loadSelfMessages(versionId)
    return answer
  }

  /** 删除单个历史版本（同时删除其追问），随后刷新列表。 */
  async function removeSelfVersion(versionId: string) {
    await deleteInsightSelfVersion(versionId)
    if (selfVersion.value?.id === versionId) selfVersion.value = null
    await loadSelf()
  }

  /** 重新生成会保存为新版本，不覆盖旧版；本地只刷新最新状态。 */
  async function regenerateSelf() {
    await generateInsightSelf()
    await loadSelf()
  }

  async function loadSelfChange() {
    selfChange.value = await getInsightSelfChange()
    return selfChange.value
  }

  async function loadSelfChangeMessages() {
    try {
      selfChangeMessages.value = await listInsightSelfChangeMessages()
    } catch {
      selfChangeMessages.value = []
    }
  }

  /** 生成「我的改变」：覆盖上一份分析与追问，异步生成需轮询 loadSelfChange。 */
  async function generateSelfChange(versionIds: string[]) {
    await generateInsightSelfChange(versionIds)
    selfChangeMessages.value = []
    await loadSelfChange()
  }

  /** 变化分析追问：服务端上下文限定为本次分析 + 它引用的版本。 */
  async function askSelfChange(question: string) {
    const answer = await askInsightSelfChange(question)
    await loadSelfChangeMessages()
    return answer
  }

  return {
    themes,
    docCount,
    selectedId,
    selected,
    builtinThemes,
    customThemes,
    reportCount,
    reports,
    checkup,
    runs,
    run,
    evidence,
    evidenceTotal,
    evidenceExcluded,
    validEvidence,
    report,
    reportMessages,
    self,
    selfVersion,
    selfMessages,
    selfChange,
    selfChangeMessages,
    privacy,
    loading,
    loadThemes,
    selectTheme,
    loadReports,
    loadCheckup,
    loadRuns,
    removeRun,
    suggestTheme,
    createTheme,
    updateTheme,
    removeTheme,
    beginRun,
    refreshRun,
    resumeRun,
    cancelRun,
    loadEvidence,
    setEvidenceExcluded,
    confirmEvidence,
    openReport,
    loadReportMessages,
    askReport,
    removeReport,
    loadSelf,
    openSelfVersion,
    loadSelfMessages,
    askSelf,
    removeSelfVersion,
    loadSelfChange,
    loadSelfChangeMessages,
    generateSelfChange,
    askSelfChange,
    loadPrivacy,
    savePrivacy,
    regenerateSelf,
  }
})
