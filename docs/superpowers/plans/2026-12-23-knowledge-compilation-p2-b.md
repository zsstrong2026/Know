# 知识编译 P2-B（组织共享与 Skill 自动安装）Implementation Plan & 验证记录

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)（P2：组织共享配置、Skill 自动安装到沙箱配置）
> 前置阶段：[P2-A 实施计划](./2026-12-23-knowledge-compilation-p2-a.md)

**Goal:** 落地编译空间的组织共享（跨工作区只读查看已发布资产）与编译轻量 Skill 自动安装到沙箱配置（复用现有技能镜像安装链路，失败保持原镜像快照可回退）。

**Architecture:** 新增 `compile_space_shares` 表记录空间到协作组织的只读共享；读取路径通过「先本工作区、再组织共享」解析可读空间 / 资产，共享场景仅暴露 `published` 资产并跳过草稿与写操作；Skill 安装通过编译模块的 `SkillInstaller` 窄接口复用 `TenantSkillService.InstallCatalogToConfigs`（与技能目录注册器同一容器适配器），逐沙箱返回启动结果与失败原因，安装管线本身在失败时不会切换镜像指针。

---

## 任务清单

- [x] **Task1 迁移与类型**
  - 迁移：`migrations/versioned/000214_compile_p2b.*`、`migrations/sqlite/000111_compile_p2b.*`，新增 `compile_space_shares` 表；SQLite 迁移测试升至 111 并补充表名断言。
  - 类型：`CompileSpaceShare` / `CompileSpaceShareInfo` / `CompileSpaceShareAccess`、共享与安装请求 / 响应类型、`CompileSpace` 只读共享展示字段（`gorm:"-"`）；审计动作 `compile.space_shared`、`compile.space_unshared`、`compile.skill_installed`。
- [x] **Task2 组织共享服务与仓储**
  - 仓储 `compile_share.go`：共享记录 CRUD、按空间列出共享、基于组织成员关系的共享访问查询（按空间 / 按资产），要求共享来源租户仍为组织成员，排除调用者自有空间。
  - 服务 `sharing.go`：`ListSpaceShares` / `ShareSpace` / `RemoveSpaceShare`（仅工作区可见空间可共享、固定只读 viewer、调用方租户需为组织 editor+）；`resolveSpaceRead` / `requireAssetRead` 解析只读共享访问，共享空间资产仅暴露已发布版本。
  - 读取链路接入共享：`ListSpaces`（合并共享空间）、`GetSpace`、`ListSources`、`ListAssets`、`GetAsset`、`ListRevisions`、`ListEntities`、`ListRelations`、`GetAssetGraph`、`GetQualityReport`、`ExportAsset`、`QueryAsset`、`ListPublishedAssets`；所有写接口保持仅所属工作区可用。
  - `checkAssetSourceAccess` 增加所属工作区与共享发布态校验（源知识库需属于空间所属工作区，仍校验可见性与 API Key KB 范围）。
- [x] **Task3 Skill 自动安装**
  - `SkillInstaller` 窄接口 + `Service.InstallSkill`：校验 Skill / 空间 / 资产归属与目录注册，规范化沙箱配置列表，调用安装链路并汇总 `installs` / `errors` / `started` / `failed`；存在失败时返回 `success=false` 与回退说明（未启动沙箱保持原镜像快照）。
  - 容器适配器 `compileSkillRegistrar` 实现 `InstallCatalogToConfigs`，并在容器 Invoke 中注入 Skill 安装器与组织目录。
  - 路由：`POST /api/v1/compile/skills/:skill_id/install`（Admin）；组织共享路由：`GET/POST /api/v1/compile/spaces/:id/shares`、`DELETE /api/v1/compile/spaces/:id/shares/:share_id`（Owner）。
- [x] **Task4 前端**
  - 新增 `CompileShareDrawer.vue`：查看 / 新增 / 取消空间的组织共享，展示权限与共享时间，按组织内角色过滤可共享组织。
  - `CompileSpaceView.vue`：工作区空间可打开组织共享抽屉；共享接收方空间显示「组织共享 · 组织名 · 只读」并隐藏编排、引用知识编辑、自动通过、发布 / 下线 / 编辑 / 审阅 / 删除、Skill 面板等写入口。
  - `CompileSpaces.vue`：共享空间卡片展示「组织共享 · 组织名」徽标。
  - `CompileSkillPanel.vue`：新增「安装到沙箱」展开区，选择沙箱配置 / 本机目标并展示启动结果、失败原因与回退说明。
  - `AssetList.vue` / `InstanceReviewTable.vue` 新增只读模式隐藏写操作。
