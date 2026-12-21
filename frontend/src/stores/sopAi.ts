// AI 编排面板的会话记忆：按模板 id 保存，切走画布/刷新页面后聊天记录与待应用草稿都还在。
import { ref, watch } from 'vue';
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

/** localStorage 持久化键：刷新/重开页面后恢复各模板的编排会话历史。 */
export const SOP_AI_STORAGE_KEY = 'know:sop-ai:sessions:v1';
const MAX_PERSISTED_SESSIONS = 30;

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

/** 把本地恢复的原始数据规整成可安全渲染的会话对象。 */
function normalizeSession(raw: unknown): SopAiSession | null {
  if (!raw || typeof raw !== 'object') return null;
  const obj = raw as Record<string, unknown>;
  const messages = Array.isArray(obj.messages)
    ? obj.messages
        .filter((msg): msg is { role: string; text: string } => !!msg && typeof msg === 'object')
        .map((msg) => ({
          role: msg.role === 'assistant' ? ('assistant' as const) : ('user' as const),
          text: typeof msg.text === 'string' ? msg.text : String(msg.text ?? ''),
        }))
    : [];
  const skipped = Array.isArray(obj.skipped)
    ? obj.skipped
        .filter((item): item is { op: string; reason: string } => !!item && typeof item === 'object')
        .map((item) => ({
          op: String(item.op ?? ''),
          reason: String(item.reason ?? ''),
        }))
    : [];
  const review =
    obj.review && typeof obj.review === 'object' ? (obj.review as SopFlowReview) : null;
  const pendingDefinition =
    obj.pendingDefinition && typeof obj.pendingDefinition === 'object'
      ? (obj.pendingDefinition as SopDefinition)
      : null;
  return {
    messages,
    pendingDefinition,
    skipped,
    review,
    reviewPrompt: typeof obj.reviewPrompt === 'string' ? obj.reviewPrompt : '',
    reviewReplies: Array.isArray(obj.reviewReplies)
      ? obj.reviewReplies.map((reply) => String(reply ?? '')).filter(Boolean)
      : [],
  };
}

/** 从 localStorage 恢复会话（不可用或无数据时返回空表，不影响主流程）。 */
function loadPersistedSessions(): Record<string, SopAiSession> {
  if (typeof localStorage === 'undefined') return {};
  try {
    const raw = localStorage.getItem(SOP_AI_STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object') return {};
    const out: Record<string, SopAiSession> = {};
    for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
      const session = normalizeSession(value);
      if (session) out[key] = session;
    }
    return out;
  } catch {
    return {};
  }
}

/** 持久化会话：跳过空会话、限制最多保留的模板数；超出配额时静默降级。 */
function persistSessions(sessions: Record<string, SopAiSession>): void {
  if (typeof localStorage === 'undefined') return;
  try {
    const keys = Object.keys(sessions);
    const kept = keys.slice(Math.max(0, keys.length - MAX_PERSISTED_SESSIONS));
    const payload: Record<string, SopAiSession> = {};
    for (const key of kept) {
      const session = sessions[key];
      // 只落有效内容：完全空白的会话不占空间
      const hasContent =
        session.messages.length > 0 ||
        !!session.review ||
        !!session.pendingDefinition ||
        session.skipped.length > 0;
      if (hasContent) payload[key] = session;
    }
    localStorage.setItem(SOP_AI_STORAGE_KEY, JSON.stringify(payload));
  } catch {
    // 隐私模式 / 配额不足：内存会话继续可用，不弹错误打扰编排
  }
}

export const useSopAiStore = defineStore('sopAi', () => {
  const sessions = ref<Record<string, SopAiSession>>(loadPersistedSessions());

  // 深度监听会话变更并节流落盘（用户连续输入/追加消息时只写一次）
  let timer: ReturnType<typeof setTimeout> | null = null;
  watch(
    sessions,
    () => {
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        persistSessions(sessions.value);
      }, 150);
    },
    { deep: true },
  );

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
