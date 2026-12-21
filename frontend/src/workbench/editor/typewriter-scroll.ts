/**
 * 打字机滚动（Obsidian 的 Typewriter mode）。
 *
 * 开启后，输入光标所在行保持在滚动容器的垂直中线：
 * 光标移动 / 输入时按光标矩形与容器中线之差修正 scrollTop。
 *
 * 文档末尾需要额外留白（半屏高），否则最后一行受最大滚动距离限制永远
 * 只能停在视口底部——用户持续在文末输入时会觉得「没有效果」。开启时给
 * 容器加 `wb-typewriter` 类并写入 `--wb-typewriter-bottom-space`，
 * 由 typewriter-scroll.css 让页面根容器随内容增高并补上底部留白。
 *
 * 只调整 DOM 滚动位置与留白：不写 Y.Doc、不触发保存、不改 BlockSuite store。
 * 只在 page 形态安装（edgeless 由画布自己管理视口，没有纵向滚动容器）。
 */

export interface TypewriterScrollGeometry {
  scrollTop: number
  scrollHeight: number
  clientHeight: number
  /** 光标矩形相对视口顶部 */
  caretTop: number
  caretHeight: number
  /** 滚动容器内容区顶部相对视口（含边框偏移） */
  containerTop: number
}

/**
 * 计算把光标移到容器垂直中线后的目标 scrollTop（纯函数，便于单测）。
 * 结果钳制在 [0, scrollHeight - clientHeight]。
 */
export function typewriterScrollTop(geometry: TypewriterScrollGeometry): number {
  const { scrollTop, scrollHeight, clientHeight, caretTop, caretHeight, containerTop } = geometry
  const maxScroll = Math.max(0, scrollHeight - clientHeight)
  const caretCenter = caretTop + caretHeight / 2
  const viewportCenter = containerTop + clientHeight / 2
  const next = scrollTop + (caretCenter - viewportCenter)
  return Math.min(maxScroll, Math.max(0, next))
}

export interface TypewriterScrollOptions {
  /** 每次触发时实时读取开关（切换后无需重装监听） */
  enabled(): boolean
}

export interface TypewriterScrollHandle {
  /** 开关变化后同步留白并按当前光标对齐一次（开启 / 关闭 / 视图重建后调用） */
  sync(): void
  destroy(): void
}

/** 开启打字机滚动时给滚动容器加的类名（样式见 typewriter-scroll.css） */
const ENABLED_CLASS = 'wb-typewriter'
/** 底部留白高度变量，由本模块按容器当前高度写入 */
const BOTTOM_SPACE_VAR = '--wb-typewriter-bottom-space'

/**
 * 在页面滚动容器上安装打字机滚动。
 *
 * 监听 selectionchange（打字、方向键、点击都会触发）与 input（兼容输入法提交后
 * 光标矩形尚未更新的时序），用 rAF 合并；滚动只由本模块触发，不监听 scroll，
 * 因此用户用滚轮临时翻看时不会被立刻拉回，下一次移动光标才重新对齐。
 */
export function installTypewriterScroll(
  container: HTMLElement,
  options: TypewriterScrollOptions,
): TypewriterScrollHandle {
  const doc = container.ownerDocument
  const win = doc.defaultView
  let frame = 0
  let destroyed = false

  /** 按开关与容器高度同步类名与文末半屏留白 */
  const syncBottomSpace = () => {
    if (!options.enabled()) {
      container.classList.remove(ENABLED_CLASS)
      container.style.removeProperty(BOTTOM_SPACE_VAR)
      return
    }
    container.classList.add(ENABLED_CLASS)
    // 半屏高：让最后一行也能滚到容器垂直中线
    const height = Math.max(0, Math.round(container.clientHeight / 2))
    container.style.setProperty(BOTTOM_SPACE_VAR, `${height}px`)
  }

  const requestFrame = (callback: () => void): number => {
    if (typeof win?.requestAnimationFrame === 'function') return win.requestAnimationFrame(callback)
    return setTimeout(callback, 16) as unknown as number
  }
  const cancelFrame = (id: number): void => {
    if (typeof win?.cancelAnimationFrame === 'function') win.cancelAnimationFrame(id)
    else clearTimeout(id)
  }

  /** 取当前焦点所在的光标矩形（视口坐标）；拿不到返回 null */
  const readCaretRect = (): DOMRect | null => {
    const selection = win?.getSelection?.()
    if (!selection || selection.rangeCount === 0) return null
    const focusNode = selection.focusNode
    if (!focusNode || !container.contains(focusNode)) return null
    // 焦点在别的输入框（例如顶栏标题）时不能拿旧光标去滚动正文
    const active = doc.activeElement
    if (active && active !== doc.body && !container.contains(active)) return null

    const range = doc.createRange()
    range.setStart(focusNode, selection.focusOffset)
    range.collapse(true)
    const rect = range.getBoundingClientRect()
    if (rect.height > 0) return rect

    // 空段落或部分浏览器下折叠 Range 给不出高度：退回所在块元素的外框
    const element =
      focusNode.nodeType === Node.ELEMENT_NODE
        ? (focusNode as Element)
        : focusNode.parentElement
    const block = element?.closest?.('[data-block-id]') ?? element
    const blockRect = block?.getBoundingClientRect()
    return blockRect && blockRect.height > 0 ? blockRect : null
  }

  const adjust = () => {
    frame = 0
    if (destroyed || !options.enabled()) return
    if (container.scrollHeight <= container.clientHeight) return
    const caretRect = readCaretRect()
    if (!caretRect) return
    const containerRect = container.getBoundingClientRect()
    const next = typewriterScrollTop({
      scrollTop: container.scrollTop,
      scrollHeight: container.scrollHeight,
      clientHeight: container.clientHeight,
      caretTop: caretRect.top,
      caretHeight: caretRect.height,
      containerTop: containerRect.top + container.clientTop,
    })
    // 亚像素抖动不写回，避免每帧触发重排
    if (Math.abs(next - container.scrollTop) < 0.5) return
    container.scrollTop = Math.round(next)
  }

  const schedule = () => {
    if (destroyed || !options.enabled() || frame) return
    frame = requestFrame(adjust)
  }

  /** 容器尺寸变化（窗口缩放 / AI 侧栏开合）时重算留白高度并重新对齐 */
  const onResize = () => {
    if (destroyed) return
    syncBottomSpace()
    schedule()
  }
  let resizeObserver: ResizeObserver | null = null
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(onResize)
    resizeObserver.observe(container)
  }

  doc.addEventListener('selectionchange', schedule)
  container.addEventListener('input', schedule)
  syncBottomSpace()
  schedule()

  return {
    sync() {
      syncBottomSpace()
      schedule()
    },
    destroy() {
      destroyed = true
      if (frame) cancelFrame(frame)
      frame = 0
      resizeObserver?.disconnect()
      resizeObserver = null
      container.classList.remove(ENABLED_CLASS)
      container.style.removeProperty(BOTTOM_SPACE_VAR)
      doc.removeEventListener('selectionchange', schedule)
      container.removeEventListener('input', schedule)
    },
  }
}
