import common from './zh-TW/common.ts'
import auth from './zh-TW/auth.ts'
import chat from './zh-TW/chat.ts'
import agent from './zh-TW/agent.ts'
import knowledge from './zh-TW/knowledge.ts'
import datasource from './zh-TW/datasource.ts'
import model from './zh-TW/model.ts'
import settings from './zh-TW/settings.ts'
import system from './zh-TW/system.ts'
import local from './zh-TW/local.ts'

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
