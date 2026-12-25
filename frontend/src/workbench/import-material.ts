/**
 * 导入资料（P4-1，实现方案 §12.3）。
 *
 * 两条路径共用一套「选文件 → 校验 → 逐文件导入 → 失败可重试」的状态机：
 *   - 生成文档：先调服务端把文件解析成 Markdown，再由前端离屏生成 Y.Doc 并创建
 *     文档条目（出现在「最近」中，可在线编辑）；
 *   - 作为画布附件：本模块逐个上传为条目资产，失败项保留在列表里可单独重试。
 *
 * 这里刻意不依赖 Vue / axios，便于用 `tsx --test` 直接验证校验与重试口径。
 */

/** 文档导入路径的默认上限：与后端 MAX_FILE_SIZE_MB 默认值一致；调用方可用运行时值覆盖。 */
export const IMPORT_MAX_BYTES = 50 * 1024 * 1024

/** 附件路径的上限：与后端 types.WorkbenchMaxAssetBytes（20MB）保持同一口径。 */
export const ATTACHMENT_MAX_BYTES = 20 * 1024 * 1024

/** 可转换为可编辑文档的格式；`accept` 与校验都从这里取，避免两处口径不一致。 */
export const IMPORT_ACCEPT = '.docx,.md,.markdown,.txt,.html,.htm,.pdf'

/** 作为附件时仍沿用原先的知识库导入格式范围。 */
export const ATTACHMENT_ACCEPT = '.pdf,.docx,.pptx,.xlsx,.md,.markdown,.html,.htm'

export type ImportTaskState = 'pending' | 'uploading' | 'done' | 'failed'

export interface ImportTask {
  /** 列表内唯一键：同名文件可以选两次，不能用名字当 key。 */
  key: string
  file: File
  state: ImportTaskState
  /** 上传成功后的条目资产 id（附件路径用）。 */
  assetId?: string
  /** 生成成功后的文档条目 id（文档路径用）。 */
  itemId?: string
  /** 文档内容超长被截断时为 true。 */
  truncated?: boolean
  error?: string
}

export interface RejectedFile {
  name: string
  reason: 'empty' | 'too_large' | 'unsupported'
}

export interface PickedFiles {
  accepted: File[]
  rejected: RejectedFile[]
}

/** 取小写扩展名（含点）；没有扩展名返回空串。 */
export function fileExtension(name: string): string {
  const index = name.lastIndexOf('.')
  return index <= 0 ? '' : name.slice(index).toLowerCase()
}

/** 文件名去掉扩展名作为文档标题；空标题回退到调用方给的兜底文案。 */
export function documentTitleFromFileName(name: string, fallback: string): string {
  const ext = fileExtension(name)
  const base = (ext ? name.slice(0, -ext.length) : name).trim()
  return (base || fallback).slice(0, 80)
}

/** 校验一批文件：空文件、超限、非支持格式分别拒绝，并保留可导入的部分。 */
export function pickImportFiles(
  files: File[],
  maxBytes = IMPORT_MAX_BYTES,
  accept = IMPORT_ACCEPT,
): PickedFiles {
  const extensions = accept.split(',')
  const accepted: File[] = []
  const rejected: RejectedFile[] = []
  for (const file of files) {
    if (file.size <= 0) {
      rejected.push({ name: file.name, reason: 'empty' })
      continue
    }
    if (file.size > maxBytes) {
      rejected.push({ name: file.name, reason: 'too_large' })
      continue
    }
    if (!extensions.includes(fileExtension(file.name))) {
      rejected.push({ name: file.name, reason: 'unsupported' })
      continue
    }
    accepted.push(file)
  }
  return { accepted, rejected }
}

/** 用「文件名 + 序号」生成稳定 key，重试时沿用同一个任务行。 */
export function createImportTasks(files: File[]): ImportTask[] {
  return files.map((file, index) => ({ key: `${index}:${file.name}`, file, state: 'pending' }))
}

