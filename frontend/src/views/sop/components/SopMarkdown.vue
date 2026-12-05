<template>
  <!-- 运行详情内的 Markdown 文本：解析后统一过 sanitizeHTML，模型输出里的 HTML 不会被执行 -->
  <div class="sop-markdown" v-html="html" />
</template>

<script setup lang="ts">
/**
 * 紧凑版 Markdown 渲染（运行详情专用）。
 *
 * 与 PmMarkdown 的差异：不加载 mermaid（运行日志里几乎不出现图表，多载一份不划算），
 * 排版更紧凑，适合塞进流式输出行与节点任务书面板。
 */
import { computed } from 'vue';
import { marked } from 'marked';
import { sanitizeHTML } from '@/utils/security';

const props = defineProps<{ content: string }>();

const html = computed(() => {
  const source = (props.content || '').trim();
  if (!source) return '';
  const raw = marked.parse(source, { breaks: true, gfm: true, async: false }) as string;
  return sanitizeHTML(raw);
});
</script>

<style lang="less" scoped>
.sop-markdown {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  line-height: 1.72;
  word-break: break-word;
  white-space: normal;

  :deep(> :first-child) {
    margin-top: 0;
  }

  :deep(> :last-child) {
    margin-bottom: 0;
  }

  :deep(h1),
  :deep(h2),
  :deep(h3),
  :deep(h4),
  :deep(h5) {
    margin: var(--app-space-3) 0 var(--app-space-1);
    font-size: var(--app-text-sm);
    font-weight: 600;
    line-height: 1.5;
    color: var(--td-text-color-primary);
  }

  :deep(h1) {
    font-size: var(--app-text-md);
  }

  :deep(p) {
    margin: var(--app-space-1) 0;
  }

  :deep(ul),
  :deep(ol) {
    margin: var(--app-space-1) 0;
    padding-left: 18px;
  }

  :deep(li) {
    margin: 2px 0;
  }

  :deep(blockquote) {
    margin: var(--app-space-2) 0;
    padding: 2px var(--app-space-2);
    border-left: 2px solid var(--td-component-stroke);
    color: var(--td-text-color-secondary);
  }

  :deep(code) {
    padding: 0 3px;
    border-radius: 3px;
    background: var(--td-bg-color-secondarycontainer);
    font-family: var(--app-font-family-mono);
    font-size: var(--app-text-2xs);
  }

  :deep(pre) {
    margin: var(--app-space-2) 0;
    padding: var(--app-space-2);
    border-radius: var(--app-radius-xs);
    background: var(--td-bg-color-secondarycontainer);
    overflow-x: auto;

    code {
      padding: 0;
      background: transparent;
    }
  }

  :deep(table) {
    width: 100%;
    margin: var(--app-space-2) 0;
    border-collapse: collapse;
    font-size: var(--app-text-xs);
  }

  :deep(th),
  :deep(td) {
    padding: 4px 6px;
    border: 1px solid var(--td-component-border);
    text-align: left;
  }

  :deep(th) {
    background: var(--td-bg-color-secondarycontainer);
    font-weight: 600;
  }

  :deep(hr) {
    margin: var(--app-space-3) 0;
    border: 0;
    border-top: 1px solid var(--td-component-stroke);
  }
}
</style>
