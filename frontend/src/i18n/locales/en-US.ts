import common from './en-US/common.ts'
import auth from './en-US/auth.ts'
import chat from './en-US/chat.ts'
import agent from './en-US/agent.ts'
import knowledge from './en-US/knowledge.ts'
import datasource from './en-US/datasource.ts'
import model from './en-US/model.ts'
import settings from './en-US/settings.ts'
import system from './en-US/system.ts'
import local from './en-US/local.ts'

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
