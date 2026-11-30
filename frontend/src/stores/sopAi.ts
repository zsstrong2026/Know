// AI 编排面板的会话记忆：按模板 id 保存，切走画布再切回不丢聊天记录与待应用草稿。
import { ref } from 'vue';
import { defineStore } from 'pinia';
import type { SopDefinition } from '@/api/sop';

export interface SopAiMessage {
  role: 'user' | 'assistant';
  text: string;
}

export interface SopAiSkip {
  op: string;
  reason: string;
}

export interface SopAiSession {
  messages: SopAiMessage[];
  pendingDefinition: SopDefinition | null;
  skipped: SopAiSkip[];
  scenario: string;
}

/** 还没有模板 id 时（新建流程）共用的键。 */
export const SOP_AI_NEW_KEY = '__new__';

const emptySession = (): SopAiSession => ({
  messages: [],
  pendingDefinition: null,
  skipped: [],
  scenario: 'product',
});

/** 供组件构造兜底会话（store 里没有该模板时避免空引用）。 */
export function createSopAiSession(): SopAiSession {
  return emptySession();
}

export const useSopAiStore = defineStore('sopAi', () => {
  const sessions = ref<Record<string, SopAiSession>>({});

  /** 取会话（不存在时建一个空会话）。 */
  function ensure(key: string): SopAiSession {
    if (!sessions.value[key]) sessions.value[key] = emptySession();
    return sessions.value[key];
  }

  function reset(key: string): void {
    sessions.value[key] = emptySession();
  }

  return { sessions, ensure, reset };
});
