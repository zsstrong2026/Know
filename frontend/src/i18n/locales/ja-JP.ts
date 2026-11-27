import common from './ja-JP/common.ts'
import auth from './ja-JP/auth.ts'
import chat from './ja-JP/chat.ts'
import agent from './ja-JP/agent.ts'
import knowledge from './ja-JP/knowledge.ts'
import datasource from './ja-JP/datasource.ts'
import model from './ja-JP/model.ts'
import settings from './ja-JP/settings.ts'
import system from './ja-JP/system.ts'
import local from './ja-JP/local.ts'

const isPlainObject = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === 'object' && !Array.isArray(value)

/** 上游模块为基线，本地 delta 递归覆盖；local.ts 只含本地分支新增的文案。 */
function deepMerge(base: unknown, extra: unknown): any {
  if (!isPlainObject(base) || !isPlainObject(extra)) return extra
  const out: Record<string, unknown> = { ...base }
  for (const [key, value] of Object.entries(extra)) {
    out[key] = key in out ? deepMerge(out[key], value) : value
  }
  return out
}

export default deepMerge(
  {
    ...common,
    ...auth,
    ...chat,
    ...agent,
    ...knowledge,
    ...datasource,
    ...model,
    ...settings,
    ...system,
  },
  local,
)
