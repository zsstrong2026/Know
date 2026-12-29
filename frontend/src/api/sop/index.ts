// SOP 工作台的类型镜像与 REST 客户端。
//
// 类型区逐字对齐后端 DTO（internal/types/sop_*.go、handler 内联结构、
// service/sop/approval_aggregate.go）；字段名即前后端契约，不得改名。
// 函数区返回**解包后的 data**（后端包络为 { success, data }）。
import { buildAuthHeaders, del, get, patch, post, postUpload, put } from '@/utils/request';
import { getApiBaseUrl } from '@/utils/api-base';
import type { AskUserField } from '@/utils/askUser';

export const SOP_BASE = '/api/v1/sop';

// ---- 枚举 ----

export type ItemStatus =
  | 'backlog'
  | 'todo'
  | 'in_progress'
  | 'in_review'
  | 'done'
  | 'closed'
  | 'blocked'
  | 'cancelled';

export type RunStatus =
  | 'queued'
  | 'running'
  | 'waiting'
  | 'succeeded'
  | 'failed'
  | 'cancelled'
  | 'paused';

export type NodeStatus =
  | 'pending'
  | 'running'
  | 'waiting_approval'
  | 'pending_input'
  | 'succeeded'
  | 'failed'
  | 'cancelled'
  | 'skipped';

export type ExecState = 'none' | 'running' | 'intervene' | 'pr' | 'closed';

export type CliKind =
  | 'opencode'
  | 'cursor-agent'
  | 'agy'
  | 'kimi'
  | 'pi'
  | 'dsh'
  | 'zcode'
  | 'claude'
  | 'codebuddy'
  | 'codex';

export const CLI_KINDS: CliKind[] = [
  'opencode', 'cursor-agent', 'agy', 'kimi', 'pi',
  'dsh', 'zcode', 'claude', 'codebuddy', 'codex',
];

export type TemplateStatus = 'draft' | 'published' | 'archived';
export type NodeType = 'agent' | 'script' | 'action' | 'approval' | 'sop' | 'preview';
export type ExecutorKind = 'platform_agent' | 'cli';
export type OnFailure = 'loop' | 'reject' | 'fail' | 'human';
export type ArtifactCheckType = 'exists' | 'contains' | 'command';

// ---- 项目 ----

export interface SopRepo {
  id: string;
  name: string;
  url: string;
  branch: string;
  default: boolean;
}

