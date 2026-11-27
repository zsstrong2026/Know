import common from './zh-CN/common.ts'
import auth from './zh-CN/auth.ts'
import chat from './zh-CN/chat.ts'
import agent from './zh-CN/agent.ts'
import knowledge from './zh-CN/knowledge.ts'
import datasource from './zh-CN/datasource.ts'
import model from './zh-CN/model.ts'
import settings from './zh-CN/settings.ts'
import system from './zh-CN/system.ts'
import local from './zh-CN/local.ts'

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
