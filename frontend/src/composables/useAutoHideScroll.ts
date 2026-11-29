import { onBeforeUnmount, ref } from 'vue'

/**
 * 滚动条自动显隐。
 *
 * 滚动时置为 true，停止滚动 idleMs 后置回 false；
 * 组件把 scrolling 绑成类名，由样式决定滚动条是否可见，
 * 这样不滚动时滚动条完全隐藏，不占视觉空间。
 */
export function useAutoHideScroll(idleMs = 700) {
  const scrolling = ref(false)
  let timer: ReturnType<typeof setTimeout> | null = null

  function onScroll() {
    scrolling.value = true
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => {
      scrolling.value = false
      timer = null
    }, idleMs)
  }

  onBeforeUnmount(() => {
    if (timer) clearTimeout(timer)
    timer = null
  })

  return { scrolling, onScroll }
}