export interface SopProject {
  id: string;
  owner_user_id: string;
  name: string;
  description: string;
  code: string;
  next_item_no: number;
  kb_id: string;
  kb_owner: string;
  brief_knowledge_id: string;
  brief_rendered_seq: number;
  default_template_id: string;
  default_executor: string;
  /** 新建事项时「AI 拆解」默认选中的智能体；空串=跟随空间默认对话模型。 */
  default_agent_id: string;
  on_run_success_item_status: string;
  notify_on_gate_or_fail: boolean;
  workspace_root: string;
  repos: SopRepo[];
  /** 项目引用的已发布编译资产 ID（执行时注入节点任务书） */
  compile_asset_ids: string[];
  status: string;
  domain_data: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

export type KBMode = 'new' | 'existing' | 'none';

export interface SopProjectInput {
  name?: string;
  description?: string;
  code?: string;
  repos?: SopRepo[];
  kb_id?: string;
  default_template_id?: string;
  default_executor?: string;
  /** 传空串表示显式改回「跟随空间默认对话模型」；不传则不修改。 */
  default_agent_id?: string;
  on_run_success_item_status?: string;
  notify_on_gate_or_fail?: boolean;
  workspace_root?: string;
  /** 项目引用的已发布编译资产 ID；不传不修改，传空数组显式清空。 */
  compile_asset_ids?: string[];
  /** 只在创建时生效：new=自动建库 / existing=绑既有库 / none=暂不建。 */
  kb_mode?: KBMode;
}

// ---- 事项 ----

/** 事项级定时状态：空串=未加入定时清单（走原有单次执行路径）。 */
export type ScheduleStatus = '' | 'unconfigured' | 'enabled' | 'paused';
/** 定时频率模式：interval 固定档位 / cron 表达式 / once 指定时刻（只跑一次）。 */
export type ScheduleMode = 'interval' | 'cron' | 'once';

/** 运行记录页顶部的「被跳过」提示条（24h 窗口，只记最近一次）。 */
export interface SopScheduleSkip {
  item_id: string;
  no: string;
  title: string;
  at: string;
  reason: string;
  reason_label: string;
  next_run_at: string | null;
}

/** 定时暂停原因：manual=手动暂停、fails=连败止损、reopen=样板重开、dispatch=派发失败、once=一次性已完成。 */
export type SchedulePauseReason = '' | 'manual' | 'fails' | 'reopen' | 'dispatch' | 'once';

/** 模板方式：custom=指定模板；default=跟随项目默认；none=不挂模板（手动事项）。 */
export type TemplateMode = 'custom' | 'default' | 'none';

export interface SopItem {
  id: string;
  project_id: string;
  no: string;
  title: string;
  description: string;
  kind: string;
  priority: string;
  status: ItemStatus;
  source: string;
  proposer: string;
  owner: string;
  tags: string[];
  template_id: string;
  /** 模板方式三态（后端存量已回填；缺省按 template_id 是否为空兼容）。 */
  template_mode: TemplateMode;
  kb_id: string;
  knowledge_id: string;
  outcome: Record<string, unknown>;
  domain_data: Record<string, unknown>;
  last_run_id: string;
  is_big: boolean;
  parent_id: string;
  split_source: string;
  /** 独立事项：运行时只注入项目概况、置顶决策/风险与自身内容，不带兄弟事项。 */
  context_isolated: boolean;
  /** 定时属性组：schedule_status 为空串表示未加入定时清单。 */
  schedule_status: ScheduleStatus;
  schedule_mode: ScheduleMode | '';
  schedule_interval_key: string;
  schedule_cron: string;
  schedule_timezone: string;
  schedule_once_at: string | null;
  schedule_last_run_at: string | null;
  schedule_next_run_at: string | null;
  schedule_consecutive_fails: number;
  /** 加入定时清单之后成功跑完的轮次（含手动立即运行），起点 schedule_added_at。 */
  schedule_success_count: number;
  schedule_owner: string;
  schedule_added_at: string | null;
  schedule_skip_at: string | null;
  /** 本轮为什么没跑（只记最近一次），与「暂停原因」分工不同。 */
  schedule_skip_reason: '' | 'overlap';
  /** 以后为什么不再自动跑（等人干预）：空串表示不在暂停态。 */
  schedule_pause_reason: SchedulePauseReason;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface SopItemWithDerived extends SopItem {
  current_node: string;
  progress_done: number;
  progress_total: number;
  exec_state: ExecState;
  /** 最近一轮「人工主线」运行状态（事项执行情况用它；无运行留空）。 */
  last_run_status: RunStatus | '';
  /** 最近一轮「定时轮次」运行状态（定时页「最近一轮」列用它；无定时运行留空）。 */
  scheduled_last_run_status: RunStatus | '';
  /** 人工主线轮次累计产出的文件数（不含定时轮次）。 */
  artifact_count: number;
  /** 定时轮次累计产出的文件数（不含人工主线轮次）。 */
  scheduled_artifact_count: number;
  /** 大项（is_big）才有：子项总数 / 已完成数 / 子项汇总执行情况。 */
  child_total?: number;
  child_done?: number;
  child_exec?: ExecState;
}

// ---- 项目黑板与简报 ----

export type SopNoteKind = 'decision' | 'run_summary' | 'risk' | 'release' | 'note';
export type SopNoteSource = 'human' | 'engine' | 'ai';

export interface SopProjectNote {
  id: string;
  project_id: string;
  kind: SopNoteKind;
  title: string;
  body: string;
  item_id: string;
  run_id: string;
  source: SopNoteSource;
  pinned: boolean;
  seq: number;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface SopNoteInput {
  kind?: SopNoteKind;
  title?: string;
  body?: string;
  item_id?: string;
  run_id?: string;
  pinned?: boolean;
}

export interface SopBriefStatus {
  markdown: string;
  rendered_seq: number;
  notes_max_seq: number;
  kb_bound: boolean;
  brief_knowledge_id: string;
  last_rendered_at: string;
}

export interface SopProjectStats {
  total: number;
  none: number;
  running: number;
  intervene: number;
  pr: number;
  closed: number;
}

// ---- 大需求拆分 ----

export interface SopChildItemSpec {
  title: string;
  description?: string;
  kind?: string;
  template_id?: string;
}

export interface SopSplitInput {
  children: SopChildItemSpec[];
  /** 来源：manual（默认，手工加行）/ ai（AI 拆解）。 */
  source?: 'manual' | 'ai';
}

export interface SopSplitResult {
  created: SopItem[];
}

export interface SopItemAttachment {
  id: string;
  item_id: string;
  name: string;
  media_type: string;
  size: number;
  text_content: string;
  created_at: string;
}

export interface SopItemClarification {
  id: string;
  item_id: string;
  question: string;
  answer: string;
  status: 'open' | 'answered';
  source: string;
  created_at: string;
  answered_at: string | null;
}

export interface SopItemActivity {
  id: string;
  item_id: string;
  kind: 'business' | 'audit';
  actor: string;
  action: string;
  detail: string;
  created_at: string;
}

export interface SopItemFilter {
  keyword?: string;
  status?: string;
  owner?: string;
  source?: string;
  kind?: string;
  exec_state?: string;
  template_mode?: TemplateMode | '';
  parent_id?: string;
  /** true=只看已加入定时清单的事项，false=只看未加入，不传=全部。 */
  scheduled?: boolean;
  page?: number;
  page_size?: number;
}

export interface SopItemInput {
  title?: string;
  description?: string;
  kind?: string;
  priority?: string;
  source?: string;
  proposer?: string;
  owner?: string;
  tags?: string[];
  template_id?: string;
  template_mode?: TemplateMode;
  kb_id?: string;
  outcome?: Record<string, unknown>;
  domain_data?: Record<string, unknown>;
  is_big?: boolean;
  parent_id?: string;
  /** 独立事项开关（不传=不改）。 */
  context_isolated?: boolean;
}

export interface SopBulkResult {
  updated: string[];
  skipped: string[];
}

// ---- 模板与定义 ----

export interface SopPosition {
  x: number;
  y: number;
}

export interface SopNodeExecutor {
  kind: ExecutorKind | string;
  agent_id?: string;
  cli_kind?: string;
  model?: string;
  credential_id?: string;
  role_id?: string | null;
  kb_scope?: string;
  kb_ids?: string[];
}

export interface SopArtifactCheck {
  type: ArtifactCheckType | string;
  keyword?: string;
  command?: string;
}

export interface SopArtifactOutput {
  name: string;
  /** 派生字段：由名称 + 格式推导，界面只读展示，不提供编辑。 */
  path: string;
  media_type: string;
  required: boolean;
  check: SopArtifactCheck;
  /** 是否参与 AI 内容校验；缺省=文本类且有路径即参与。 */
  judge?: boolean;
}

/** 模板自定义输入参数（input_params；旧 input_schema 继续兼容）。 */
export interface SopInputParam {
  key: string;
  label?: string;
  type?: 'text' | 'textarea' | 'number' | 'boolean' | 'date' | string;
  required?: boolean;
  default?: string;
  options?: string[];
  description?: string;
}

/** action 节点动作配置（http_request / notify / kb_ingest）。 */
export interface SopNodeAction {
  type: 'http_request' | 'notify' | 'kb_ingest' | string;
  credential_id?: string;
  http?: {
    method?: string;
    url: string;
    headers?: Record<string, string>;
    body?: string;
    success_status?: number[];
    timeout_seconds?: number;
  };
  notify?: { user_ids?: string[]; title: string; body?: string; channel?: string };
  kb_ingest?: { kb_id: string; title?: string; content?: string; file?: string };
  /** 条件路由：动作成功/失败时上报的 route 标签（空=不分支）。 */
  route_on_success?: string;
  route_on_failure?: string;
}

/** 节点运行的结构化证据（action 节点：请求摘要/状态/响应摘录/外部单号）。 */
export interface SopNodeEvidence {
  type: string;
  summary?: string;
  status?: string;
  reason?: string;
  response_excerpt?: string;
  external_id?: string;
  route?: string;
  at?: string;
}

export interface SopNode {
  id: string;
  name: string;
  type: NodeType | string;
  executor: SopNodeExecutor;
  task_prompt: string;
  task_refs: string[];
  extra_rules: string;
  skills: string[] | null;
  mcp: string[] | null;
  /** 仅 action 节点：确定性外部动作配置。 */
  action?: SopNodeAction;
  /** 联网搜索开关（仅 agent 平台智能体）：允许本步骤调用 web_search / web_fetch。 */
  web_search_enabled?: boolean;
  artifact_outputs: SopArtifactOutput[];
  gate_commands: string[];
  gate_extra: string;
  /** 验收标准（仅 agent）：逐条交给模型判定，空数组=只校验文件存在。 */
  acceptance_criteria?: string[];
  on_failure: OnFailure | string;
  reject_to: string;
  /** 汇合策略：空/all_success（默认）或 none_failed_min_one_success。 */
  join_policy?: string;
  max_attempts: number;
  max_reworks: number;
  loop_max_iterations: number;
  carry_over: boolean;
  serial_group: string;
  timeout_minutes: number;
  position: SopPosition;
  script?: string;
  credential_env?: Record<string, string>;
  approver_hint?: string;
  notification?: string;
  approval_timeout_hours?: number;
  approval_timeout_action?: string;
  /** 仅 approval：指定审批人（租户成员 user id）；为空=不限制处理人。 */
  approver_user_ids?: string[];
  /** 仅 approval：超时升级通知对象（租户成员 user id）。 */
  escalate_to?: string[];
  auto_ingest?: boolean;
  child_template_id?: string;
  /** 预览构建节点的入口页（工作区相对路径，如 out/index.html）。 */
  preview_entry?: string;
}

export interface SopEdge {
  id: string;
  source: string;
  target: string;
  when: string;
}

export interface SopDefinition {
  nodes: SopNode[];
  edges: SopEdge[];
  input_schema: string[];
  /** 模板声明的运行输入参数（触发任务按它渲染参数表单）。 */
  input_params?: SopInputParam[];
  on_success_item_status: string;
}

/** 编排/画布操作（后端 NodeOp 的客户端形状；边同时接受 source/target 与 from/to）。 */
export interface SopNodeOp {
  op: 'set' | 'add_node' | 'remove_node' | 'add_edge' | 'remove_edge' | string;
  node_id?: string;
  node?: Partial<SopNode> & { id: string };
  fields?: Record<string, unknown>;
  edge?: { source?: string; target?: string; from?: string; to?: string; id?: string; when?: string };
}

export interface SopTemplate {
  id: string;
  tenant_id: number;
  project_id: string;
  name: string;
  description: string;
  status: TemplateStatus | string;
  version: number;
  published_revision_id: string;
  definition: SopDefinition;
  is_builtin: boolean;
  metric_category: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface SopTemplateRevision {
  id: string;
  tenant_id: number;
  template_id: string;
  revision: number;
  definition: SopDefinition;
  published_by: string;
  created_at: string;
}

export interface SopTemplateInput {
  project_id?: string;
  name?: string;
  description?: string;
  metric_category?: string;
  definition?: SopDefinition;
}

// ---- 运行 ----

export interface SopUsage {
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
}

export interface SopHumanContextEntry {
  at: string;
  source: string;
  node_id: string;
  text: string;
}

export interface SopRun {
  id: string;
  tenant_id: number;
  template_id: string;
  revision_id: string;
  workflow_snapshot: SopDefinition;
  project_id: string;
  item_id: string;
  parent_run_id: string;
  trigger_kind: string;
  trigger_ref_id: string;
  status: RunStatus;
  input: Record<string, unknown>;
  human_context: SopHumanContextEntry[];
  project_context: string;
  workspace_dir: string;
  lease_until: string | null;
  heartbeat_at: string | null;
  cancel_requested: boolean;
  pause_requested: boolean;
  usage: SopUsage;
  execution_duration_ms: number;
  error: string;
  started_at: string | null;
  finished_at: string | null;
  created_by?: string;
  created_at: string;
  updated_at: string;
}

export interface SopNodeRun {
  id: string;
  run_id: string;
  node_id: string;
  status: NodeStatus;
  attempt: number;
  rework_count: number;
  output: string;
  error: string;
  feedback: string;
  gate_result: string;
  gate_reason: string;
  session_id: string;
  resume_session_id: string;
  child_run_id: string;
  /** 条件路由标签（节点成功时上报，出边 when=route:<标签> 据此选择分支）。 */
  route?: string;
  evidence?: SopNodeEvidence;
  usage: SopUsage;
  started_at: string | null;
  finished_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface SopArtifact {
  id: string;
  run_id: string;
  node_id: string;
  attempt: number;
  name: string;
  path: string;
  media_type: string;
  size: number;
  sha256: string;
  kb_id: string;
  knowledge_id: string;
  ingested_at: string | null;
  created_at: string;
}

export interface SopRunDetail {
  run: SopRun;
  node_runs: SopNodeRun[];
  artifacts: SopArtifact[];
  project_context: string;
}

export interface SopRunStats {
  success_rate: number;
  finished_count: number;
  total_count: number;
  total_tokens: number;
  status_counts: Record<string, number>;
}

export interface SopRunFilter {
  project_id?: string;
  item_id?: string;
  status?: string;
  /** 模糊搜索（后端参数名是 keyword）：匹配运行 ID 与事项标题。 */
  keyword?: string;
  /** 触发来源：manual / schedule（项目批量触发）/ item_schedule（定时事项）/ api / child_run。 */
  trigger_kind?: string;
  /** 时间范围（按 started_at 闭区间）；后端同时接受日期与 RFC3339。 */
  started_from?: string;
  started_to?: string;
  /** 前端侧过滤字段：后端 ListRuns 暂不按模板筛选。 */
  template_id?: string;
  page?: number;
  page_size?: number;
}

/** 分页运行列表：total 是当前筛选条件下的总条数（分页器用）。 */
export interface SopRunPage {
  data: SopRun[];
  total: number;
  page: number;
  page_size: number;
}

export interface SopCreateRunInput {
  template_id: string;
  item_id?: string;
  input?: Record<string, unknown>;
  trigger_kind?: string;
  trigger_ref_id?: string;
  /** 定时页「立即运行」用：豁免终态事项不可触发的校验（仍记 trigger_kind=manual）。 */
  from_schedule?: boolean;
}

// ---- 审批中心 ----

export interface ApprovalEntry {
  kind: 'sop' | 'agent_prompt' | 'automation';
  ref_id: string;
  run_id?: string;
  node_id?: string;
  session_id?: string;
  prompt_id?: string;
  title: string;
  project_id?: string;
  project_name?: string;
  item_id?: string;
  item_title?: string;
  reason: string;
  /** 触发来源（仅 SOP 行有值）：item_schedule 时前端打「定时」徽标。 */
  trigger_kind?: string;
  /** 当前等待的节点名（SOP 行）；其他来源为空。 */
  current_node?: string;
  waiting_since: string;
  actions: string[];
  /** 以下仅 agent_prompt 行有值：智能体追问的完整提问与可答形式。 */
  prompt_kind?: 'ask_user' | 'tool_approval' | 'mcp_oauth' | string;
  question?: string;
  options?: string[];
  multi_select?: boolean;
  allow_free_text?: boolean;
  fields?: AskUserField[];
  /** 追问所在会话的标题（读不到为空）。 */
  session_title?: string;
  /** 以下为执行/产出/进度汇总字段，非 SOP 行为零值。 */
  progress_done: number;
  progress_total: number;
  artifact_count: number;
  pending_ingest: number;
  missing_artifact: number;
  run_started_at?: string | null;
  run_duration_minutes: number;
}

/** 审批中心顶部三维汇总（执行 / 产出 / 进度），与列表同源聚合。 */
/** 审批中心「历史」里的一条已处理记录（对应后端 approval_history.go）。 */
export interface ApprovalHistoryEntry {
  id: string;
  kind: 'sop' | 'agent_prompt' | 'automation';
  ref_id: string;
  title: string;
  question?: string;
  answer?: string;
  /** approved | rejected | reworked | terminated | answered | failed | canceled | expired | superseded | executing */
  outcome: string;
  close_reason?: string;
  session_id?: string;
  session_title?: string;
  project_name?: string;
  item_title?: string;
  actor?: string;
  waiting_since: string;
  resolved_at?: string | null;
}

export interface ApprovalSummary {
  pending_total: number;
  kind_counts: Record<string, number>;
  oldest_waiting_since?: string | null;
  run_count: number;
  item_count: number;
  project_count: number;
  artifact_total: number;
  pending_ingest: number;
  missing_artifact: number;
  progress_done: number;
  progress_total: number;
  progress_percent: number;
  avg_run_minutes: number;
  waiting_node_count: number;
}

// ---- 触发配置 ----

export type TriggerMode = 'interval' | 'cron';

export interface SopTriggerConfig {
  id?: string;
  project_id: string;
  mode: TriggerMode | string;
  interval_key: string;
  cron: string;
  timezone: string;
  default_template_id: string;
  prefer_item_template: boolean;
  sources: string;
  statuses: string[];
  per_run_limit: number;
  enabled: boolean;
  last_run_at?: string | null;
  next_run_at?: string | null;
  created_at?: string;
  updated_at?: string;
}

export interface SopTriggerLog {
  id: string;
  config_id: string;
  kind: 'auto' | 'manual' | string;
  scanned: number;
  fired: number;
  skipped: number;
  note: string;
  created_at: string;
}

// ---- CLI 凭据与安装状态 ----

export interface CLICredentialMasked {
  cli_kind: CliKind | string;
  name: string;
  base_url?: string;
  default_model?: string;
  api_key_tail: string;
  updated_at?: string;
}

export interface CLICredentialInput {
  name?: string;
  api_key?: string;
  base_url?: string;
  model?: string;
}

export interface CLIStatus {
  kind: CliKind | string;
  binary: string;
  installed: boolean;
  version?: string;
  guidance?: string;
  /** 该 CLI 有内置安装源，展示「一键安装」按钮 */
  installable?: boolean;
}

// ---- AI 助手 ----

/** 事项相关会话（分析会话 / 运行节点会话），点开仍走现有对话页。 */
export type SopSessionKind = 'analysis' | 'node';

export interface SopItemSession {
  id: string;
  title: string;
  kind: SopSessionKind;
  run_id: string;
  node_id: string;
  node_name: string;
  created_at: string;
  updated_at: string;
}

/** 一次事项分析的结果：结论正文（内联展示）+ 会话 id（要追问时去对话页）。 */
export interface SopItemAnalysis {
  session_id: string;
  content: string;
}

export interface SopSubItem {
  title: string;
  description: string;
  priority?: string;
  executor?: string;
}

/** 澄清阶段的一条追问：模型给出问题并附推测答案，用户可整段采纳。 */
export interface SopBreakdownQuestion {
  question: string;
  guess?: string;
}

/**
 * 拆解卡：两个阶段共用一张卡。
 * phase=clarify 只给 Questions；phase=breakdown 给目标 + 建议子事项 + 验收口径，
 * 并用 recommend_split / split_reason 表态「建议拆 / 建议不拆」。
 */
export interface SopBreakdownCard {
  phase: 'clarify' | 'breakdown';
  questions?: SopBreakdownQuestion[];
  goal: string;
  sub_items: SopSubItem[];
  acceptance: string;
  recommend_split?: boolean;
  split_reason?: string;
  /** 本轮助手会话：下一轮追问带回去，模型才知道此前问过什么。 */
  session_id?: string;
  /** 模板匹配结论（仅 breakdown 阶段返回；失败时可能缺失并带 template_match_error）。 */
  template_match?: SopTemplateMatch;
  template_match_error?: string;
}

// ---- 模板匹配（三态：matched / no_template / out_of_boundary）----

export type TemplateMatchStatus = 'matched' | 'no_template' | 'out_of_boundary';

export interface SopTemplateMissingInput {
  key: string;
  label: string;
}

export interface SopTemplateMatchCandidate {
  template_id: string;
  name: string;
  reason: string;
  missing_inputs: SopTemplateMissingInput[];
}

export interface SopTemplateMatchClosest {
  template_id: string;
  name: string;
  diffs: string[];
}

export interface SopOutOfBoundaryReason {
  code: string;
  label: string;
  detail: string;
}

export interface SopTemplateOutOfBoundary {
  reasons: SopOutOfBoundaryReason[];
  suggestions: string[];
}

export interface SopTemplateMatch {
  basis: 'breakdown' | 'draft';
  status: TemplateMatchStatus;
  reason: string;
  library_empty: boolean;
  primary: SopTemplateMatchCandidate | null;
  alternatives: SopTemplateMatchCandidate[];
  closest: SopTemplateMatchClosest | null;
  out_of_boundary: SopTemplateOutOfBoundary | null;
  suggested_shape?: string;
  template_count: number;
}

/** 独立模板匹配请求：未梳理（draft）或基于已有梳理结果（breakdown）。 */
export interface SopMatchTemplateInput {
  project_id: string;
  title: string;
  description?: string;
  kind?: string;
  attachments?: string[];
  goal?: string;
  acceptance?: string;
  sub_items?: Pick<SopSubItem, 'title' | 'description'>[];
  basis?: 'breakdown' | 'draft';
  agent_id?: string;
}

export interface SopBreakdownInput {
  project_id: string;
  title: string;
  description?: string;
  /** 追问或「直接给结果」提示；空=首次梳理。 */
  instruction?: string;
  /** 拆解使用的智能体；不传=跟随空间默认对话模型。 */
  agent_id?: string;
  /** 上一轮梳理会话：带上它模型就能接着聊，不重复提问。 */
  session_id?: string;
}

export interface SopFlowDraft {
  definition: SopDefinition;
  warnings: string[];
  status: string;
  /** AI 识别出的能力缺口（需求没有合适的已安装技能/MCP）。 */
  capability_gaps?: SopCapabilityGap[];
}

/** 一条能力缺口：某步骤需要的能力当前清单里没有合适项。 */
export interface SopCapabilityGap {
  node_id: string;
  need: string;
  reason: string;
  suggestion?: string;
}

export interface SopInventoryItem {
  id: string;
  name: string;
}

export interface SopInventory {
  agents?: SopInventoryItem[];
  clis?: string[];
  models?: SopInventoryItem[];
  skills?: string[];
  mcps?: string[];
}

export interface SopOrchestrateInput {
  template_id?: string;
  mode: 'flow' | 'node';
  instruction: string;
  /** 生成前评审建立的会话：让生成能看到此前与用户确认的要点。 */
  session_id?: string;
  node_id?: string;
  definition?: SopDefinition;
  inventory?: SopInventory;
}

/** 一条拟生成的步骤概览（生成前评审返回）。 */
export interface SopFlowReviewStep {
  name: string;
  type: string;
  deliverable?: string;
}

/** 一条需要用户确认的问题（附建议答案）。 */
export interface SopFlowReviewQuestion {
  question: string;
  guess?: string;
}

/** 一条已识别的流程问题：block 阻断生成，warn 只提醒。 */
export interface SopFlowReviewIssue {
  level: 'block' | 'warn' | string;
  title: string;
  detail?: string;
  suggestion?: string;
}

/** 生成前评审结果：ready 为 true 且用户确认后才允许生成流程草稿。 */
export interface SopFlowReview {
  ready: boolean;
  summary: string;
  steps?: SopFlowReviewStep[];
  questions?: SopFlowReviewQuestion[];
  issues?: SopFlowReviewIssue[];
  session_id?: string;
}

export interface SopFlowReviewInput {
  instruction: string;
  session_id?: string;
  inventory?: SopInventory;
}

export interface SopApplyOpsResult {
  definition: SopDefinition;
  applied: string[];
  skipped: { op: string; reason: string }[];
  /** 服务端对 AI 产物的修正说明（如剥离不存在的技能/MCP）。 */
  warnings?: string[];
  /** AI 识别出的能力缺口（需求没有合适的已安装技能/MCP）。 */
  capability_gaps?: SopCapabilityGap[];
}

export interface SopOpSkip {
  op: string;
  reason: string;
}

/**
 * 编排操作（T25 NodeOp 的客户端视图，命名沿用计划锁定的 OrchestrateOp）。
 * 后端 NodeOp 的增删边用 from_id/to_id；这里统一收敛成 edge 对象，避免两套形状。
 */
export type OrchestrateOp = SopNodeOp & { reason?: string };

/** AI 差异卡（T47 formatDiffCards 产出，命名沿用计划锁定的 DiffCard）。 */
export interface DiffCard {
  nodeId: string;
  nodeName: string;
  field: string;
  from: string;
  to: string;
  reason: string;
  /** 原始字段名（field 是中文标签；应用单条时需要它定位 op）。 */
  fieldKey?: string;
}

// ---- 项目 ----

export async function listProjects(): Promise<SopProject[]> {
  return get<{ data: SopProject[] }>(`${SOP_BASE}/projects`).then((r) => r.data);
}

export async function createProject(input: SopProjectInput): Promise<SopProject> {
  return post<{ data: SopProject }>(`${SOP_BASE}/projects`, input).then((r) => r.data);
}

export async function getProject(id: string): Promise<SopProject> {
  return get<{ data: SopProject }>(`${SOP_BASE}/projects/${id}`).then((r) => r.data);
}

export async function updateProject(id: string, input: SopProjectInput): Promise<SopProject> {
  return put<{ data: SopProject }>(`${SOP_BASE}/projects/${id}`, input).then((r) => r.data);
}

export async function deleteProject(id: string): Promise<void> {
  await del(`${SOP_BASE}/projects/${id}`);
}

/** 解绑项目知识库：自建库由后端连带删除，改绑库只解绑。 */
export async function unbindProjectKB(id: string): Promise<SopProject> {
  return del<{ data: SopProject }>(`${SOP_BASE}/projects/${id}/kb`).then((r) => r.data);
}

export async function addRepo(projectId: string, repo: Partial<SopRepo>): Promise<SopRepo> {
  return post<{ data: SopRepo }>(`${SOP_BASE}/projects/${projectId}/repos`, repo).then((r) => r.data);
}

export async function removeRepo(projectId: string, nameOrId: string): Promise<void> {
  await del(`${SOP_BASE}/projects/${projectId}/repos/${encodeURIComponent(nameOrId)}`);
}

export async function setDefaultRepo(projectId: string, nameOrId: string): Promise<void> {
  await put(`${SOP_BASE}/projects/${projectId}/repos/default`, { id: nameOrId });
}

// ---- 事项 ----

export async function listItems(projectId: string, params: SopItemFilter = {}): Promise<SopItemWithDerived[]> {
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue;
    qs.set(key, String(value));
  }
  const suffix = qs.toString() ? `?${qs}` : '';
  return get<{ data: SopItemWithDerived[] }>(`${SOP_BASE}/projects/${projectId}/items${suffix}`).then((r) => r.data);
}

export async function createItem(projectId: string, input: SopItemInput): Promise<SopItem> {
  return post<{ data: SopItem }>(`${SOP_BASE}/projects/${projectId}/items`, input).then((r) => r.data);
}

export async function getItem(id: string): Promise<SopItem> {
  return get<{ data: SopItem }>(`${SOP_BASE}/items/${id}`).then((r) => r.data);
}

export async function updateItem(id: string, input: SopItemInput): Promise<SopItem> {
  return put<{ data: SopItem }>(`${SOP_BASE}/items/${id}`, input).then((r) => r.data);
}

export async function deleteItem(id: string): Promise<void> {
  await del(`${SOP_BASE}/items/${id}`);
}

export async function setItemStatus(id: string, status: ItemStatus | string): Promise<SopItem> {
  return patch<{ data: SopItem }>(`${SOP_BASE}/items/${id}/status`, { status }).then((r) => r.data);
}

/** 关闭事项：后端按状态机最短路径推进到 closed（非终态也可一步到位）。 */
export async function closeItem(id: string): Promise<SopItem> {
  return post<{ data: SopItem }>(`${SOP_BASE}/items/${id}/close`).then((r) => r.data);
}

/** 批量迁移状态（后端唯一批量入口；用于批量关闭与批量推进）。 */
export async function bulkUpdateItemStatus(ids: string[], status: ItemStatus | string): Promise<SopBulkResult> {
  return post<{ data: SopBulkResult }>(`${SOP_BASE}/items/bulk-status`, { ids, status }).then((r) => r.data);
}

/** 批量关闭：后端没有独立端点，等价于批量迁移到 closed（运行中的事项由后端跳过）。 */
export async function bulkClose(ids: string[]): Promise<SopBulkResult> {
  return bulkUpdateItemStatus(ids, 'closed');
}

/** 批量触发结果：建了运行的 / 跳过的（运行中、无模板）/ 建运行失败的。 */
export interface SopBulkLaunchResult {
  started: string[];
  skipped: string[];
  failed: string[];
}

/**
 * 批量触发：一次请求展开父项、跳过运行中，避免前端逐条 createRun 串行打满。
 * 父项会被后端展开成子项；返回的 id 都是事项 id。
 */
export async function bulkLaunchItems(ids: string[]): Promise<SopBulkLaunchResult> {
  return post<{ data: SopBulkLaunchResult }>(`${SOP_BASE}/items/bulk-launch`, { ids }).then((r) => r.data);
}

export async function addAttachment(itemId: string, file: File): Promise<SopItemAttachment> {
  const form = new FormData();
  form.append('file', file);
  return postUpload(`${SOP_BASE}/items/${itemId}/attachments`, form).then((r) => r.data);
}

export async function listAttachments(itemId: string): Promise<SopItemAttachment[]> {
  return get<{ data: SopItemAttachment[] }>(`${SOP_BASE}/items/${itemId}/attachments`).then((r) => r.data);
}

/** 回填产物结论：后端没有独立 outcome 端点，走事项更新（outcome 是其中一列）。 */
export async function setOutcome(id: string, outcome: Record<string, unknown>): Promise<SopItem> {
  return updateItem(id, { outcome });
}

export async function listClarifications(itemId: string): Promise<SopItemClarification[]> {
  return get<{ data: SopItemClarification[] }>(`${SOP_BASE}/items/${itemId}/clarifications`).then((r) => r.data);
}

export async function addClarification(itemId: string, question: string, source = 'human'): Promise<SopItemClarification> {
  return post<{ data: SopItemClarification }>(`${SOP_BASE}/items/${itemId}/clarifications`, { question, source }).then((r) => r.data);
}

export async function answerClarification(itemId: string, clarificationId: string, answer: string): Promise<void> {
  await patch(`${SOP_BASE}/items/${itemId}/clarifications/${clarificationId}/answer`, { answer });
}

export async function listActivities(itemId: string, kind?: 'business' | 'audit'): Promise<SopItemActivity[]> {
  const suffix = kind ? `?kind=${kind}` : '';
  return get<{ data: SopItemActivity[] }>(`${SOP_BASE}/items/${itemId}/activities${suffix}`).then((r) => r.data);
}

/** 事项相关会话清单（AI 分析会话 + 运行节点会话）。 */
export async function listItemSessions(itemId: string): Promise<SopItemSession[]> {
  return get<{ data: SopItemSession[] }>(`${SOP_BASE}/items/${itemId}/sessions`).then((r) => r.data);
}

// ---- 模板 ----

// ---- 黑板与简报 ----

export async function getBrief(projectId: string): Promise<SopBriefStatus> {
  return get<{ data: SopBriefStatus }>(`${SOP_BASE}/projects/${projectId}/brief`).then((r) => r.data);
}

export async function renderBrief(projectId: string): Promise<SopBriefStatus> {
  return post<{ data: SopBriefStatus }>(`${SOP_BASE}/projects/${projectId}/brief/render`, {}).then((r) => r.data);
}

export async function listNotes(
  projectId: string,
  params: { kind?: string; pinned?: boolean; limit?: number } = {},
): Promise<SopProjectNote[]> {
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === '') continue;
    qs.set(key, String(value));
  }
  const suffix = qs.toString() ? `?${qs}` : '';
  return get<{ data: SopProjectNote[] }>(`${SOP_BASE}/projects/${projectId}/notes${suffix}`).then((r) => r.data);
}

export async function createNote(projectId: string, input: SopNoteInput): Promise<SopProjectNote> {
  return post<{ data: SopProjectNote }>(`${SOP_BASE}/projects/${projectId}/notes`, input).then((r) => r.data);
}

export async function updateNote(id: string, input: SopNoteInput): Promise<SopProjectNote> {
  return patch<{ data: SopProjectNote }>(`${SOP_BASE}/notes/${id}`, input).then((r) => r.data);
}

export async function deleteNote(id: string): Promise<void> {
  await del(`${SOP_BASE}/notes/${id}`);
}

/** 生成决策草稿（不落库；人确认后走 createNote）。 */
export async function decisionDraft(projectId: string): Promise<string> {
  return post<{ data: { draft: string } }>(`${SOP_BASE}/projects/${projectId}/notes/decision-draft`, {})
    .then((r) => r.data.draft);
}

/** 改绑项目知识库（旧自建库只改名「（已迁移）」，不删）。 */
export async function replaceProjectKB(projectId: string, kbId: string): Promise<SopProject> {
  return post<{ data: SopProject }>(`${SOP_BASE}/projects/${projectId}/kb`, { kb_id: kbId }).then((r) => r.data);
}

export async function projectStats(projectId: string): Promise<SopProjectStats> {
  return get<{ data: SopProjectStats }>(`${SOP_BASE}/projects/${projectId}/stats`).then((r) => r.data);
}

// ---- 拆分 ----

export async function splitItem(itemId: string, input: SopSplitInput): Promise<SopSplitResult> {
  return post<{ data: SopSplitResult }>(`${SOP_BASE}/items/${itemId}/split`, input).then((r) => r.data);
}

export async function listChildren(itemId: string): Promise<SopItemWithDerived[]> {
  return get<{ data: SopItemWithDerived[] }>(`${SOP_BASE}/items/${itemId}/children`).then((r) => r.data);
}

export async function detachChild(itemId: string, childId: string): Promise<void> {
  await post(`${SOP_BASE}/items/${itemId}/children/${childId}/detach`, {});
}

/** 整条重触发：用事项绑定的模板新建运行（大项会被后端 400）。 */
export async function relaunch(itemId: string): Promise<SopRun> {
  return post<{ data: SopRun }>(`${SOP_BASE}/items/${itemId}/relaunch`, {}).then((r) => r.data);
}

export async function listTemplates(projectId?: string): Promise<SopTemplate[]> {
  const suffix = projectId ? `?project_id=${encodeURIComponent(projectId)}` : '';
  return get<{ data: SopTemplate[] }>(`${SOP_BASE}/templates${suffix}`).then((r) => r.data);
}

export async function createTemplate(input: SopTemplateInput): Promise<SopTemplate> {
  return post<{ data: SopTemplate }>(`${SOP_BASE}/templates`, input).then((r) => r.data);
}

export async function getTemplate(id: string): Promise<SopTemplate> {
  return get<{ data: SopTemplate }>(`${SOP_BASE}/templates/${id}`).then((r) => r.data);
}

export async function updateTemplate(id: string, input: SopTemplateInput): Promise<SopTemplate> {
  return put<{ data: SopTemplate }>(`${SOP_BASE}/templates/${id}`, input).then((r) => r.data);
}

export async function deleteTemplate(id: string): Promise<void> {
  await del(`${SOP_BASE}/templates/${id}`);
}

/**
 * 发布前校验：可携带未保存的定义（设计器草稿），返回逐条白话错误清单。
 * 空数组表示校验通过。
 */
export async function validateTemplate(
  id: string,
  definition?: SopDefinition,
): Promise<string[]> {
  const body = definition ? { definition } : {};
  const data = await post<{ data: { valid: boolean; errors: string[] } }>(
    `${SOP_BASE}/templates/${id}/validate`,
    body,
  ).then((r) => r.data);
  return data?.errors || [];
}

/**
 * 发布模板；projectId 传入时同时切换发布范围：
 * 空串=全局模板，非空=指定项目模板，不传保持当前归属。
 */
export async function publishTemplate(id: string, projectId?: string): Promise<SopTemplateRevision> {
  const body = projectId === undefined ? {} : { project_id: projectId };
  return post<{ data: SopTemplateRevision }>(`${SOP_BASE}/templates/${id}/publish`, body).then((r) => r.data);
}

/** 复制模板为独立草稿；传 projectId 时副本归该项目（与新建模板口径一致）。 */
export async function copyTemplate(id: string, name: string, projectId?: string): Promise<SopTemplate> {
  return post<{ data: SopTemplate }>(`${SOP_BASE}/templates/${id}/copy`, {
    name,
    project_id: projectId || undefined,
  }).then((r) => r.data);
}

export async function listRevisions(templateId: string): Promise<SopTemplateRevision[]> {
  return get<{ data: SopTemplateRevision[] }>(`${SOP_BASE}/templates/${templateId}/revisions`).then((r) => r.data);
}

export async function getRevision(revisionId: string): Promise<SopTemplateRevision> {
  return get<{ data: SopTemplateRevision }>(`${SOP_BASE}/revisions/${revisionId}`).then((r) => r.data);
}

// ---- 运行 ----

export async function listRuns(params: SopRunFilter = {}): Promise<SopRun[]> {
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue;
    qs.set(key, String(value));
  }
  const suffix = qs.toString() ? `?${qs}` : '';
  return get<{ data: SopRun[] }>(`${SOP_BASE}/runs${suffix}`).then((r) => r.data);
}

/**
 * 分页拉运行列表：附带 total 供分页器使用。
 *
 * 与 listRuns 打同一个接口，区别只是保留响应里的 total/page/page_size 包络字段，
 * 供运行记录页做「共 N 条 · 每页 50」。事项看板取最近一次运行仍走 listRuns。
 */
export async function listRunsPaged(params: SopRunFilter = {}): Promise<SopRunPage> {
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue;
    qs.set(key, String(value));
  }
  const suffix = qs.toString() ? `?${qs}` : '';
  const res = await get<Partial<SopRunPage> & { data: SopRun[] }>(`${SOP_BASE}/runs${suffix}`);
  return {
    data: res.data || [],
    total: res.total ?? (res.data || []).length,
    page: res.page || params.page || 1,
    page_size: res.page_size || params.page_size || 0,
  };
}