- [x] **Task5 测试与验证**

## 关键文件

- 迁移：`migrations/versioned/000214_compile_p2b.*`、`migrations/sqlite/000111_compile_p2b.*`
- 后端：`internal/types/compile.go`、`internal/types/audit_log.go`、`internal/types/interfaces/compile.go`、`internal/application/repository/compile_share.go`、`internal/application/repository/compile_space.go`、`internal/application/service/compile/{sharing,skill,service,review,graph,quality,export,query}.go`、`internal/handler/compile.go`、`internal/router/routes_compile.go`、`internal/container/{compile_skill.go,container.go}`
- 测试：`internal/application/service/compile/p2b_test.go`
- 前端：`frontend/src/views/compile/components/{CompileShareDrawer,CompileSkillPanel,AssetList,InstanceReviewTable}.vue`、`frontend/src/views/compile/{CompileSpaces,CompileSpaceView}.vue`、`frontend/src/api/compile/*`

## 验证记录

### 单元测试

- `go test ./internal/application/service/compile/...`：通过（组织共享生命周期与权限守卫、共享空间只读访问与草稿过滤、Skill 安装成功 / 部分失败 / 全部失败回退 / 目录层错误）。
- `go test ./internal/handler/ ./internal/router/ ./internal/types/...`：通过。
- `go test ./internal/database/ -run "TestSQLiteMigrationsCreateVersionedSchema|TestSQLiteMigrationsRollbackProjectNotes"`：通过（SQLite 迁移版本 111，含 `compile_space_shares`）。
- `go test ./internal/agent/tools/ -run "TestCompile|TestAvailableToolDefinitionsDeclareModelHandlePolicies"`、`go test ./internal/mcpserver/ -run "Compile|Catalog|Tools"`：通过。
- 前端：`npm run type-check` 无 compile 相关报错（仅既有 workbench 报错）。

### Lite 端到端验证（Docker + SQLite）

1. **迁移**：启动日志 `Current migration version: 110` → `Database migrated from version 110 to 111`。
2. **组织共享配置**：创建组织并邀请第二工作区（tenant 10001，viewer），`POST /compile/spaces/:id/shares` 返回共享记录（`permission=viewer`、组织名与空间名）；列表接口返回 1 条共享；私有空间、非 viewer 权限、非 editor+ 组织成员、未知组织均在单测中拒绝。
3. **接收方只读访问**（第二工作区独立 Token）：
   - `GET /compile/spaces` 返回共享空间（`shared=true`、`organization_name`、`permission=viewer`、`source_tenant_id=10000`）；`GET /compile/spaces/:id` 返回同一只读元信息；引用知识可只读列出（2 条）。
   - `GET /compile/spaces/:id/assets` 仅返回已发布资产（3 个）；打开已发布资产、查询实例（total=10，分页 2 条）与质量报告（entities=10 / relations=10）成功。
   - 仅含草稿 Schema 的共享空间对接收方返回 0 个资产，直接访问草稿资产返回 404。
   - 写入口与共享管理均被拒绝：接收方 `POST /compile/spaces/:id/runs` → 404、`GET /compile/spaces/:id/shares` → 404。
4. **编译 Skill 安装**：
   - 为已发布图谱资产生成轻量 Skill（`compile-74adbb9d`，catalog `36b55631-...`）。
   - 不存在的沙箱配置：`POST /compile/skills/:id/install` 返回 `success=false`、`failed=["missing-config: sandbox config not found"]` 与回退说明「未启动的沙箱保持原有镜像快照，不会切换到未完成安装的版本，可修复后重试。」，验证失败可回退语义。

### 尚未覆盖

- Lite E2E 环境关闭了沙箱（`WEKNORA_SANDBOX_MODE=disabled`），本机目标 `host` 也返回「sandbox config not found」，因此未在 Lite 中完成真实沙箱镜像快照安装与「Agent 在沙箱内使用 Skill」的端到端验证；`InstallCatalogToConfigs` 安装成功与快照切换由既有技能服务单测覆盖，编译侧成功 / 失败结果映射由 `p2b_test.go` 覆盖。
- 前端页面未做浏览器级点击验证（仅类型检查与接口级验证）。
- P2-C（Neo4j / GraphRAG 联动、Wiki 输入与语义检索）待后续阶段实施。
