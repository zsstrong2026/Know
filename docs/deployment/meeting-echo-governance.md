# 会议室 / 回声：命名与部署层治理方案

状态：方案待执行（本文档本身不包含任何已生效的配置或代码改动）
适用范围：`docker-compose*.yml`、`.env` / `.env.example`、`deploy/meeting/`、会议室与回声相关的前后端命名
基线日期：2026-12-02
基线工作区：`d:\知识库\Know`

> 阅读顺序：先看 §0 结论，再看 §2 硬约束。执行时只按 §4–§7 的步骤走，不要跳阶段。
> 本文档中的行号以 2026-12-02 当前工作区为准；`docker-compose.yml` 的会议服务块尚未提交，行号会随工作区变化。

---

## 0. 结论摘要

1. **功能边界已经分开**：会议室是顶栏一级模块，回声是墨匣内的一种条目；两者在路由、服务层、数据表、前端视图上没有交叉依赖。
2. **核心依赖没有冲突**：数据库、Redis/队列、端口、存储卷、密钥五项已核对一致，不存在启动失败或数据错乱级别的硬冲突。
3. **混乱集中在命名与部署形态**：`meeting` 同时指代会议室、回声、会议容器；会议实例与主应用不是同一套镜像和前端版本；会议室存在双入口、双后端。
4. **当前 `meeting-app` 块是未提交的工作区改动**：`git blame` 显示 `Not Committed Yet`。任何回退都不能使用 `git checkout -- docker-compose.yml`，否则会丢掉整块会议服务定义。
5. **治理方向是“收口当前共用主库的形态”**，不是恢复历史上的独立库方案。历史独立库会割裂已有会议数据，违反本次硬约束。
6. **本次可立即执行的只有注释、文档、示例文件和只读脚本**；所有会影响运行行为的改动统一放到维护窗口，并保留一键回退。

---

## 1. 现状与历史背景

### 1.1 容器与模块映射

| 容器 | 端口 | 实际职责 | 对应模块 | 备注 |
|---|---|---|---|---|
| `WeKnora-frontend` | 80 | 主 SPA，nginx 反代 `/api` 到 `app` | 全平台，含会议室页面与墨匣/回声 | 唯一完整的新版前端 |
| `WeKnora-app` | 18080 | 主后端，镜像 `weknora-app:anydoc` | 全平台 | 同时注册 `/api/v1/meetings` 与 `/api/v1/workbench/meeting-recordings` |
| `WeKnora-meeting` | 18081 | **已下线**（2026-12-03）：会议室由主应用 `WeKnora-app` 提供，本实例停用并置 `restart: "no"` | — | 曾共用 `DB_NAME=WeKnora`，是库级竞争来源（SOP 运行租约、cron、各类 reaper 重复执行） |
| `WeKnora-meeting-ui` | 18083 | **已下线**：容器实测已不存在，仅保留 compose 定义便于回滚 | — | 旧整包 SPA（2026-11-28 构建），含已下线的「生成方案」入口 |
| `WeKnora-asr` | 9000（仅内网） | Paraformer 转写 sidecar | 仅回声音频转写 | 仅 `meetings` profile 启动 |
| `WeKnora-docreader` | 50051（仅内网） | 文档解析 gRPC | 知识库/全平台 | — |
| `WeKnora-postgres` / `redis` / `neo4j` | — | 存储与队列 | 全平台共用 | 会议实例下线后只剩主应用一个后端消费 |

> 2026-12-03 更新：`WeKnora-meeting` 与 `WeKnora-meeting-ui` 已下线。排查依据：主前端 nginx 只反代
> `app:8080`；会议实例近 1 小时仅 2 条探测请求、近 7 天 `/api/v1/meetings` 仅 4 条试探；
> 主应用 `/api/v1/meetings` 正常返回数据，`meeting_rooms`/`meeting_messages`（29/397 条）全在主库，
> 旧独立库 `weknorameeting` 为空。回滚命令见 `Makefile` 的 `up-meetings`。

### 1.2 会议室与回声的边界