/** 还有多少项没处理完（pending / uploading）；用于禁用「导入」按钮。 */
export function pendingCount(tasks: ImportTask[]): number {
  return tasks.filter((task) => task.state === 'pending' || task.state === 'uploading').length
}

/** 失败项数量；决定是否显示「重试失败项」。 */
export function failedCount(tasks: ImportTask[]): number {
  return tasks.filter((task) => task.state === 'failed').length
}

/** 成功项数量。 */
export function doneCount(tasks: ImportTask[]): number {
  return tasks.filter((task) => task.state === 'done').length
}

/** 把失败项重置为待处理，供「重试失败项」复用同一条链路。 */
export function resetFailedTasks(tasks: ImportTask[]): ImportTask[] {
  return tasks.map((task) =>
    task.state === 'failed' ? { key: task.key, file: task.file, state: 'pending' } : task,
  )
}

/** 一份上传失败的原因文案 key 由调用方决定，这里只保留 message 本身。 */
export interface ImportUploadResult {
  assetId: string
}

/** 文档导入单文件结果：生成成功的条目 id 与是否截断。 */
export interface DocumentImportResult {
  itemId: string
  truncated?: boolean
}

/**
 * 逐个处理（串行），文档生成与附件上传共用同一套状态机。
 *
 * 串行而不是并发：单个文件通常几十 MB，解析也可能耗时；并发会把带宽切碎
 * 且更难给出稳定的进度文案，数量本来就不多，串行更可预测。
 *
 * `onChange` 每次状态变化都会回调一次，调用方据此刷新列表。
 */
async function runTasks(
  tasks: ImportTask[],
  run: (file: File) => Promise<Partial<Pick<ImportTask, 'assetId' | 'itemId' | 'truncated'>>>,
  onChange: (tasks: ImportTask[]) => void,
): Promise<ImportTask[]> {
  const next = tasks.map((task) => ({ ...task }))
  for (let index = 0; index < next.length; index += 1) {
    const task = next[index]
    if (task.state !== 'pending') continue
    task.state = 'uploading'
    onChange([...next])
    try {
      const result = await run(task.file)
      task.state = 'done'
      task.assetId = result.assetId
      task.itemId = result.itemId
      task.truncated = result.truncated
      task.error = undefined
    } catch (error) {
      task.state = 'failed'
      task.error = error instanceof Error ? error.message : String(error ?? '')
    }
    onChange([...next])
  }
  return next
}

/** 逐个上传附件（串行）。 */
export async function runImportTasks(
  tasks: ImportTask[],
  upload: (file: File) => Promise<ImportUploadResult>,
  onChange: (tasks: ImportTask[]) => void,
): Promise<ImportTask[]> {
  return runTasks(tasks, async (file) => ({ assetId: (await upload(file)).assetId }), onChange)
}

/** 逐个解析并生成墨匣文档（串行）。 */
export async function runDocumentImportTasks(
  tasks: ImportTask[],
  importDocument: (file: File) => Promise<DocumentImportResult>,
  onChange: (tasks: ImportTask[]) => void,
): Promise<ImportTask[]> {
  return runTasks(tasks, importDocument, onChange)
}

/** 成功生成的文档数量（用于完成提示）。 */
export function generatedCount(tasks: ImportTask[]): number {
  return tasks.filter((task) => task.state === 'done' && task.itemId).length
}

/** 成功上传的附件元数据，交给编辑器插入 attachment 块。 */
export interface ImportedAttachment {
  assetId: string
  name: string
  size: number
  type: string
}

/** 从任务列表里收集可插入的附件；只取 done 且带 assetId 的项。 */
export function collectAttachments(tasks: ImportTask[]): ImportedAttachment[] {
  const result: ImportedAttachment[] = []
  for (const task of tasks) {
    if (task.state !== 'done' || !task.assetId) continue
    result.push({
      assetId: task.assetId,
      name: task.file.name,
      size: task.file.size,
      type: task.file.type || 'application/octet-stream',
    })
  }
  return result
}