export async function runStats(projectId?: string): Promise<SopRunStats> {
  const suffix = projectId ? `?project_id=${encodeURIComponent(projectId)}` : '';
  return get<{ data: SopRunStats }>(`${SOP_BASE}/runs/stats/summary${suffix}`).then((r) => r.data);
}

export async function getRun(id: string): Promise<SopRunDetail> {
  return get<{ data: SopRunDetail }>(`${SOP_BASE}/runs/${id}`).then((r) => r.data);
}

export async function createRun(input: SopCreateRunInput): Promise<SopRun> {
  return post<{ data: SopRun }>(`${SOP_BASE}/runs`, input).then((r) => r.data);
}

export async function retryRun(id: string): Promise<void> {
  await post(`${SOP_BASE}/runs/${id}/retry`, {});
}

export async function pauseRun(id: string): Promise<void> {
  await post(`${SOP_BASE}/runs/${id}/pause`, {});
}

export async function resumeRun(id: string): Promise<void> {
  await post(`${SOP_BASE}/runs/${id}/resume`, {});
}

export async function cancelRun(id: string): Promise<void> {
  await post(`${SOP_BASE}/runs/${id}/cancel`, {});
}

export async function addHumanContext(runId: string, text: string, nodeId = ''): Promise<void> {
  await post(`${SOP_BASE}/runs/${runId}/human-context`, { text, node_id: nodeId });
}