| 维度 | 会议室 | 回声 |
|---|---|---|
| 入口 | 顶栏一级菜单“会议室” | 墨匣二级导航“回声” |
| 前端路由 | `/platform/meetings` | `/platform/workbench/meetings` |
| 前端代码 | `frontend/src/views/meeting/*` | `frontend/src/views/workbench/Meeting*.vue` |
| 后端路由 | `/api/v1/meetings` | `/api/v1/workbench/meeting-recordings` |
| 服务层 | `internal/application/service/meeting*.go` | `internal/application/service/meetingrecording/*` |
| 数据表 | `meeting_rooms`、`meeting_messages`、`meeting_artifacts`、`meeting_events` 等 | `meeting_recordings`、`meeting_recording_chunks`、`meeting_recording_parts`、`meeting_echo_articles` |
| 归属模型 | 租户 + 创建者，房间级权限 | 墨匣条目 `kind=meeting` 作为容器，owner 从 ctx 取 |
| 功能开关 | 无独立门禁，路由始终注册 | 墨匣总开关 + `WEKNORA_WORKBENCH_MEETINGS_ENABLED` 双重门禁 |
| 依赖 | LLM、知识库、沙箱 | ASR sidecar、LLM、墨匣条目、智能体 |
| 产出 | 方案、报告、纪要、待办、DOCX/XLSX/PPTX 等产物 | 转写、结构化纪要、待办、回音壁文章 |

代码层无交叉引用：`meetingrecording` 不 import 会议室服务，会议室服务也不引用墨匣。问题集中在“名字都叫 meeting”和“会议实例被当成第二个完整产品”。

### 1.3 历史沿革

| 提交 | 日期 | 内容 | 结论 |
|---|---|---|---|
| `ebda0187d` | 2026-12-01 22:44 | `feat(meeting): 讨论会话持久化与会议独立实例部署`。新增 `deploy/meeting/docker-compose.yml`，标题为“会议记录（墨匣·回声）独立实例编排”；使用独立库 `WeKnoraMeeting`、独立 ASR 容器 `wk-meeting-asr`、独立数据卷 `wk-meeting-data`、端口 18081/18083，并配置 restart + healthcheck | 最初拆分对象是**回声**，不是会议室；动因是数据隔离、端口隔离、重启自愈、把手工容器纳入编排 |
| `8f8d87bb3` | 2026-12-01 23:41 | 整体回退上述提交，回退说明为空 | 独立库方案在 57 分钟后被放弃 |
| `d356c2a5d` | 2026-12-02 13:45 | `chore(meeting): 会议实例运行配置纳入版本管理`，只把配置、提示词模板、nginx 配置入库，保留运行时二进制/前端产物/词典忽略 | 恢复的是“配置可追溯”，不是独立编排 |
| 当前工作区 | 2026-12-02 | 根目录 `docker-compose.yml` 新增 `meeting-app` / `meeting-frontend`，未提交；注释已改为共用主库 `WeKnora`、共用 `data-files`、共用密钥、关闭 worker | 当前形态是第三次改写，没有提交记录和设计文档支撑 |

历史结论：

1. 最初拆分针对的是**回声**，今天这个实例主要承载的是**会议室**，名字与职责已经错位。
2. 独立库 `WeKnoraMeeting` 已被证明不可行或代价过高；当前实现明确改回主库，以避免“会议页看不到历史会议”。
3. 当前形态不是既定架构，只是未提交的运行配置。治理应把它当作“需要收口的事实”，不要当作“必须保留的设计”。
4. 因此本方案不做数据库迁移、不恢复独立库、不重命名已有路由和表。

### 1.4 当前问题清单

