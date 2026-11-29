/**
 * 回音壁的默认配置（智能体 + 技能）。
 *
 * 只影响「新建一条回声时的初始选择」，不动已生成文章里的配置；
 * 与 AI / 编辑器偏好分开存，键带租户与用户，切账号或切空间不会串用。
 * 读取时逐项校验，坏数据一律回默认，绝不因为一条坏记录让回音壁打不开。
 */

export interface EchoPrefs {
  /** 默认智能体 id；空串表示没有设置默认，按智能体列表第一项 */
  agentId: string
  /** 默认启用的技能名；空数组表示不启用任何技能 */
  skillNames: string[]
}

export const DEFAULT_ECHO_PREFS: EchoPrefs = {
  agentId: '',
  skillNames: [],
}

const PREFIX = 'know.workbench.echo-prefs.v1'

/** 生成存储键；缺租户或用户时返回空串（不写全局键，避免跨账号串用）。 */
export function echoPrefsKey(tenantId: string | number, userId: string): string {
  if (!tenantId || !userId) return ''
  return `${PREFIX}:${tenantId}:${userId}`
}

/** 解析偏好：逐字段校验并去重、去空白。 */
export function parseEchoPrefs(raw: unknown): EchoPrefs {
  const source = (raw ?? {}) as Record<string, unknown>
  const agentId = typeof source.agentId === 'string' ? source.agentId.trim() : ''
  const skillNames = Array.isArray(source.skillNames)
    ? [
        ...new Set(
          source.skillNames
            .filter((name): name is string => typeof name === 'string')
            .map((name) => name.trim())
            .filter(Boolean),
        ),
      ]
    : []
  return { agentId, skillNames }
}

/** 从 localStorage 读取；JSON 损坏或键为空时回默认。 */
export function loadEchoPrefs(storage: Storage | null, key: string): EchoPrefs {
  if (!storage || !key) return { ...DEFAULT_ECHO_PREFS, skillNames: [] }
  try {
    const raw = storage.getItem(key)
    if (!raw) return { ...DEFAULT_ECHO_PREFS, skillNames: [] }
    return parseEchoPrefs(JSON.parse(raw))
  } catch {
    return { ...DEFAULT_ECHO_PREFS, skillNames: [] }
  }
}

/** 写回 localStorage；quota 或隐私模式下静默失败（偏好不是关键数据）。 */
export function saveEchoPrefs(storage: Storage | null, key: string, prefs: EchoPrefs): void {
  if (!storage || !key) return
  try {
    storage.setItem(key, JSON.stringify(prefs))
  } catch {
    // 忽略：写不进去只影响下次打开时的初始选择。
  }
}

/** 两组技能名是否等价（顺序无关）。 */
export function sameSkillSet(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false
  const set = new Set(a)
  return b.every((name) => set.has(name))
}