export async function approveNode(runId: string, nodeId: string, comment = ''): Promise<void> {
  await post(`${SOP_BASE}/runs/${runId}/nodes/${nodeId}/approve`, { comment });
}

export async function rejectNode(runId: string, nodeId: string, comment = '', rejectTo = ''): Promise<void> {
  await post(`${SOP_BASE}/runs/${runId}/nodes/${nodeId}/reject`, { comment, reject_to: rejectTo });
}

export async function reworkNode(runId: string, nodeId: string, comment = ''): Promise<void> {
  await post(`${SOP_BASE}/runs/${runId}/nodes/${nodeId}/rework`, { comment });
}

export async function terminateNode(runId: string, nodeId: string, comment = ''): Promise<void> {
  await post(`${SOP_BASE}/runs/${runId}/nodes/${nodeId}/terminate`, { comment });
}

export async function answerNode(runId: string, nodeId: string, answer: string): Promise<void> {
  await post(`${SOP_BASE}/runs/${runId}/nodes/${nodeId}/answer`, { answer });
}

export async function listArtifacts(runId: string): Promise<SopArtifact[]> {
  return get<{ data: SopArtifact[] }>(`${SOP_BASE}/runs/${runId}/artifacts`).then((r) => r.data);
}

/**
 * 产物文件地址。
 *
 * iframe/下载链接无法携带 Authorization 头，所以调用方必须用 axios 以 blob 拉取
 * （带鉴权头）再 URL.createObjectURL；本函数只负责拼出**不含 token** 的地址。
 */