| ID | 类别 | 位置 | 问题 | 严重度 | 处置阶段 |
|---|---|---|---|---|---|
| N1 | 命名 | `meeting` 一词多义 | `MeetingConfig` 指会议室，`MeetingRecordingConfig` / `kind=meeting` / `WEKNORA_WORKBENCH_MEETINGS_ENABLED` 指回声 | 中 | 阶段 1 文档 + 阶段 3 重构 |
| D1 | 部署 | 镜像 | 主应用 `anydoc`，会议实例 `local`；漏带 anydoc 文件会把主应用降级 | 高 | 阶段 1 文档 + 阶段 2 决策 |
| D2 | 部署 | `deploy/meeting/runtime/html` | 会议前端是 2026-11-28 旧整包，仍含“会议记录”“生成方案”，没有“回声/回音壁” | 高 | 阶段 3 |
| D3 | 部署 | 80/18080 与 18083/18081 | 会议室双前端、双后端、同一数据库，排障无法判断请求走哪套 | 高 | 阶段 1 文档 + 阶段 3 |
| D4 | 部署 | `deploy/meeting/nginx.conf` | 缺少 `proxy_buffering off` / `proxy_http_version 1.1` / 长超时，SSE 可能延迟或断流 | 高 | 阶段 2 |
| D5 | 开关 | `docker-compose.yml` `meeting-app` | `WEKNORA_WORKBENCH_MEETINGS_ENABLED=true` 是死开关（墨匣总开关关闭） | 中 | 阶段 2 |
| D6 | 开关 | `config/config.yaml` 与 `.env` | 工作台开关双写且值不一致（`templates/journals/ai` 在 YAML 为 false、`.env` 为 true） | 中 | 阶段 3 |
| D7 | 配置 | `.env` | `APP_PORT` 重复定义（8080 与 18080），依赖“后者覆盖前者” | 低 | 阶段 3 |
| D8 | 挂载 | `D:/SOP` | 同一宿主机目录挂到 `/sop-workspaces` 与 `/config/data/sop-workspaces` 两个容器路径 | 中 | 阶段 3 |
| D9 | 挂载 | `meeting-app` | 挂载 `./migrations:/migrations`，但 `AUTO_MIGRATE=false` | 低 | 阶段 2 |
| D10 | 环境 | `meeting-app` | 未设置 `TZ`，与主应用 `Asia/Shanghai` 不一致 | 低 | 阶段 2 |
| D11 | 流 | `meeting-app` | 未设置 `STREAM_MANAGER_TYPE`，默认内存流；主应用为 redis | 低 | 阶段 3 |
| D12 | 配置 | 两份 `config.yaml` | `config/config.yaml` 与 `deploy/meeting/config/config.yaml` 长期并存，易漂移 | 中 | 阶段 1 文档 + 阶段 3 |
| D13 | 注释 | `docker-compose.yml` / override | 注释仍写“独立库 weknorameeting”“内置会议工作台”“会抢 meeting 队列”“会执行 SOP” | 中 | 阶段 1 |
| D14 | 启动依赖 | `.env` 与 profile | 回声开关默认开启，但 `asr-sidecar` 仅在 `meetings` profile 下 | 中 | 阶段 1 文档 + 阶段 3 |

---

## 2. 硬约束与执行纪律

| 约束 | 落地规则 |
|---|---|
| 不影响当前本地部署平台已有功能和数据 | 不执行 `docker compose up/restart/down`，不执行 `docker compose build/pull`，不执行 `nginx -s reload`，不修改数据库 |
| 不做数据库迁移 | 不碰 `migrations/`，不执行任何 SQL，不改表名、列名、索引 |
| 不改运行中容器的实际行为 | 所有 compose / env 改动只作为“下次重建时生效”的准备；本次不重建、不重启、不 reload |
| 每项必须可回退 | 每步只动一类文件；改动前做文件副本；回退用副本覆盖，不依赖 git 历史 |
| 禁止对未提交文件使用 git checkout | `docker-compose.yml` 的会议块本身未提交，`git checkout -- docker-compose.yml` 会丢失整块 |
| 验证只读 | 只用 `docker compose config`、`docker inspect`、`docker ps`、`curl`、`git diff`；不以“起服务”作为验证手段 |
| 一次只做一类 | 注释、文档、示例、脚本、compose 生效改动分开提交或分开打补丁，便于单独回退 |

---

## 3. 阶段划分总览

| 阶段 | 目标 | 是否影响运行 | 执行时机 | 主要产出 |
|---|---|---|---|---|
| 阶段 0 | 冻结基线，建立回退点 | 否 | 立即 | 补丁、文件副本、容器与配置快照 |
| 阶段 1 | 修正文档与注释事实，增加只读预检 | 否 | 立即 | 注释 diff、本文档、`.env.example` 注释、预检脚本 |
| 阶段 2 | 收口会议实例 compose 与会议前端反代 | 是（仅重建/ reload 时） | 维护窗口 | compose 补丁、`nginx.conf.next`、Makefile 目标 |
| 阶段 3 | 前端版本、入口收口、内部命名重构 | 是（发版时） | 下次前端发布 | 发版单、回滚包、命名规范落地 |
| 不做 | 数据库迁移、路由改名、恢复独立库 | — | — | 在本文档中明确记录 |

---

## 4. 阶段 0：冻结基线

目标：在改动任何文件之前，留下可回退、可对比的事实。

### 4.1 备份

