<!--
  打字机文本（移植自 React Bits 的 TextType）。

  逐字显示一句话，可选光标闪烁、错字纠正、多句循环。原版依赖 gsap 做光标
  滑行与闪烁，这里改为「光标内联跟随 + CSS 动画」，去掉 gsap 依赖；
  Web Animations API 不可用或用户开启减少动效时直接整句显示。
-->
<template>
  <component :is="as" ref="containerRef" class="text-type" :class="className">
    <!-- 无障碍：屏幕阅读器直接读完整句子，忽略逐字动画区域 -->
    <span class="text-type__sr">{{ fullText }}</span>
    <span class="text-type__content" aria-hidden="true">
      <span v-if="prefix" class="text-type__prefix" :style="{ color: prefixColor }">{{ prefix }}</span>
      <span :style="{ color: currentColor }">
        <span v-for="(char, i) in visibleChars" :key="i" :ref="(el) => bindChar(el as Element | null)"
          class="text-type__char">{{ char }}</span>
        <span v-for="(char, i) in typoTail" :key="`typo-${i}`" :ref="(el) => bindChar(el as Element | null)"
          class="text-type__char">{{ char }}</span>
      </span>
      <span v-if="showCursor" class="text-type__cursor" :class="`text-type__cursor--${cursorStyle}`">
        <span class="text-type__blink">
          <template v-if="cursorStyle === 'character'">{{ cursorCharacter }}</template>
          <span v-else class="text-type__shape" />
        </span>
      </span>
    </span>
  </component>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    /** 一句话，或按顺序轮流打出的多句 */
    text: string | string[]
    /** 渲染的标签，如 h1 / span */
    as?: string
    /** 打字前固定显示的前缀，如「我们是 」 */
    prefix?: string
    /** 前缀颜色 */
    prefixColor?: string
    /** 每个字符的输入间隔（ms） */
    typingSpeed?: number
    /** 首句开始前的等待（ms） */
    initialDelay?: number
    /** 一句打完后停留多久再清除（ms） */
    pauseDuration?: number
    /** 删除单个字符的间隔（ms） */
    deletingSpeed?: number
    /** 是否在最后一句之后重新开始 */
    loop?: boolean
    /** 是否显示光标 */
    showCursor?: boolean
    /** 光标样式 */
    cursorStyle?: 'character' | 'bar' | 'block' | 'underscore'
    /** character 样式下使用的光标字符 */
    cursorCharacter?: string
    /** 每个字符出现的效果 */
    typeEffect?: 'none' | 'fade' | 'blur' | 'rise'
    /** 打错字的概率 0~1；错字会被发现、删除并纠正 */
    mistakes?: number
    /** 多句时依次使用的颜色 */
    textColors?: string[]
    /** 根节点附加类名 */
    className?: string
  }>(),
  {
    as: 'div',
    prefix: '',
    prefixColor: 'currentColor',
    typingSpeed: 50,
    initialDelay: 0,
    pauseDuration: 2000,
    deletingSpeed: 30,
    loop: true,
    showCursor: true,
    cursorStyle: 'character',
    cursorCharacter: '|',
    typeEffect: 'none',
    mistakes: 0,
    textColors: () => [],
    className: '',
  },
)

// 键盘相邻键，用于生成像真人打错的字符
const NEIGHBORS: Record<string, string> = {
  a: 'qwsz', b: 'vghn', c: 'xdfv', d: 'serfcx', e: 'wsdr', f: 'drtgvc',
  g: 'ftyhbv', h: 'gyujnb', i: 'ujko', j: 'huikmn', k: 'jiolm', l: 'kop',
  m: 'njk', n: 'bhjm', o: 'iklp', p: 'ol', q: 'wa', r: 'edft', s: 'awedxz',
  t: 'rfgy', u: 'yhji', v: 'cfgb', w: 'qase', x: 'zsdc', y: 'tghu', z: 'asx',
  0: '9p', 1: '2q', 2: '13w', 3: '24e', 4: '35r', 5: '46t', 6: '57y', 7: '68u', 8: '79i', 9: '80o',
}