export function artifactFileURL(runId: string, artifactId: string, download = false): string {
  const suffix = download ? '?download=1' : '';
  return `${SOP_BASE}/runs/${runId}/artifacts/${artifactId}/file${suffix}`;
}

export async function getNodeLogs(runId: string, nodeId: string, attempt?: number): Promise<string> {
  const suffix = attempt ? `?attempt=${attempt}` : '';
  // 日志是 text/plain：axios 原样返回字符串，不经 { success, data } 包络。
  return get<string>(`${SOP_BASE}/runs/${runId}/nodes/${nodeId}/logs${suffix}`) as unknown as Promise<string>;
}

export async function ingestArtifact(runId: string, artifactId: string, kbId = ''): Promise<SopArtifact> {
  return post<{ data: SopArtifact }>(`${SOP_BASE}/runs/${runId}/artifacts/${artifactId}/ingest`, { kb_id: kbId })
    .then((r) => r.data);
}

// ---- AI 助手 ----

export async function breakdownItems(input: SopBreakdownInput): Promise<SopBreakdownCard> {
  return post<{ data: SopBreakdownCard }>(`${SOP_BASE}/ai/breakdown`, input).then((r) => r.data);
}

/** 独立模板匹配（✦ AI 匹配 / 重新匹配）：返回三态结论，不落库。 */
export async function matchTemplate(input: SopMatchTemplateInput): Promise<SopTemplateMatch> {
  return post<{ data: SopTemplateMatch }>(`${SOP_BASE}/ai/match-template`, input).then((r) => r.data);
}