| 动作 | 命令 | 说明 |
|---|---|---|
| 保存工作区差异 | `git diff > .tmp\deploy-baseline-20261202.patch` | 覆盖未提交的会议服务块 |
| 复制关键文件 | 把 `docker-compose.yml`、`docker-compose.override.yml`、`docker-compose.anydoc.yml`、`.env`、`frontend/nginx.conf`、`deploy/meeting/nginx.conf` 复制到 `.tmp\deploy-backup-20261202\` | `.env` 不在 git diff 中，必须单独复制 |
| 备份会议前端 | 复制 `deploy/meeting/runtime/html` 的目录清单与 `index.html` 时间戳 | 便于阶段 3 对比 |

### 4.2 快照

```powershell
docker ps --format '{{.ID}}|{{.Names}}|{{.Image}}|{{.CreatedAt}}'
docker compose -f docker-compose.yml -f docker-compose.override.yml -f docker-compose.anydoc.yml --profile meetings config --format json > .tmp\merged-baseline.json
```

```powershell
curl.exe -fsS http://localhost:18080/health
curl.exe -fsS http://localhost:18081/health
docker inspect WeKnora-asr --format '{{.State.Health.Status}}'
curl.exe -I http://localhost:18083/
```

> 注：`asr-sidecar` 只 `expose` 9000，不映射宿主机端口，因此 ASR 健康必须用 `docker inspect` 读取，不能用 `curl localhost:9000`。

### 4.3 回退

从 `.tmp\deploy-backup-20261202\` 覆盖回原文件；补丁可用 `git apply -R .tmp\deploy-baseline-20261202.patch` 反向应用。

### 4.4 验收

- 备份文件存在且可读。
- 容器 ID、镜像 tag、创建时间已记录。
- `merged-baseline.json` 可被 `ConvertFrom-Json` 解析。

---

## 5. 阶段 1：立即执行（零运行时影响）

### 5.1 修正 compose 注释与事实

**文件位置**

- `docker-compose.yml` 会议块，约 L1172–L1259
- `docker-compose.override.yml`，约 L43–L63

**具体改动（只动 `#` 注释，不动任何键值）**

| 位置 | 原文要点 | 改为 |
|---|---|---|
| L1172 | “独立编译的 wk-meeting 二进制（内置会议工作台），连接独立库 weknorameeting” | “独立编译的 wk-meeting 二进制；共用主库 WeKnora；墨匣/回声在本实例关闭，仅服务会议室” |
| L1176–L1179 | “会议实例会与主应用抢同一个 asynq meeting 队列，因此它必须能看到同一份音频……” | “本实例 worker 已关闭，不消费任何队列；共用 data-files 是为了让主应用转写时能读到同一份音频” |
| L1198 | “与主平台共用同一个业务库……避免会议页看不到历史会议” | 保留原意，补充一句“回声表 `meeting_recording_*` 同库，但归墨匣模块所有” |
| L1211–L1213 | “会议实例同样会执行 SOP 运行……” | “本实例会解密库里加密的模型/向量库凭证；worker 关闭，不执行 SOP 运行” |
| L1216 上方 | 无说明 | 增加“历史遗留死开关：墨匣总开关 `workbench.enabled=false` 时不生效，待维护窗口删除” |
| L1231–L1232 | “会议实例也会消费 meeting:transcribe 队列……” | “本实例不消费队列；共用卷是为了主应用转写时能读到同一份音频” |
| override L43–L46 | “会议实例也会抢占执行 SOP 节点……” | “本实例 worker 关闭，SOP 由主应用执行；挂载仅用于共享工作区” |

**影响面**：YAML 注释，Compose 解析结果不变。

**验证**

```powershell
docker compose -f docker-compose.yml -f docker-compose.override.yml -f docker-compose.anydoc.yml --profile meetings config --quiet
docker ps --format '{{.ID}}|{{.Names}}|{{.CreatedAt}}'
git diff --word-diff docker-compose.yml docker-compose.override.yml
```

通过标准：

- `config --quiet` 返回码为 0。
- `docker ps` 的容器 ID 与 `CreatedAt` 与阶段 0 完全一致。
- diff 中只出现以 `#` 开头的行。

**回退**：从 `.tmp\deploy-backup-20261202\` 覆盖回两个文件，禁止 `git checkout`。

---

### 5.2 本文档作为部署事实说明

**文件位置**：`docs/deployment/meeting-echo-governance.md`（本文件）。

**具体改动**：不需要额外新建 `meeting-instance.md`；本文档 §1 已承担容器映射、入口说明、历史沿革和词汇表职责。后续只需保持更新。

**影响面**：纯文档，不被构建、compose、Makefile 引用。

**验证**：人工 review；`git status --short` 只新增本文件。

**回退**：删除本文件。

---

### 5.3 补充 `.env.example` 说明

**文件位置**：`.env.example`

| 位置 | 改动 |
|---|---|
| 约 L683 `# WEKNORA_WORKBENCH_MEETINGS_ENABLED=false` 上方 | 增加：“该开关控制墨匣·回声，不控制会议室；会议室无独立门禁” |
| 约 L949–L968 ASR 段 | 增加：“`asr-sidecar` 属于 `meetings` profile，默认 `docker compose up -d` 不会启动；回声页可一键启动” |
| 约 L102 `APP_PORT=8080` 上方 | 增加：“本仓库实际 `.env` 存在重复定义，以最后出现的值为准（当前 18080）；生产部署请只保留一处” |

