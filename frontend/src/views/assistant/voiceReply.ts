/**
 * 语音对话的回复整理：模型联网搜索后常把工具结果片段（url="…" title="…"、裸链接、
 * Markdown 记号、字面量 \n）带进正文；语音字幕只需要干净的口语句子。
 * 这里只做展示层的清洗，不改动会话里保存的原始回复。
 */
export function cleanVoiceReply(raw: string): string {
  let text = raw || ''
  // 1) 字面量转义：模型有时把 \n 当作两个字符输出
  text = text.replace(/\\r\\n|\\n/g, '\n').replace(/\\t/g, ' ').replace(/\\"/g, '"')
  // 2) 引用片段：url="…" title="…"（含残留的单个字段）
  text = text.replace(/url\s*=\s*["'][^"']*["']\s*title\s*=\s*["'][^"']*["']/gi, ' ')
  text = text.replace(/\b(?:url|title)\s*=\s*["'][^"']*["']/gi, ' ')
  // 3) HTML / XML 标签（如 <result …>、<web url=…/>）
  text = text.replace(/<\/?[a-zA-Z][^>]*>/g, ' ')
  // 4) 裸链接
  text = text.replace(/https?:\/\/[^\s"'<>）)】\]]+/g, ' ')
  // 5) Markdown 记号（加粗、行内代码、标题前缀）
  text = text.replace(/\*\*|__|`{1,3}/g, '')
  text = text.replace(/^\s{0,3}#{1,6}\s*/gm, '')
  // 6) 空白整理：行内多空格合一，行首尾去空格，最多保留一个空行
  text = text.replace(/[ \t]+/g, ' ').replace(/ *\n */g, '\n').replace(/\n{3,}/g, '\n\n').trim()
  // 7) 清理因删除片段留下的空标点（如「，。」）与行首标点
  text = text.replace(/([，,；;])\s*([。！？!?])/g, '$2').replace(/^[，,；;：:\s]+/, '')
  return text
}

/**
 * 按句切分（句末标点或换行）。
 * final=false 时只返回已经完整的句子（流式过程中不出半句）。
 */
export function splitReplySentences(text: string, final: boolean): string[] {
  const out: string[] = []
  let start = 0
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (ch === '。' || ch === '！' || ch === '？' || ch === '!' || ch === '?' || ch === '\n') {
      const piece = text.slice(start, i + 1).trim()
      if (piece) out.push(piece)
      start = i + 1
    }
  }
  if (final) {
    const rest = text.slice(start).trim()
    if (rest) out.push(rest)
  }
  return out
}