/**
 * AI 分析：跑一次分析并返回结论正文 + 会话 id。
 *
 * 与旧行为的区别：结论直接内联展示（后端同时回写事项 domain_data.ai_analysis），
 * 不再只跳对话页让用户自己找结论。分析是同步问答，超时放宽到 3 分钟。
 */
export async function analyzeItem(itemId: string): Promise<SopItemAnalysis> {
  return post<{ data: SopItemAnalysis }>(
    `${SOP_BASE}/ai/analyze-item`,
    { item_id: itemId },
    { timeout: 3 * 60 * 1000 },
  ).then((r) => r.data);
}

/**
 * AI 分析（流式）：逐块回调增量，用户可随时中止。
 *
 * 帧格式 `event: delta|done|error` + 单行 JSON data，与其他 SSE 车道一致；
 * 不用 axios（会缓冲整个响应），改用 fetch + ReadableStream 逐帧解析。
 * signal 中止时服务端 ctx 同步取消，已生成内容由后端落库并随 done 帧返回。
 */
export async function streamAnalyzeItem(
  itemId: string,
  onDelta: (text: string) => void,
  signal?: AbortSignal,
): Promise<SopItemAnalysis> {
  return streamItemAnalysis({ item_id: itemId }, onDelta, signal);
}

/**
 * 追问（流式）：带 session_id 复用首轮上下文，同样支持随时中止。
 * 与首轮分析的差异只在请求体（多 query / session_id），帧格式完全一致。
 */