**影响面**：示例文件，不参与运行。

**验证**：`git diff .env.example` 只有注释行；`docker compose config` 无变化。

**回退**：从阶段 0 副本恢复。

---

### 5.4 新增只读预检脚本（可选，建议做）

**文件位置**：`scripts/deploy-preflight.ps1`

**脚本只做检查，不执行任何写操作。检查项：**

| 检查 | 判定 |
|---|---|
| 当前容器镜像 tag | `WeKnora-app` 应为 `anydoc`，`WeKnora-meeting` 应为 `local` |
| 容器 compose 来源 | 标签 `com.docker.compose.project.config_files` 是否包含 anydoc 文件 |
| 会议前端产物日期 | `deploy/meeting/runtime/html/index.html` 是否早于 `frontend/dist/index.html` |
| ASR 健康 | `docker inspect WeKnora-asr` 的 `.State.Health.Status` |
| 死开关 | `WeKnora-meeting` 是否存在 `WEKNORA_WORKBENCH_MEETINGS_ENABLED` 且 workbench 关闭 |
| 端口占用 | 80 / 18080 / 18081 / 18083 是否被预期容器占用 |

脚本骨架（实际落地时补齐错误处理）：

```powershell
# 只读预检：不执行 up/restart/reload/build
$app = docker inspect WeKnora-app | ConvertFrom-Json
$meeting = docker inspect WeKnora-meeting | ConvertFrom-Json
"app.image      = $($app[0].Config.Image)"
"meeting.image  = $($meeting[0].Config.Image)"
"app.configs    = $($app[0].Config.Labels.'com.docker.compose.project.config_files')"
"meeting.env    = $($meeting[0].Config.Env | Where-Object { $_ -like 'WEKNORA_WORKBENCH*' })"
```

**影响面**：新脚本不被 compose/Makefile 引用，不执行写操作。

**验证**：运行脚本，输出与人工检查一致；`Select-String` 确认脚本内没有 `docker (up|restart|stop|rm)`。

**回退**：删除脚本。

---

## 6. 阶段 2：维护窗口（准备补丁，不在本次生效）

> 本阶段的文件可以先改好并做 `config` 校验，但**不执行 `up -d`**。所有改动只在下次重建对应容器时生效。

### 6.1 会议实例 compose 收口

**文件位置**：`docker-compose.yml` `meeting-app` 块，约 L1172–L1242

**改动清单**

| 改动 | 原因 | 生效条件 |
|---|---|---|
| 增加 `TZ: Asia/Shanghai` | 与主应用一致，避免日志和本地时间差 8 小时 | 重建 `meeting-app` |
| 删除 `WEKNORA_WORKBENCH_MEETINGS_ENABLED: "true"` | 死开关，墨匣总开关关闭时不生效 | 重建 `meeting-app` |
| 删除 `- ./migrations:/migrations` | `AUTO_MIGRATE=false`，挂载无作用 | 重建 `meeting-app` |
| 可选：补 `healthcheck` | 与原独立编排一致，便于发现挂死；需确认镜像内有 `curl` | 重建 `meeting-app` |

参考片段：

```yaml
  meeting-app:
    environment:
      TZ: Asia/Shanghai
      # 删除 WEKNORA_WORKBENCH_MEETINGS_ENABLED
    volumes:
      - ./deploy/meeting/runtime:/app
      - ./deploy/meeting/config:/config
      # 删除 ./migrations:/migrations
```

**应用前验证（只读）**

```powershell
docker compose -f docker-compose.yml -f docker-compose.override.yml -f docker-compose.anydoc.yml --profile meetings config --format json > .tmp\merged-after.json
```

对比 `merged-baseline.json` 与 `merged-after.json`：只允许 `meeting-app` 的 `environment.TZ`、`environment.WEKNORA_WORKBENCH_MEETINGS_ENABLED`、`volumes` 发生变化；其他服务不得变化。

**窗口内执行**

```powershell
docker compose -f docker-compose.yml -f docker-compose.override.yml -f docker-compose.anydoc.yml --profile meetings up -d --no-deps meeting-app
```

**窗口后验证**

- `curl.exe -fsS http://localhost:18081/health` 返回 200。
- 从 80 入口创建会议室、发一条消息、确认 SSE 正常。
- 从 80 入口打开回声列表，确认转写历史仍可读。
- `docker logs WeKnora-meeting` 时间戳为 `+08:00`。
- 确认 `meeting-app` 没有出现 asynq worker 消费日志。

