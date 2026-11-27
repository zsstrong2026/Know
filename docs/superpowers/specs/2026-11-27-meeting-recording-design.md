# 会议记录：录音转写 · AI 纪要 · 事项识别 设计方案

- 日期：2026-11-27
- 范围：上传音视频文件 + 端内麦克风录音（两条采集路径同时做）
- 原型：[docs/design/meeting-recording-prototype.html](../../design/meeting-recording-prototype.html)
- 触发来源：分析 AFFiNE 会议功能后提出集成需求
- 状态：设计已确认，待评审后进入实施计划

---

## 1. 目标与非目标

### 1.1 目标

用户把一场会议（上传录音文件，或直接在墨匣里录音）交给系统，得到三样东西：

1. **带时间轴的转写**：每句话有时间点和说话人，点击可回听原声；
2. **结构化纪要**：要点、决定、待确认、阻塞，每条都能溯源到具体时间点；
3. **事项候选**：从纪要里抽出的可执行待办，用户勾选后才写入事项库。

### 1.2 非目标（本期明确不做）

| 不做 | 原因 |
|---|---|
| 桌面端采集系统音频（录会议 App 的声音） | 需要平台原生采集（WASAPI loopback / CoreAudio tap），与 Wails 构建链集成成本高，单独立项 |
| 实时逐句转写（边说边出字） | 现有 ASR 只有批处理；流式 ASR 需要另一套协议与模型，收益集中在"看字幕"，不是纪要 |
| 自动创建文档 / 自动写入事项库 | AI 识别有误差，自动落库会污染事项库；改为用户显式触发 |
| 跨片声纹全局聚类 | P0 用「≤40 分钟整段转写」规避；超长会议接受编号可能错位的已知限制 |
| 说话人声纹注册与跨会议识别 | 需要声纹库与隐私合规设计，本期用「用户手工改名」 |

### 1.3 与 AFFiNE 的关系

调研 AFFiNE 实现后，本方案在四处刻意不同：

| 维度 | AFFiNE | 本方案 | 原因 |
|---|---|---|---|
| 转写方式 | 多模态 LLM 转写音频（`input_audio`），时间戳靠模型估，配 80 行纠错 | 专用 ASR（Paraformer-zh）+ cam++ 说话人 | 时间戳与说话人由模型原生给出，不需要纠错；中文质量更高；边际成本为 0 |
| 纪要时间点 | 只有 keyPoints 带时间，actionItems 不带 | 所有条目都带 `atMs` | 纪要每条结论都能回听核对，可信度是这个功能的核心价值 |
| 事项处理 | 生成即写入 | 生成候选，用户勾选后写入 | 避免错误事项污染事项库 |
| 许可证 | 服务端转写模块为 EE 授权 | 不复制任何 AFFiNE 代码与 prompt | 合规要求 |

---

## 2. 已确认的产品决策

| 决策点 | 结论 |
|---|---|
| 功能落点 | 工作台新增条目类型 `kind=meeting`，侧栏「会议」入口 |
| 采集方式 | 上传音视频文件（≤500MB）+ 端内麦克风录音（不限时长，30 秒一片边录边传） |
| ASR 后端 | 新增 FunASR sidecar（现有 GPUStack/vox-box 只返回纯文本，拿不到 `sentence_info`） |
| 说话人 | cam++ 输出聚类编号，用户手工改名；改名后手动触发重算纪要 |
| 算力 | CPU / GPU 双镜像，同一 Dockerfile 用 build arg 切换 |
| 音频保留 | 默认 30 天，可配 0（永久）或任意天数 |
| 产出形式 | 详情页为主；导出文档、同步事项均由用户显式触发 |

---

## 3. 数据模型

### 3.1 双层结构

会议记录复用工作台条目，避免另起一套列表/文件夹/回收站/搜索：

| 层 | 表 | 存什么 |
|---|---|---|
| 元数据 | `workbench_items`（`kind=meeting`） | 标题、文件夹、收藏、可见性、YDoc（纪要正文）、text_content（仅纪要） |
| 录音 | `meeting_recordings` | 音频路径、时长、转写分段、说话人映射、结构化纪要、任务状态 |