export async function streamFollowUpItemAnalysis(
  itemId: string,
  sessionId: string,
  query: string,
  onDelta: (text: string) => void,
  signal?: AbortSignal,
): Promise<SopItemAnalysis> {
  return streamItemAnalysis(
    { item_id: itemId, session_id: sessionId, query },
    onDelta,
    signal,
  );
}

/** 首轮分析 / 追问共用的 SSE 请求与解析（请求体不同、帧格式相同）。 */
async function streamItemAnalysis(
  payload: { item_id: string; session_id?: string; query?: string },
  onDelta: (text: string) => void,
  signal?: AbortSignal,
): Promise<SopItemAnalysis> {
  const response = await fetch(`${getApiBaseUrl()}${SOP_BASE}/ai/analyze-item`, {
    method: 'POST',
    headers: buildAuthHeaders({
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
    }),
    body: JSON.stringify({ ...payload, stream: true }),
    signal,
  });
  if (!response.ok || !response.body) {
    throw new Error(await readSopStreamError(response));
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let text = '';
  let result: SopItemAnalysis = { session_id: '', content: '' };
  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      // SSE 帧以空行分隔；最后一段可能不完整，留在 buffer 里等下一个 chunk。
      const frames = buffer.split('\n\n');
      buffer = frames.pop() ?? '';
      for (const frame of frames) {
        const parsed = parseSopFrame(frame);
        if (!parsed) continue;
        if (parsed.event === 'delta') {
          const chunk = String(parsed.data.text ?? '');
          if (chunk) {
            text += chunk;
            onDelta(chunk);
          }
        } else if (parsed.event === 'done') {
          result = {
            session_id: String(parsed.data.session_id ?? ''),
            content: String(parsed.data.content ?? text),
          };
        } else if (parsed.event === 'error') {
          throw new Error(String(parsed.data.message ?? '分析失败，请稍后重试'));
        }
      }
    }
  } finally {
    reader.releaseLock();
  }
  return { ...result, content: result.content || text };
}

/** 解析单个 SSE 帧；无 data 行返回 null。 */
function parseSopFrame(frame: string): { event: string; data: Record<string, unknown> } | null {
  if (!frame.trim()) return null;
  let event = 'message';
  const dataLines: string[] = [];
  for (const line of frame.split('\n')) {
    if (line.startsWith('event:')) {
      event = line.slice(6).trim();
    } else if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).trim());
    }
  }
  if (!dataLines.length) return null;
  try {
    return { event, data: JSON.parse(dataLines.join('\n')) as Record<string, unknown> };
  } catch {
    return null;
  }
}

/** 开流前的普通 HTTP 错误：尽量取出后端 message。 */
async function readSopStreamError(response: Response): Promise<string> {
  try {
    const body = (await response.json()) as {
      error?: { message?: string } | string;
      message?: string;
    };
    if (typeof body?.error === 'string') return body.error;
    return body?.error?.message || body?.message || response.statusText;
  } catch {
    return response.statusText || '分析失败，请稍后重试';
  }
}

/**
 * 在同一分析会话里继续追问：带 session_id 复用首轮上下文；
 * 空 session_id 由后端退回完整事项上下文兜底。
 */
export async function continueItemAnalysis(
  itemId: string,
  sessionId: string,
  query: string,
): Promise<SopItemAnalysis> {
  return post<{ data: SopItemAnalysis }>(
    `${SOP_BASE}/ai/analyze-item`,
    { item_id: itemId, session_id: sessionId, query },
    { timeout: 3 * 60 * 1000 },
  ).then((r) => r.data);
}

export async function generateClarifications(itemId: string): Promise<SopItemClarification[]> {
  return post<{ data: SopItemClarification[] }>(`${SOP_BASE}/ai/clarify-generate`, { item_id: itemId })
    .then((r) => r.data);
}

export async function orchestrate(input: SopOrchestrateInput): Promise<SopFlowDraft | SopApplyOpsResult> {
  // AI 整流程生成属于长耗时请求：后端在截断时可能自动重试一次，放宽到 8 分钟避免被前端提前掐断
  return post<{ data: SopFlowDraft | SopApplyOpsResult }>(`${SOP_BASE}/ai/orchestrate`, input, {
    timeout: 8 * 60 * 1000,
  }).then((r) => r.data);
}

// ---- 连接凭据（外部动作 HTTP 鉴权） ----

export interface SopConnectionCredential {
  id: string;
  name: string;
  kind: 'bearer' | 'api_key' | 'basic' | string;
  header_name?: string;
  username?: string;
  base_url?: string;
  secret_tail?: string;
  updated_at?: string;
}

export interface SopConnectionCredentialInput {
  name: string;
  kind: string;
  header_name?: string;
  username?: string;
  base_url?: string;
  secret?: string;
}

export async function listConnectionCredentials(): Promise<SopConnectionCredential[]> {
  return get<{ data: SopConnectionCredential[] }>(`${SOP_BASE}/connection-credentials`).then((r) => r.data || []);
}

export async function createConnectionCredential(
  input: SopConnectionCredentialInput,
): Promise<SopConnectionCredential> {
  return post<{ data: SopConnectionCredential }>(`${SOP_BASE}/connection-credentials`, input).then((r) => r.data);
}

export async function updateConnectionCredential(
  id: string,
  input: SopConnectionCredentialInput,
): Promise<SopConnectionCredential> {
  return put<{ data: SopConnectionCredential }>(`${SOP_BASE}/connection-credentials/${id}`, input).then((r) => r.data);
}

export async function deleteConnectionCredential(id: string): Promise<void> {
  await del(`${SOP_BASE}/connection-credentials/${id}`);
}

/** 生成前评审：只反馈流程问题与待确认项，不产出流程草稿、不改画布。 */
export async function reviewFlow(input: SopFlowReviewInput): Promise<SopFlowReview> {
  // 与整流程生成同口径放宽到 8 分钟，避免多节点复杂流程的评审被默认 30s 掐断
  return post<{ data: SopFlowReview }>(`${SOP_BASE}/ai/review-flow`, input, {
    timeout: 8 * 60 * 1000,
  }).then((r) => r.data);
}

// ---- 管理：审批 / 触发 / 凭据 / 归档 ----

export async function listApprovals(): Promise<ApprovalEntry[]> {
  return get<{ data: ApprovalEntry[] }>(`${SOP_BASE}/approvals`).then((r) => r.data);
}