**回退**：恢复阶段 0 的 compose 副本，执行同一条 `up -d --no-deps meeting-app`。

---

### 6.2 会议前端 SSE 反代配置

**文件位置**：新增 `deploy/meeting/nginx.conf.next`（不挂载，不影响运行）

**改动**：在 `/api/` location 中补齐与主前端一致的配置：

```nginx
proxy_http_version 1.1;
proxy_set_header Connection "";
proxy_buffering off;
proxy_read_timeout 3600s;
proxy_send_timeout 3600s;
```

**验证（不碰运行中容器）**

```powershell
docker run --rm -v "${PWD}\deploy\meeting\nginx.conf.next:/etc/nginx/conf.d/default.conf:ro" nginx:alpine nginx -t
```

通过标准：`syntax is ok` / `test is successful`。

**窗口内生效**

1. 用 `nginx.conf.next` 覆盖 `deploy/meeting/nginx.conf`。
2. 执行 `docker exec WeKnora-meeting-ui nginx -s reload`。
3. 从 18083 打开会议室，观察消息是否即时到达。

**回退**：恢复旧 `deploy/meeting/nginx.conf`，再次 `nginx -s reload`。

---

### 6.3 固化启动命令

**文件位置**：`Makefile` 与本文档

新增一个只做提示、不自动执行的目标：

```make
up-meetings:
	@echo "docker compose -f docker-compose.yml -f docker-compose.override.yml -f docker-compose.anydoc.yml --profile meetings up -d"
```

**验证**：`make -n up-meetings` 只打印命令，不执行。

**回退**：删除该目标。

---

### 6.4 镜像 tag 决策（只做文档）

**文件位置**：本文档 §1.1、§1.4

**当前事实**：主应用 `weknora-app:anydoc`，会议实例 `weknora-app:local`。

**决策规则**

1. 在明确会议实例是否需要 anydoc 能力之前，任何 `up -d` 必须带 `docker-compose.anydoc.yml`。
2. 若未来统一镜像，先在临时端口启动一个新容器验证会议室与回声，再切换正式容器。
3. 切换前记录旧 tag，回退时直接改回旧 tag 并重建。

**本次不改 tag。**

**决策记录（2026-12-02，阶段 2 执行后）**

- 维持现状：主应用继续使用 `weknora-app:anydoc`，会议实例继续使用 `weknora-app:local`。
- 本阶段未修改任何镜像 tag；仅重建了 `meeting-app`，未重建主应用、前端、数据库、Redis。
- 任何后续 `up -d` 必须同时带三份 compose（含 `docker-compose.anydoc.yml`），或直接使用 `make up-meetings` 打印的规范命令。
- 若未来评估统一镜像：先在临时端口验证会议室与回声，再切换；回退时改回旧 tag 并重建对应服务。

**阶段 2 执行结果（2026-12-02）**

| 容器 | 镜像 | 结果 |
|---|---|---|
| `WeKnora-app` | `weknora-app:anydoc` | 未重建，ID `06a8970ee4c0` 不变 |
| `WeKnora-meeting` | `weknora-app:local` | 已重建，ID 变为 `e609c0013107` |
| `WeKnora-postgres` | `paradedb/paradedb:v0.25.11-pg17` | 未重建，ID `8003f90c7b3c` 不变 |
| `WeKnora-redis` | `redis:7.0-alpine` | 未重建，ID `fdfd57d9fdf0` 不变 |

---

## 7. 阶段 3：延后或不做

| ID | 项目 | 处理 | 原因 / 前置条件 |
|---|---|---|---|
| D2 | 重建或下线 `meeting-ui` | 已完成产物对齐（2026-12-02） | 18083 已替换为当前前端产物；采用挂载目录替换，容器未重建；是否下线 18083 仍待产品决策 |
| D3 | 会议室双入口收口 | 延后 | 需要产品决策“保留 18083 还是只保留 80”；下线前需确认无人依赖 18083 |
| D6 | 工作台开关双写 | 延后 | 需要决定唯一配置源；改动会影响主应用重启后的开关，需维护窗口 |
| D7 | `.env` `APP_PORT` 重复 | 延后 | 实际 `.env` 属于运行配置；改动前需确认没有其他脚本读取第一个值 |
| D8 | SOP 双路径统一 | 延后 | 需要同时重建主应用和会议实例，影响运行中的 SOP 工作区 |
| D11 | `STREAM_MANAGER_TYPE` 统一 | 延后 | 需要重建会议实例；只影响重启与多副本场景 |
| N1 | `meetingrecording` / `kind=meeting` / i18n key 改名 | 延后，批量内部重构 | 纯命名，但会触发构建发布；不能改路由和表 |
| — | 回收站/收藏/文件夹/关联文档排除 `kind=meeting` | 已完成（2026-12-02） | 前端查询统一带 `exclude_kind=meeting`，随本次前端发版生效 |
| — | “回声记录挂在会议容器上”文案 | 已完成（2026-12-02） | 6 个语言版本已改为“回声记录是墨匣内的独立条目”表述 |
| — | 路由 `/workbench/meeting-recordings` 改名 | **不做** | 破坏已有客户端兼容 |
| — | 数据库表 `meeting_recordings` 改名 | **不做** | 硬约束：不做数据库迁移 |
| — | 恢复独立库 `WeKnoraMeeting` | **不做** | 历史已证明会割裂历史会议数据 |
| — | 会议实例改用 `env_file: .env` | **不做（当前阶段）** | 会一次性引入大量新变量，行为变化面过大 |