const EFFECTS: Record<string, { keyframes: Keyframe[]; options: KeyframeAnimationOptions }> = {
  fade: {
    keyframes: [{ opacity: 0 }, { opacity: 1 }],
    options: { duration: 360, easing: 'cubic-bezier(0.25, 1, 0.5, 1)' },
  },
  blur: {
    keyframes: [{ opacity: 0, filter: 'blur(0.3em)' }, { opacity: 1, filter: 'blur(0em)' }],
    options: { duration: 520, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' },
  },
  rise: {
    keyframes: [{ opacity: 0, top: '0.6em' }, { opacity: 1, top: '0em' }],
    options: { duration: 480, easing: 'cubic-bezier(0.34, 1.4, 0.64, 1)' },
  },
}

/** 按字素切分，避免中文/emoji 被拆成半个字 */
const graphemes = (value: string): string[] => {
  if (typeof Intl !== 'undefined' && Intl.Segmenter) {
    const segmenter = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
    return Array.from(segmenter.segment(value), (part) => part.segment)
  }
  return Array.from(value)
}

const typoFor = (char: string): string | null => {
  const keys = NEIGHBORS[char.toLowerCase()]
  if (!keys) return null
  const pick = keys[Math.floor(Math.random() * keys.length)]
  return char === char.toLowerCase() ? pick : pick.toUpperCase()
}

const containerRef = ref<HTMLElement | null>(null)
const textIndex = ref(0)
const count = ref(0)
const isDeleting = ref(false)
const typo = ref<{ plan: string[]; tail: string[]; fixing: boolean } | null>(null)
const reduceMotion = ref(false)
const isVisible = ref(false)

const textArray = computed(() => (Array.isArray(props.text) ? props.text : [props.text]))
const index = computed(() => textIndex.value % Math.max(1, textArray.value.length))
const chars = computed(() => graphemes(textArray.value[index.value] ?? ''))
const total = computed(() => chars.value.length)
const shown = computed(() => Math.min(count.value, total.value))
const visibleChars = computed(() => chars.value.slice(0, shown.value))
const typoTail = computed(() => typo.value?.tail ?? [])
const currentColor = computed(() =>
  props.textColors.length ? props.textColors[index.value % props.textColors.length] : 'inherit',
)
const fullText = computed(() => props.prefix + textArray.value.join(' '))

/** 已播放过入场动画的元素；用 WeakSet 保证每个字符只动一次，不留引用 */
const animated = new WeakSet<Element>()

// 新字符挂载时播放一次入场动画（已有字符复用同一 DOM 节点，不会重复触发）
const bindChar = (el: Element | null) => {
  if (!el || reduceMotion.value || animated.has(el)) return
  const effect = EFFECTS[props.typeEffect]
  const node = el as HTMLElement
  if (!effect || typeof node.animate !== 'function') return
  animated.add(el)
  node.animate(effect.keyframes, effect.options)
}

let timer: ReturnType<typeof setTimeout> | null = null

const clearTimer = () => {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
}

/** 打字/删除的状态机：每次只推进一个字符，然后排下一次 */
const step = () => {
  clearTimer()
  if (!isVisible.value) return

  // 减少动效：直接显示整句，不进入打字循环
  if (reduceMotion.value) {
    count.value = total.value
    return
  }

  const wait = (ms: number, next: () => void) => {
    timer = setTimeout(next, ms)
  }
  const speed = Math.max(0, props.typingSpeed)

  if (!isDeleting.value) {
    if (typo.value) {
      // 错字：先补齐这段尾字，稍作停顿，再逐字删回正确位置
      if (!typo.value.fixing) {
        if (typo.value.tail.length < typo.value.plan.length) {
          wait(speed, () => {
            const t = typo.value
            if (t) typo.value = { ...t, tail: t.plan.slice(0, t.tail.length + 1) }
          })
        } else {
          wait(260 + Math.random() * 320, () => {
            const t = typo.value
            if (t) typo.value = { ...t, fixing: true }
          })
        }
      } else if (typo.value.tail.length) {
        wait(Math.max(45, props.deletingSpeed), () => {
          const t = typo.value
          if (t) typo.value = { ...t, tail: t.tail.slice(0, -1) }
        })
      } else {
        wait(90 + Math.random() * 140, () => { typo.value = null })
      }
    } else if (shown.value < total.value) {
      const lead = shown.value === 0 ? props.initialDelay : 0
      const wrong = props.mistakes > 0 && shown.value > 0 ? typoFor(chars.value[shown.value]) : null
      if (wrong && Math.random() < Math.min(1, props.mistakes) * 0.16) {
        wait(lead + speed, () => {
          const plan = [wrong]
          const follow = chars.value[shown.value + 1]
          if (follow && follow.trim() && Math.random() < 0.4) plan.push(follow)
          typo.value = { plan, tail: [wrong], fixing: false }
        })
      } else {
        wait(lead + speed, () => { count.value = shown.value + 1 })
      }
    } else if (props.loop || index.value < textArray.value.length - 1) {
      wait(props.pauseDuration, () => { isDeleting.value = true })
    }
  } else if (shown.value > 0) {
    wait(props.deletingSpeed, () => { count.value = shown.value - 1 })
  } else {
    typo.value = null
    isDeleting.value = false
    textIndex.value = (index.value + 1) % textArray.value.length
  }
}

// 任一影响进度的状态变化后重新排一步
watch([isVisible, isDeleting, shown, total, typo, index, textArray], step, { immediate: true })

let motionQuery: MediaQueryList | null = null
let observer: IntersectionObserver | null = null

const onMotionChange = () => {
  reduceMotion.value = motionQuery?.matches ?? false
  if (reduceMotion.value) {
    // 减少动效时直接显示整句，不播放逐字过程
    count.value = total.value
  }
}

onMounted(() => {
  motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)')
  reduceMotion.value = motionQuery.matches
  motionQuery.addEventListener('change', onMotionChange)

  // 滚动进视口后才开始，避免不可见时白跑定时器
  if (!containerRef.value || typeof IntersectionObserver === 'undefined') {
    isVisible.value = true
    return
  }
  observer = new IntersectionObserver(
    ([entry]) => {
      if (!entry.isIntersecting) return
      isVisible.value = true
      observer?.disconnect()
      observer = null
    },
    { threshold: 0.1 },
  )
  observer.observe(containerRef.value)
})