export async function approvalSummary(): Promise<ApprovalSummary> {
  return get<{ data: ApprovalSummary }>(`${SOP_BASE}/approvals/summary`).then((r) => r.data);
}

/** 审批中心历史：已处理的提示 / SOP 决定 / 自动化审批（时间倒序）。 */
export async function listApprovalHistory(params?: {
  kind?: string;
  limit?: number;
}): Promise<ApprovalHistoryEntry[]> {
  const query = new URLSearchParams();
  if (params?.kind) query.set('kind', params.kind);
  if (params?.limit) query.set('limit', String(params.limit));
  const qs = query.toString();
  return get<{ data: ApprovalHistoryEntry[] }>(`${SOP_BASE}/approvals/history${qs ? `?${qs}` : ''}`).then((r) => r.data);
}

export async function getTriggerConfig(projectId: string): Promise<SopTriggerConfig> {
  return get<{ data: SopTriggerConfig }>(`${SOP_BASE}/projects/${projectId}/trigger-config`).then((r) => r.data);
}

export async function saveTriggerConfig(projectId: string, config: Partial<SopTriggerConfig>): Promise<SopTriggerConfig> {
  return put<{ data: SopTriggerConfig }>(`${SOP_BASE}/projects/${projectId}/trigger-config`, config).then((r) => r.data);
}

export async function runNow(projectId: string): Promise<void> {
  await post(`${SOP_BASE}/projects/${projectId}/trigger-config/run-now`, {});
}

export async function listTriggerLogs(projectId: string): Promise<SopTriggerLog[]> {
  try {
    return await get<{ data: SopTriggerLog[] }>(`${SOP_BASE}/projects/${projectId}/trigger-logs`).then((r) => r.data);
  } catch (err) {
    // 项目还没保存过触发规则时后端回 404（历史无从谈起）：这是初始态，视为空历史，避免整个配置加载被误判为失败
    if ((err as { status?: number } | null)?.status === 404) return [];
    throw err;
  }
}

export async function listCredentials(): Promise<CLICredentialMasked[]> {
  return get<{ data: CLICredentialMasked[] }>(`${SOP_BASE}/cli-credentials`).then((r) => r.data);
}

export async function saveCredential(kind: string, input: CLICredentialInput): Promise<CLICredentialMasked> {
  return put<{ data: CLICredentialMasked }>(`${SOP_BASE}/cli-credentials/${kind}`, input).then((r) => r.data);
}

export async function deleteCredential(kind: string): Promise<void> {
  await del(`${SOP_BASE}/cli-credentials/${kind}`);
}

export async function cliStatus(): Promise<CLIStatus[]> {
  return get<{ data: CLIStatus[] }>(`${SOP_BASE}/cli-status`).then((r) => r.data);
}

/** 一键把 CLI 装进后端运行环境（容器）；返回安装日志尾部。 */
export async function installCLI(kind: string): Promise<{ kind: string; output: string }> {
  return post<{ data: { kind: string; output: string } }>(
    `${SOP_BASE}/cli/${kind}/install`,
    {},
    // npm 全局安装通常 1–3 分钟，默认 30s 超时会导致刚点就报「请求超时」
    { timeout: 10 * 60 * 1000 },
  ).then((r) => r.data);
}

// ---- 定时事项（事项级调度）----

/** 配置定时频率的入参：mode=once 时只认 once_at。 */
export interface SopItemScheduleInput {
  mode: ScheduleMode;
  interval_key?: string;
  cron?: string;
  timezone?: string;
  /** RFC3339，例如 2026-12-20T09:00:00+08:00。 */
  once_at?: string;
  owner?: string;
}

/** 把事项加入定时清单（第一阶段：待配置）。 */
export async function joinItemSchedule(itemId: string, owner = ''): Promise<SopItem> {
  return post<{ data: SopItem }>(`${SOP_BASE}/items/${itemId}/schedule`, { owner }).then((r) => r.data);
}

/** 配置频率并启用（第二阶段）；重复调用即改频率，会清零连续失败计数。 */
export async function configureItemSchedule(itemId: string, input: SopItemScheduleInput): Promise<SopItem> {
  return put<{ data: SopItem }>(`${SOP_BASE}/items/${itemId}/schedule`, input).then((r) => r.data);
}

/** 暂停 / 恢复定时；恢复按当前时刻重算下次运行，不补跑暂停期间的槽。 */
export async function setItemScheduleState(itemId: string, enabled: boolean): Promise<SopItem> {
  return post<{ data: SopItem }>(`${SOP_BASE}/items/${itemId}/schedule/state`, { enabled }).then((r) => r.data);
}

/** 移出定时清单：只清调度配置，事项本身与运行历史都保留。 */
export async function leaveItemSchedule(itemId: string): Promise<SopItem> {
  return del<{ data: SopItem }>(`${SOP_BASE}/items/${itemId}/schedule`).then((r) => r.data);
}

/** 最近 24h 被跳过的定时（运行记录页顶部提示条）。 */
export async function listScheduleSkips(): Promise<SopScheduleSkip[]> {
  return get<{ data: SopScheduleSkip[] }>(`${SOP_BASE}/schedule/skips`).then((r) => r.data);
}

// ---- 定时事项产物总览 ----

/** 产物行：附带执行节点序号与名称（NodeNo 为 0 表示快照里找不到该节点）。 */
export interface ItemArtifact {
  id: string;
  node_id: string;
  node_no: number;
  node_name: string;
  name: string;
  path: string;
  media_type: string;
  ext: string;
  size: number;
  created_at: string;
  kb_id: string;
  knowledge_id: string;
}

/** 一轮执行的产物分组。 */
export interface ItemArtifactRun {
  run_id: string;
  /** 第几次运行（按该事项全部轮次倒序编号）。 */
  seq: number;
  status: RunStatus;
  trigger_kind: string;
  started_at: string | null;
  finished_at: string | null;
  duration_ms: number;
  error: string;
  artifacts: ItemArtifact[];
}

export interface ItemArtifactOverview {
  runs: ItemArtifactRun[];
  /** 成功轮次数（不区分触发方式；scope 切换时用来显示分母）。 */
  ok_runs: number;
  all_runs: number;
  file_count: number;
  total_size: number;
  latest_at: string | null;
  loaded: number;
  has_more: boolean;
}

export interface ItemArtifactQuery {
  /** ok=只看成功轮次（默认，不区分触发方式），all=该事项全部轮次。 */
  scope?: 'ok' | 'all';
  limit?: number;
  offset?: number;
  node_id?: string;
  ext?: string;
  keyword?: string;
}

export async function getItemArtifacts(itemId: string, params: ItemArtifactQuery = {}): Promise<ItemArtifactOverview> {
  const qs = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue;
    qs.set(key, String(value));
  }
  const suffix = qs.toString() ? `?${qs}` : '';
  return get<{ data: ItemArtifactOverview }>(`${SOP_BASE}/items/${itemId}/artifacts${suffix}`).then((r) => r.data);
}

/** 整份产物包地址（需带鉴权头 fetch 成 blob，同 artifactFileURL 的约定）。 */
export function itemArtifactArchiveURL(itemId: string, scope: 'ok' | 'all' = 'ok'): string {
  return `${SOP_BASE}/items/${itemId}/artifacts/archive?scope=${scope}`;
}

/** 单轮产物包地址。 */
export function runArtifactArchiveURL(runId: string): string {
  return `${SOP_BASE}/runs/${runId}/artifacts/archive`;
}

// ---- 模板占用 ----

export interface TemplateUsage {
  template_id: string;
  /** 引用该模板的事项总数。 */
  total: number;
  /** 其中未闭环（非 done/closed/cancelled）的数量；>0 时不允许删除。 */
  open: number;
  deletable: boolean;
}

export async function getTemplateUsage(templateId: string): Promise<TemplateUsage> {
  return get<{ data: TemplateUsage }>(`${SOP_BASE}/templates/${templateId}/usage`).then((r) => r.data);
}