### 阶段 3 执行记录（2026-12-02）

- 前端构建：`npm run build -- --config vite.config.local-build.ts`，同一份产物部署到 80 与 18083。
- 80：先用 `npm run deploy:docker` 热同步验证，再用 `frontend/Dockerfile.dist` 重建 `weknora-ui:local`，仅重建 `WeKnora-frontend`（ID `9de28b237f01` → `5785834556d3`）；`WeKnora-app`、Postgres、Redis 未重建。旧镜像保留为 `weknora-ui:pre-phase3`。
- 18083：替换 `deploy/meeting/runtime/html` 挂载目录，`WeKnora-meeting-ui` 未重建（ID `fcaa25503cf7`）。
- 工作台入口：`menu.ts` 读取 `index.html` 注入的 `__WEKNORA_WORKBENCH_DISABLED__`，18083 首屏隐藏墨匣/回声；`router/index.ts` 同步拦截 `/platform/workbench` 并重定向到知识库。
- 列表收口：`workbench.ts` 的收藏/回收站/文件夹查询统一带 `exclude_kind=meeting`；`doc-link.ts` 与 `AddDocsToFolderDialog.vue` 同步排除。
- 文案：6 个语言版本的 `targetLinkedDocNote` 改为“回声记录是墨匣内的独立条目”。
- 实测：80 侧边栏含墨匣，回声页 9 条记录正常，会议室正常；18083 侧边栏无墨匣/回声，会议室正常，直接访问 `/platform/workbench` 被重定向并提示“当前部署不支持此功能”。
- 回退：`.tmp\deploy-backup-phase3-20261202\`（前端源码、旧 `meeting/runtime/html`、容器快照）；80 回退时将 `weknora-ui:pre-phase3` 重新打回 `weknora-ui:local` 并重建 `frontend`。

---

## 8. 验证矩阵

| 改动类型 | 验证命令 | 通过标准 | 失败处理 |
|---|---|---|---|
| 注释 / 文档 / 示例 | `docker compose ... config --quiet`；`docker ps --format '{{.ID}}|{{.Names}}|{{.CreatedAt}}'`；`git diff --word-diff` | 配置解析成功；容器 ID/创建时间不变；diff 只有注释或文档 | 覆盖副本回退 |
| Compose 预备改动 | `docker compose ... config --format json` 前后对比 | 只有 `meeting-app` 的目标字段变化，其他服务不变 | 不执行 `up`，恢复副本 |
| Nginx 预备配置 | 一次性容器 `nginx -t` | 语法通过 | 删除 `.next` 文件 |
| 前端预备产物 | 构建到 `.tmp\dist`，对比 asset 清单 | 运行中容器无变化 | 删除 `.tmp\dist` |
| 整体健康 | 18080 / 18081 / 18083 的 HTTP 健康，以及 `WeKnora-asr` 的 `docker inspect` health；80 会议室/回声各一次 | 全部正常 | 按阶段回退 |

---

## 9. 回退手册

### 9.1 通用原则

1. 每次改动前先复制原文件到 `.tmp\deploy-backup-20261202\`。
2. 回退时用副本覆盖，不用 `git checkout`，尤其是 `docker-compose.yml`。
3. 回退后重新执行 `docker compose ... config --quiet`，确认配置可解析。
4. 记录回退前后的容器 ID 与镜像 tag。

### 9.2 分阶段回退

| 阶段 | 回退动作 |
|---|---|
| 阶段 1 | 覆盖 compose / `.env.example` 副本；删除新增脚本与文档 |
| 阶段 2 compose | 覆盖 `docker-compose.yml` 副本，执行 `up -d --no-deps meeting-app` |
| 阶段 2 nginx | 覆盖 `deploy/meeting/nginx.conf` 副本，执行 `nginx -s reload` |
| 阶段 3 前端 | 切回旧 `runtime/html` 或旧前端镜像 tag，重建 `meeting-frontend` |

### 9.3 误重建后的应急

如果误执行了 `up -d` 导致主应用从 `anydoc` 变成 `local`：

1. 立即记录当前容器镜像 tag。
2. 用阶段 0 备份的 compose 文件恢复。
3. 使用三份 compose + `--profile meetings` 重新 `up -d --no-deps app`。
4. 校验 `WeKnora-app` 镜像为 `weknora-app:anydoc`，并执行 `curl 18080/health`。

---

## 10. 验收标准

### 10.1 阶段 0

- 补丁、文件副本、容器快照、配置快照全部存在。
- 备份可被人工恢复。

### 10.2 阶段 1

- `docker ps` 的容器 ID 与 `CreatedAt` 与基线完全一致。
- `docker compose config --format json` 的解析结果与基线一致（注释不参与解析）。
- `git diff` 只包含注释、`.env.example` 注释、新增文档、新增只读脚本。
- 18080 / 18081 / 18083 的 HTTP 健康与 `WeKnora-asr` 的 `docker inspect` health 与基线一致。

### 10.3 阶段 2

- 只重建 `meeting-app`（以及必要时 reload `meeting-ui`），主应用与前端容器 ID 不变。
- 会议室从 80 入口可正常创建、发言、SSE 实时到达。
- 回声从 80 入口可正常打开历史记录，转写不受影响。
- `meeting-app` 日志时区为 `+08:00`。
- 回退演练成功：恢复副本后服务恢复正常。

### 10.4 阶段 3

- 会议室入口策略明确（保留双入口或收敛为单入口）。
- 前端发布包具备回滚版本。
- 所有命名改动不涉及路由、表名、数据库迁移。

---

## 11. 附录

### 11.1 词汇表

| 词 | 含义 | 不要混用 |
|---|---|---|
| 会议室 / meeting room | 多智能体实时讨论室，顶栏一级入口，`/api/v1/meetings` | 不要用它指回声 |
| 回声 / echo / recording | 墨匣内的录音转写与回音壁，`/api/v1/workbench/meeting-recordings` | 不要用它指会议室 |
| 会议实例 / meeting-app | `WeKnora-meeting` 容器，当前配置上只服务会议室 | 不要理解为“回声后端” |
| 墨匣 / workbench | 文档、事项、回声、洞察等个人工作台 | — |
| `kind=meeting` | 墨匣中回声的容器条目类型 | 不是会议室实体 |

### 11.2 关键命令

```powershell
# 合并配置（只读）
docker compose -f docker-compose.yml -f docker-compose.override.yml -f docker-compose.anydoc.yml --profile meetings config --format json

