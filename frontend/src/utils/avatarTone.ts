// 会议室消息与智能体头像共用的「雾面」色板（方案 B）。
// 同一 seed 稳定映射到 5 个低饱和色相之一：浅底深字，不与品牌绿抢视觉。
const TONE_COUNT = 5;

/** 由 agent_id / 名称等稳定种子取头像色板类名 */
export function avatarToneClass(seed: string): string {
  let hash = 0;
  for (let i = 0; i < seed.length; i += 1) {
    hash = (hash * 31 + seed.charCodeAt(i)) % 1000003;
  }
  return `avatar-tone-${hash % TONE_COUNT}`;
}
