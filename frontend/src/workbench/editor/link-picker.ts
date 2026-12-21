/**
 * [[ 条目/标题选择器（DOM 弹层，不依赖 Vue 运行时）。
 *
 * 流程：
 *   - `[[关键字` → 列出当前用户墨匣条目（canvas / database / meeting，最近更新优先）；
 *   - `[[条目关键字#标题关键字` → 先选条目，再列该条目 heading_index 的标题候选（按关键字过滤）；
 *   - 只允许选择已有条目/标题；无结果时展示空态，不生成链接节点。
 */
import i18n from '@/i18n'
import { listWorkbenchItems } from '@/api/workbench'
import type { WorkbenchHeadingRef, WorkbenchItem } from '@/types/workbench'
import { splitLinkQuery } from './link-trigger'

export interface LinkPickerSelection {
  item: WorkbenchItem
  heading?: WorkbenchHeadingRef
}

interface PickerRow {
  key: string
  label: string
  sub?: string
  onSelect: () => void
}

interface PickerOptions {
  query: string
  rect?: { left: number; bottom: number; top: number } | null
  headingsFor: (itemId: string) => Promise<WorkbenchHeadingRef[]>
}

const KIND_LABEL: Record<string, string> = {
  canvas: '文档/画布',
  database: '事项库',
  meeting: '会议',
}

function t(key: string): string {
  return String(i18n.global.t(key))
}

export function pickLinkTarget(options: PickerOptions): Promise<LinkPickerSelection | null> {
  return new Promise((resolve) => {
    let settled = false
    let rows: PickerRow[] = []
    let active = 0
    let loading = true
    let emptyHint = t('workbench.linkPicker.empty')
    const root = document.createElement('div')
    root.className = 'wb-link-picker'
    root.setAttribute('role', 'listbox')
    document.body.appendChild(root)

    const place = () => {
      const width = 320
      if (options.rect) {
        const left = Math.max(8, Math.min(options.rect.left, window.innerWidth - width - 8))
        const below = options.rect.bottom + 6
        const maxTop = window.innerHeight - 300
        root.style.left = `${left}px`
        root.style.top = `${Math.max(8, Math.min(below, maxTop))}px`
      } else {
        root.style.left = `${Math.max(8, (window.innerWidth - width) / 2)}px`
        root.style.top = '120px'
      }
    }

    const render = () => {
      const header = document.createElement('div')
      header.className = 'wb-link-picker-header'
      header.textContent = loading
        ? t('workbench.linkPicker.placeholder')
        : rows.length === 0
          ? emptyHint
          : t('workbench.linkPicker.placeholder')
      root.replaceChildren(header)
      if (loading || rows.length === 0) return
      rows.forEach((row, index) => {
        const el = document.createElement('div')
        el.className = `wb-link-picker-item${index === active ? ' is-active' : ''}`
        el.setAttribute('role', 'option')
        const label = document.createElement('span')
        label.className = 'wb-link-picker-label'
        label.textContent = row.label
        el.appendChild(label)
        if (row.sub) {
          const sub = document.createElement('span')
          sub.className = 'wb-link-picker-sub'
          sub.textContent = row.sub
          el.appendChild(sub)
        }
        el.addEventListener('mousedown', (event) => {
          event.preventDefault()
          row.onSelect()
        })
        root.appendChild(el)
      })
    }

    const finish = (value: LinkPickerSelection | null) => {
      if (settled) return
      settled = true
      window.removeEventListener('keydown', onKeydown, true)
      document.removeEventListener('mousedown', onOutside, true)
      root.remove()
      resolve(value)
    }

    const onKeydown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        finish(null)
        return
      }
      if (loading || rows.length === 0) return
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        event.stopPropagation()
        active = (active + 1) % rows.length
        render()
      } else if (event.key === 'ArrowUp') {
        event.preventDefault()
        event.stopPropagation()
        active = (active - 1 + rows.length) % rows.length
        render()
      } else if (event.key === 'Enter') {
        event.preventDefault()
        event.stopPropagation()
        rows[active]?.onSelect()
      }
    }

    const onOutside = (event: MouseEvent) => {
      if (!root.contains(event.target as Node)) finish(null)
    }

    window.addEventListener('keydown', onKeydown, true)
    document.addEventListener('mousedown', onOutside, true)

    const showHeadings = async (item: WorkbenchItem, headingQuery: string) => {
      loading = true
      rows = []
      render()
      const headings = await options.headingsFor(item.id)
      const keyword = headingQuery.trim().toLowerCase()
      const filtered = keyword
        ? headings.filter((h) => h.text.toLowerCase().includes(keyword))
        : headings
      loading = false
      emptyHint = t('workbench.linkPicker.headingEmpty')
      active = 0
      rows = filtered.map((heading) => ({
        key: heading.id,
        label: heading.text || '未命名标题',
        sub: item.title,
        onSelect: () => finish({ item, heading }),
      }))
      render()
    }

    const load = async () => {
      const { itemQuery, headingQuery } = splitLinkQuery(options.query)
      loading = true
      render()
      try {
        const page = await listWorkbenchItems({
          q: itemQuery.trim() || undefined,
          limit: 20,
        })
        const items = page.items ?? []
        loading = false
        active = 0
        rows = items.map((item) => ({
          key: item.id,
          label: item.title || '未命名',
          sub: KIND_LABEL[item.kind] ?? item.kind,
          onSelect: () => {
            if (headingQuery !== null) {
              void showHeadings(item, headingQuery)
            } else {
              finish({ item })
            }
          },
        }))
        render()
      } catch {
        loading = false
        rows = []
        emptyHint = t('workbench.linkPicker.empty')
        render()
      }
    }

    place()
    render()
    void load()
  })
}