关联：`meeting_recordings.item_id → workbench_items.id`。一个条目可挂多条录音（如会前准备 + 正式会议），详情页默认展示最新一条。

`text_content` **只放纪要正文，不放全文转写**——全文转写体积大且更新频繁，放这里会污染工作台的全文检索与列表查询。

### 3.2 既有约束的改动

| 位置 | 改动 |
|---|---|
| [internal/types/workbench.go:309](file:///D:/知识库/Know/internal/types/workbench.go#L309) `Validate()` | kind 白名单加 `meeting` |
| [internal/application/service/workbench/items.go:32](file:///D:/知识库/Know/internal/application/service/workbench/items.go#L32) `CreateItem` | kind 校验加 `meeting` |
| `journal_date` | 保持只允许 canvas；会议不进日历 |
| `current_mode` | meeting 创建时强制 `page`，不接受 `edgeless` |

### 3.3 表结构

迁移编号接 `000179`（当前最新 `000178_im_session_mode_indexes`）。

```sql
CREATE TABLE meeting_recordings (
  id                varchar(36)  PRIMARY KEY,
  tenant_id         bigint       NOT NULL,
  owner_id          varchar(36)  NOT NULL,
  item_id           varchar(36)  NOT NULL,

  source            varchar(16)  NOT NULL,   -- upload | mic
  status            varchar(24)  NOT NULL,   -- 见 3.4
  title             text         NOT NULL DEFAULT '',

  audio_path        text         NOT NULL DEFAULT '',
  audio_mime        varchar(64)  NOT NULL DEFAULT '',
  audio_bytes       bigint       NOT NULL DEFAULT 0,
  duration_ms       bigint       NOT NULL DEFAULT 0,
  audio_expires_at  timestamptz  NULL,       -- NULL = 永久保留（MEETING_AUDIO_RETENTION_DAYS=0）

  language          varchar(16)  NOT NULL DEFAULT 'zh',
  asr_model_id      varchar(64)  NOT NULL DEFAULT '',
  chat_model_id     varchar(64)  NOT NULL DEFAULT '',
  hotwords          text         NOT NULL DEFAULT '',

  segments          jsonb        NULL,       -- [{startMs,endMs,text,speaker}]
  speaker_map       jsonb        NULL,       -- {"spk0":"张三"}
  summary_json      jsonb        NULL,       -- 见 3.5
  slice_state       jsonb        NULL,       -- {"total":3,"done":2,"failed":[2]}

  error_code        varchar(32)  NOT NULL DEFAULT '',
  error_message     text         NOT NULL DEFAULT '',
  created_at        timestamptz  NOT NULL,
  updated_at        timestamptz  NOT NULL,
  deleted_at        timestamptz  NULL
);
CREATE INDEX idx_mr_owner_created ON meeting_recordings (tenant_id, owner_id, created_at DESC);
CREATE INDEX idx_mr_item          ON meeting_recordings (item_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_mr_expiry        ON meeting_recordings (audio_expires_at) WHERE audio_expires_at IS NOT NULL;

CREATE TABLE meeting_recording_chunks (
  id            varchar(36) PRIMARY KEY,
  recording_id  varchar(36) NOT NULL,
  seq           int         NOT NULL,
  start_ms      bigint      NOT NULL,
  bytes         bigint      NOT NULL,
  storage_path  text        NOT NULL,
  created_at    timestamptz NOT NULL,
  UNIQUE (recording_id, seq)
);
```

`meeting_recording_chunks` 只服务麦克风录音的边录边传：每 30 秒一片，`UNIQUE(recording_id, seq)` 让重传天然幂等。`finalize` 后按 seq 拼装成完整音频并清理分片记录。

### 3.4 状态机

```
uploading → queued → preprocessing → transcribing → summarizing → ready
                ↘ failed（任一阶段，保留已完成产物）
transcribing → partial（部分片段失败，其余可用）
uploading → cancelled（用户中途放弃）
ready / partial → summarizing（改说话人后只重跑摘要）
```

`partial` 是终态（不是错误码）：转写已产出可用内容，但有片段缺失，界面按「部分完成」展示并允许重试片段。`failed` 时若 `segments` 已存在，保留它——用户可以只重跑摘要，不必重转音频。

### 3.5 纪要结构

```json
{
  "title": "Q4 产品规划周会",
  "durationMinutes": 47,
  "attendees": ["张三", "李四", "王五"],
  "keyPoints":  [{"text": "Q4 主目标是移动端 DAU 翻倍", "atMs": 521000}],
  "decisions":  [{"text": "放弃本轮 Web 端重构", "atMs": 1205000}],
  "openQuestions": [{"text": "预算归属未定", "atMs": 1580000}],
  "blockers":   [],
  "actionItems": [{
    "description": "输出移动端技术方案与排期",
    "owner": "李四",
    "due": "2026-12-05",
    "evidence": "李四：我这周把方案出出来",
    "atMs": 2490000
  }]
}
```

每个条目带 `atMs`，这是详情页「点纪要跳回原声」的基础。Schema 自己定义，字段组合参考了业界通行做法，但 prompt 全部重写。

---

## 4. 转写管线

### 4.1 任务编排

复用现有 asynq 拓扑（[internal/router/task.go:238](file:///D:/知识库/Know/internal/router/task.go#L238)），不新增 worker 池。会议转写是长耗时、低优先级、无人在线等待的批处理，放到 maintenance 池，新开队列 `meeting`：

```go
QueueMeeting = "meeting"

{Name: QueueMeeting, Pool: WorkerPoolMaintenance, Weight: 1, TaskTypes: []string{
    TypeMeetingChunkFinalize, TypeMeetingTranscribe,
}},
```

| 任务 | 触发时机 | 职责 | 重试 |
|---|---|---|---|
| `TypeMeetingChunkFinalize` | 前端 finalize 后 | 拼装分片 → ffmpeg 规范化 → 切片清单 → 入队转写 | 2 次 |
| `TypeMeetingTranscribe` | finalize 末尾 | 逐片调 sidecar → 偏移重排 → 写 segments → 入队摘要 | 每片 1 次 |

不在上传时逐片转写：人还在说话时一次 sidecar 调用要几十秒到几分钟，会把 sidecar 变成实时瓶颈，且中途取消会浪费算力。

### 4.2 切片策略

```
原始音频 → ffprobe 探测时长
  ├─ ≤ 40 分钟：整段一次转写（说话人编号天然一致）
  └─ > 40 分钟：切 20 分钟片 + 1 秒重叠，逐片转写 + 偏移累加
```

统一预处理（无论哪种都先规范化）：

```
ffmpeg -i input -vn -ac 1 -ar 16000 -c:a pcm_s16le -f wav out.wav
```

WAV 会膨胀到约 115MB/小时，因此预处理产物写临时目录、用完即删，持久化的仍是原始压缩音频。

切片不重编码（音频流无关键帧问题）：

```
ffmpeg -i norm.wav -ss <start> -t 1200 -c copy slice_<i>.wav
```

第 i 片 `offsetMs = i * 1200_000`。重叠 1 秒避免切在字中间，去重按 `(startMs, endMs, text)` 归一化到 10ms 粒度后比较。

### 4.3 sidecar 契约

HTTP + JSON，不用 gRPC：转写是单请求单响应，HTTP 更简单，运维可 curl 自测。

```
GET  /health  → {"status":"ok","engine":"funasr","version":"1.x","device":"cpu","loaded":true}
GET  /models  → {"asr":"paraformer-zh","vad":"fsmn-vad","punc":"ct-punc","spk":"cam++"}

POST /transcribe   (multipart/form-data)
  file        : wav / pcm_s16le / 16k / mono
  language    : "zh"                （可选）
  hotwords    : "张三,李四,墨匣"      （可选，逗号分隔）
  offset_ms   : 0                   （可选，片起始偏移；sidecar 自己加到返回时间上）
  speaker     : "true"              （可选，默认 true）
→ 200
{
  "text": "全文",
  "durationMs": 1203120,
  "segments": [
    {"startMs": 1240, "endMs": 4680, "text": "我们先过一下上周的进度。", "speaker": "spk0"}
  ],
  "speakers": ["spk0", "spk1"],
  "engine": {"asr":"paraformer-zh","spk":"cam++","device":"cuda"}
}
→ 4xx/5xx  {"error":{"code":"oom|unsupported_format|engine_failed","message":"..."}}
```

关键约定：

- **`hotwords` 第一版就做**。Paraformer 支持热词偏置，人名错误会直接污染 `actionItems.owner`，这是投入产出比最高的一项。
- **`offset_ms` 由 sidecar 加**（sidecar 知道实际处理边界），Go 侧只做拼接。
- **multipart 二进制直传**，不用 base64，省 33% 体积。
- **单请求超时 900s**；sidecar 侧 `ASR_MAX_AUDIO_SECONDS=2400` 反向兜住，超过即拒绝，迫使 Go 侧切片——两侧都有约束，防止哪天判定漏了导致 OOM。

### 4.4 偏移重排与去重

```go
all = append(all, slice.Segments...)
sort.SliceStable(all, func(i, j int) bool { return all[i].StartMs < all[j].StartMs })
for i := 1; i < len(all); i++ {
    if all[i].StartMs < all[i-1].EndMs { all[i].StartMs = all[i-1].EndMs }
    if all[i].EndMs <= all[i].StartMs { drop(i) }
}
```

去重：重叠 1 秒区域内文本相同则保留先出现的。

**跨片说话人不一致**是已知限制，不是 bug：>40 分钟切片转写时，`spk0` 在不同片可能指向不同人。P0 处理：

- `speaker_map` 记录每个 `spk` 首次出现时间，改名界面显示「spk0（首次 00:02:15）」
- >40 分钟会议在界面明确提示「长会议可能存在说话人编号错位，请核对」
- P1 再加声纹向量回传 + 全局聚类

### 4.5 失败与重试

| 场景 | 处理 |
|---|---|
| 单片 sidecar 5xx / 超时 | 该片重试 1 次；仍失败用 `[本段转写失败 12:00-32:00]` 占位，继续其它片，终态 `partial` |
| 全部片失败 | `failed`，`error_code=engine_unavailable` |
| sidecar 完全不可达 | finalize 入队前健康检查，失败即 `failed` 提示「转写服务未启动」，**不消耗重试次数**（部署问题不是任务问题） |
| 摘要失败 | 保留 segments，状态回 `ready`，可只重试摘要 |
| 格式不支持 | `ffprobe` 失败 → `failed`，`error_code=unsupported_format` |
| 用户取消 | `uploading → cancelled`，清理已上传分片 |

进度：`slice_state` 存 `{"total":3,"done":2,"failed":[2]}`，详情页 2 秒轮询 `GET /meeting-recordings/:id`（复用现有附件解析的轮询模式，不引入 SSE）。

### 4.6 并发

- `TRANSCRIPT_SLICE_CONCURRENCY = 2`，避免打满 sidecar
- 全局会议转写并发由 maintenance 池 concurrency 自然限制
- sidecar 内部再限 1 路推理并发（CPU 上多并发只会互相拖慢）

---

## 5. sidecar 服务与部署

### 5.1 形态

照 docreader 的 compose 模式（同网络、`expose` 不 `ports`、`healthcheck`、`restart: unless-stopped`），但用 FastAPI + HTTP。

### 5.2 模型组合

| 用途 | 模型 | 体积（int8/onnx） |
|---|---|---|
| 识别 | `paraformer-zh` | ~230MB |
| VAD | `fsmn-vad` | ~2MB |
| 标点 | `ct-punc` | ~290MB |
| 说话人 | `cam++` | ~28MB |

合计约 550MB 权重，CPU 版镜像约 1.2GB。`model_revision` 固定版本号，不用 `latest`。

`ASR_SIDECAR_MODEL` 可切成 `SenseVoice-Small`（非自回归，中文更准、快 5–10 倍、原生输出 `sentence_info`）。默认保持 `paraformer-zh` 与现有部署一致，便于结果对比。

### 5.3 CPU / GPU 双镜像

```dockerfile
FROM python:3.11-slim-bookworm

ARG TORCH_VARIANT=cpu        # cpu | cu121
ARG APT_MIRROR=""
ARG PIP_INDEX_URL="https://pypi.org/simple"

RUN apt-get update && apt-get install -y --no-install-recommends \
      ffmpeg curl libsndfile1 && rm -rf /var/lib/apt/lists/*

WORKDIR /srv
COPY requirements.txt .
RUN pip install --no-cache-dir -i ${PIP_INDEX_URL} \
      --extra-index-url https://download.pytorch.org/whl/${TORCH_VARIANT} \
      -r requirements.txt

COPY app/ /srv/app/
ENV ASR_DEVICE=auto ASR_MODEL_DIR=/models ASR_MAX_CONCURRENCY=1 ASR_MAX_AUDIO_SECONDS=2400
EXPOSE 9000
HEALTHCHECK --start-period=180s --interval=30s --timeout=10s \
  CMD curl -fsS http://localhost:9000/health || exit 1
CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "9000"]
```

### 5.4 冷启动

`paraformer-zh + cam++` 首载 20–40 秒（CPU）。用 lifespan 后台线程预热，加载完成前 `/health` 返回 `"loaded":false`，compose `start_period: 180s`。

app 侧 **不加** `depends_on: asr-sidecar`——转写是异步任务，sidecar 挂了不该拖垮整个应用启动，而是让转写任务报错。这与 docreader 不同（docreader 挂了文档解析全废）。

### 5.5 compose 片段

```yaml
  asr-sidecar:
    image: wechatopenai/weknora-asr:${WEKNORA_VERSION:-latest}
    build:
      context: ./asr-sidecar
      args:
        TORCH_VARIANT: ${ASR_TORCH_VARIANT:-cpu}
        PIP_INDEX_URL: ${PIP_INDEX_URL:-https://pypi.org/simple}
        APT_MIRROR: ${APT_MIRROR:-}
    container_name: WeKnora-asr
    expose:
      - "9000"
    volumes:
      - asr-models:/models
    environment:
      - TZ=${TZ:-Asia/Shanghai}
      - ASR_DEVICE=${ASR_DEVICE:-auto}
      - ASR_SIDECAR_MODEL=${ASR_SIDECAR_MODEL:-paraformer-zh}
      - ASR_MAX_CONCURRENCY=${ASR_MAX_CONCURRENCY:-1}
      - ASR_MAX_AUDIO_SECONDS=${ASR_MAX_AUDIO_SECONDS:-2400}
      - ASR_ENABLE_SPEAKER=${ASR_ENABLE_SPEAKER:-true}
      - MODEL_SCOPE=${MODEL_SCOPE:-}
      - HF_ENDPOINT=${HF_ENDPOINT:-}
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:9000/health"]
      interval: 30s
      timeout: 10s
      retries: 3
      start_period: 180s
    networks:
      - WeKnora-network
    restart: unless-stopped
```

app 侧新增：

```
ASR_SIDECAR_ENABLED=${ASR_SIDECAR_ENABLED:-true}
ASR_SIDECAR_ADDR=${ASR_SIDECAR_ADDR:-asr-sidecar:9000}
ASR_SIDECAR_TIMEOUT=${ASR_SIDECAR_TIMEOUT:-900}
```

`ASR_SIDECAR_ENABLED=false` 时整个会议记录功能隐藏（bootstrap 下发 feature flag），Lite 与不需要此功能的部署可干净退出。

### 5.6 离线模型包

`asr-models` 命名卷首次启动从 ModelScope 拉权重。私有化离线部署：

- `make asr-models-bundle` 在联网机器打包四个模型目录成 tar
- 运维解压到宿主机，compose 改 bind mount `./models:/models:ro`
- sidecar 启动检测本地已有权重则跳过下载

必须做，否则内网客户首次启动会一直不健康。

### 5.7 安全边界

- sidecar 不暴露宿主机，仅 `WeKnora-network` 内可达，无鉴权（同 docreader 现状）
- 将来要 TLS 时，`/transcribe` 加 token header 即可，不改协议

---

## 6. 前端

原型：[docs/design/meeting-recording-prototype.html](../../design/meeting-recording-prototype.html)

### 6.1 路由与导航

在工作台路由组内新增（[frontend/src/router/index.ts:365](file:///D:/知识库/Know/frontend/src/router/index.ts#L365) 附近）：

```
/platform/workbench/meetings            → workbenchMeetings（列表）
/platform/workbench/meetings/:recordingId → workbenchMeetingDetail
```

`WorkbenchNav.vue` 的 `navEntries` 加一项，`gate: 'meetings'`（比照 journals/templates 的发布门禁），图标用 `mic`。

### 6.2 列表页

| 元素 | 说明 |
|---|---|
| 卡片 | 图标（麦克风/文件/告警）、标题、采集方式、时长、状态标签、进度条、日期 |
| 状态标签 | 已就绪 / 转写中 / 部分完成 / 失败 |
| 内联警告 | 部分完成显示缺失区间；失败显示错误原因 |
| 筛选 | 全部 / 进行中 / 已就绪 |
| 搜索 | 标题 + 转写内容（转写内容走服务端检索，前端不加载全量） |

### 6.3 新建抽屉

两个 Tab：

- **上传音视频**：标题、拖拽区（m4a/mp3/wav/mp4/mov，≤500MB）、语言、热词。视频自动抽音轨。
- **麦克风录音**：标题、录音按钮、热词；录音中显示计时器、波形、**分片清单**（已上传/上传中），是边录边传的可视化证据。

### 6.4 详情页

- **播放条**：可拖拽、变速 1x/1.5x/2x、当前时间/总时长；部分完成时提示缺失区间
- **状态条**：转写中显示四步进度（上传/预处理/转写/生成纪要）；部分完成显示警告 + 「重试片段」；失败区分「服务不可达」与「任务失败」
- **音频到期横幅**：30 天提醒，「延长 30 天」按钮
- **三个 Tab**：
  - **纪要**：要点 / 决定 / 待确认 / 阻塞，每条带时间点，点击跳播；底部预览前 3 条事项
  - **时间轴**：`HH:MM:SS 说话人: 文本`，播放中逐句高亮，支持搜索与复制全文；缺失片段以橙色占位行显示
  - **事项**：勾选式候选（负责人、截止日、原文证据、时间点），写入目标选择
- **侧栏**：说话人内联改名（显示首次出现时间与句数）+ 「按新名字重算纪要」；来源信息；关联信息

### 6.5 交互决策

| 决策 | 结论 | 理由 |
|---|---|---|
| 纪要每条都带时间点 | 是 | 可溯源是核心价值 |
| 改名后重算纪要 | 手动触发 | 避免改一个字就触发一次 LLM 调用 |
| 导出文档 / 同步事项 | 分开两个按钮 | 避免误同步 |
| 长会议说话人错位 | 显式提示 | 已知限制必须提前告知 |
| 音频过期后 | 纪要与时间轴保留，回听失效 | 保留主要价值，释放存储 |

### 6.6 导出与同步

- **导出为文档**：弹窗确认标题、文件夹、包含内容（纪要/时间轴/事项），生成 `meeting-notes` 模板文档
- **同步事项**：弹窗列出勾选项，未识别负责人显式标注「负责人待补」，确认后写入事项库

---

## 7. 模块边界

```
internal/types/meeting_recording.go              类型、状态常量、Validate()
internal/application/repository/meeting_recording.go
internal/application/service/meeting_recording/
    service.go      上传、列表、详情、删除、保留期清理
    chunk.go        分片上传与拼装
    pipeline.go     asynq 任务编排
    slice.go        ffmpeg 切片与偏移重排
    summarize.go    结构化纪要生成（复用 insight 的 JSON 校验/截断重试）
    speaker.go      说话人改名与摘要重算
    apply.go        写 YDoc + 生成事项候选
internal/adapters/asrclient/                     sidecar HTTP 客户端
internal/handler/workbench/meeting_recording.go
asr-sidecar/                                     新容器
```

`internal/adapters/asrclient` 刻意独立于 `internal/models/asr`：后者是「厂商 ASR 模型」运行时（走 catalog 与凭证体系），sidecar 是内网固定服务（无凭证、无 vendor 分支）。混在一起会让 catalog 逻辑变脏。

现有的 `asr.Segment` 增加 `Speaker` 字段（向后兼容），知识库音频入库也因此获得分段时间戳能力。

---

## 8. 存储与配额

- 音频走现有 `FileService`（`SaveBytes/GetFile/DeleteFile`），命名空间 `meeting/<recordingID>`
- **不走工作台资产表**：`WorkbenchMaxAssetBytes = 20MB`（[internal/types/workbench.go:81](file:///D:/知识库/Know/internal/types/workbench.go#L81)），一段会议就超
- 单条录音上限 `MEETING_AUDIO_MAX_MB`（默认 500）
- 保留期 `MEETING_AUDIO_RETENTION_DAYS`（默认 30，0 表示永久），由现有 cleanup 机制跑日任务清理

---

## 9. 错误处理汇总

| 错误码 | 含义 | 用户看到 | 可恢复 |
|---|---|---|---|
| `engine_unavailable` | sidecar 不可达 | 转写服务未启动，音频已保存 | 是（重试） |
| `unsupported_format` | 格式无法解码 | 不支持的格式 | 否 |
| `audio_too_large` | 超过大小上限 | 文件过大 | 否 |
| `summary_failed` | 纪要生成失败 | 转写已完成，纪要失败 | 是（只重跑摘要） |
| `quota_exceeded` | 存储配额 | 空间不足 | 否 |

片段缺失不占 `error_code`，而是 `status=partial` + `slice_state.failed` 数组，界面据此展示具体缺失区间。

---

## 10. 测试策略

### 10.1 单元测试（Go）

- `slice.go`：偏移累加、单调修正、重叠去重、边界（单片、空片、超长片）
- `summarize.go`：JSON 截断重试、脏格式容错（代码围栏、前后解释）
- `speaker.go`：改名后 segments 与 summary 的 owner 同步
- 状态机：合法/非法转换
- `Validate()`：kind、current_mode、journal_date 约束

### 10.2 集成测试

- asynq 任务端到端（用 httptest 模拟 sidecar）
- 分片上传幂等（同一 seq 重传）
- 保留期清理任务
- 权限隔离（他人 recording 不可访问）

### 10.3 sidecar 测试

- `/health` 在模型未加载时返回 `loaded:false`
- `/transcribe` 超长音频返回 `audio_too_long`
- 时间戳单调性（对一段测试音频断言）

### 10.4 手工验收

用一段 40 分钟真实中文会议：端到端 ≤10 分钟，时间轴人工抽检 20 处全部正确，事项候选精确率 ≥70%（宁少勿错）。

---

## 11. 里程碑

| 阶段 | 内容 | 预估 |
|---|---|---|
| M1 | sidecar 服务 + 镜像 + compose 编排 + 离线模型包 | 4–6 人日 |
| M2 | Go 侧接入：表、仓储、服务、分片、切片、asynq 任务、接口 | 6–8 人日 |
| M3 | 前端：列表、新建抽屉、录音、详情页三 Tab、说话人改名 | 6–8 人日 |
| M4 | 纪要生成 + 事项候选 + 导出/同步 | 3–4 人日 |
| M5 | 保留期清理、配额、博弈测试、文档 | 2–3 人日 |
| **合计** | | **约 4 周** |

---

## 12. 风险与已知限制

| 风险 | 影响 | 应对 |
|---|---|---|
| 长会议说话人编号跨片错位 | 纪要负责人可能标错人 | UI 显式提示；P1 做声纹全局聚类 |
| CPU 吞吐 | 1 小时音频 6–18 分钟 | 并发 2 + 队列；明确「端到端 10 分钟」只对 ≤40 分钟会议承诺 |
| 人名识别错误 | 污染 owner | 热词偏置 + 用户改名 + 「负责人待补」标注 |
| 摘要幻觉 | 纪要写出原文没有的结论 | 要求 `evidence` 为原文摘录；UI 显示时间点可核对 |
| sidecar 模型体积 | 私有化部署带宽 | 离线模型包 |
| ASR 厂商切换 | 你们现有部署在别处用 paraformer-zh | 默认保持一致，`ASR_SIDECAR_MODEL` 可切 |

---

## 13. 待办事项（进入实施计划时展开）

1. 迁移 `000179_meeting_recording`
2. `asr-sidecar/` 服务与 Dockerfile
3. `internal/adapters/asrclient` 客户端
4. `meeting_recording` 仓储与服务
5. asynq 任务类型与队列注册
6. HTTP 接口与路由（`/meeting-recordings`）
7. 前端路由、列表、抽屉、详情页
8. i18n 文案（5 语言）
9. compose / .env.example / 部署文档
10. 保留期清理任务
