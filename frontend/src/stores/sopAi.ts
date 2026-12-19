// AI 编排面板的会话记忆：按模板 id 保存，切走画布再切回不丢聊天记录与待应用草稿。
import { ref } from 'vue';
import { defineStore } from 'pinia';
import type { SopDefinition, SopFlowReview } from '@/api/sop';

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
  /** 流程生成前的评审结果：非空时画布不变，等用户确认后再生成。 */
  review: SopFlowReview | null;
  /** 本轮评审的原始流程需求（确认生成时作为主指令）。 */
  reviewPrompt: string;
  /** 多轮确认中用户补充/答复的文本（确认生成时一并带给模型）。 */
  reviewReplies: string[];
}

/** 还没有模板 id 时（新建流程）共用的键。 */
export const SOP_AI_NEW_KEY = '__new__';

const emptySession = (): SopAiSession => ({
  messages: [],
  pendingDefinition: null,
  skipped: [],
  review: null,
  reviewPrompt: '',
  reviewReplies: [],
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
