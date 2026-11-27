import common from './ko-KR/common.ts'
import auth from './ko-KR/auth.ts'
import chat from './ko-KR/chat.ts'
import agent from './ko-KR/agent.ts'
import knowledge from './ko-KR/knowledge.ts'
import datasource from './ko-KR/datasource.ts'
import model from './ko-KR/model.ts'
import settings from './ko-KR/settings.ts'
import system from './ko-KR/system.ts'
import local from './ko-KR/local.ts'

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