# 容器事实
docker ps --format '{{.ID}}|{{.Names}}|{{.Image}}|{{.CreatedAt}}'

# 健康检查
curl.exe -fsS http://localhost:18080/health
curl.exe -fsS http://localhost:18081/health
docker inspect WeKnora-asr --format '{{.State.Health.Status}}'
```

### 11.3 历史证据

```powershell
git log -1 --format='%H%n%ad%n%B' --date=iso ebda0187d
git log -1 --format='%H%n%ad%n%B' --date=iso 8f8d87bb3
git log -1 --format='%H%n%ad%n%B' --date=iso d356c2a5d
git show ebda0187d:deploy/meeting/docker-compose.yml
git blame -L 1172,1260 --date=short docker-compose.yml
```

### 11.4 风险登记

| 风险 | 触发条件 | 影响 | 缓解 |
|---|---|---|---|
| 误用 `git checkout` 回退 compose | 未提交的会议块被覆盖 | 丢失 `meeting-app` / `meeting-frontend` 定义 | 只用文件副本回退；先做阶段 0 备份 |
| 漏带 anydoc 文件执行 `up -d` | 只使用 base + override | 主应用降级为 `weknora-app:local` | 固化三文件命令；预检脚本检查镜像 tag |
| 旧会议前端与新后端不兼容 | 18083 继续使用 11-28 产物 | 会议室功能缺失或报错 | 阶段 3 重建或下线；当前先在 80 使用 |
| SSE 在 18083 被缓冲 | 会议前端 nginx 未关 buffering | 消息延迟、长连接断开 | 阶段 2 补 `proxy_buffering off` |
| 回声开启但 ASR 未启动 | 默认 `up -d` 不带 profile | 转写失败 `engine_unavailable` | 文档说明；回声页一键启动；启动命令带 `--profile meetings` |