onBeforeUnmount(() => {
  clearTimer()
  motionQuery?.removeEventListener('change', onMotionChange)
  observer?.disconnect()
  observer = null
})
</script>

<style scoped>
.text-type {
  position: relative;
  display: inline-block;
  white-space: pre-wrap;
}

.text-type__sr {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

.text-type__char {
  position: relative;
}

.text-type__cursor {
  display: inline-block;
  white-space: pre;
  pointer-events: none;
}

.text-type__blink {
  display: inline-block;
  animation: text-type-blink 1s steps(1, end) infinite;
}

.text-type__cursor--character .text-type__blink {
  margin-left: 0.25rem;
}

.text-type__shape {
  display: inline-block;
  margin-left: 0.06em;
  background-color: currentColor;
}

.text-type__cursor--bar .text-type__shape {
  width: max(2px, 0.07em);
  height: 1.1em;
  vertical-align: -0.2em;
  border-radius: 1px;
}

.text-type__cursor--block .text-type__shape {
  width: 0.56em;
  height: 1.1em;
  vertical-align: -0.2em;
  border-radius: 0.06em;
}

.text-type__cursor--underscore .text-type__shape {
  width: 0.56em;
  height: max(2px, 0.075em);
  vertical-align: -0.12em;
  border-radius: 1px;
}

@keyframes text-type-blink {

  0%,
  49% {
    opacity: 1;
  }

  50%,
  100% {
    opacity: 0.15;
  }
}

@media (prefers-reduced-motion: reduce) {
  .text-type__blink {
    animation: none;
  }
}
</style>
