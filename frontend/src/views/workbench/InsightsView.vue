<template>
  <!-- 洞察：主题洞察 + 自我洞悉。视觉与 docs/design/insight-module-prototype.html 对齐 -->
  <div class="ins" :class="{ 'wb-paper': screen === 'home' }">
    <!-- 主题洞察 / 自我洞悉 / 个性探索 切换收进工作台顶栏（面包屑右侧），与其他模块的动作位一致 -->
    <Teleport v-if="screen === 'home' && topbarReady" to="[data-workbench-topbar-acts]">
      <div class="ins-mode" role="group" aria-label="洞察视图">
        <button :class="{ on: mode === 'topics' }" @click="setMode('topics')">主题洞察</button>
        <button :class="{ on: mode === 'self' }" @click="setMode('self')">
          <t-icon name="chart-analytics" size="13px" />自我洞悉<span class="ins-dot" />
        </button>
        <button :class="{ on: mode === 'explore' }" @click="setMode('explore')">
          <t-icon name="star" size="13px" />个性探索<span class="ins-dot" />
        </button>
      </div>
    </Teleport>

    <!-- 容器查询边界：container-type 会让 fixed 弹窗改以本层为包含块，
         因此只包裹页面主体，弹窗留在外层保持全屏遮罩 -->
    <div class="ins-canvas">
    <!-- 开篇简报：主题洞察与自我洞悉各有自己的简报（个性探索有自己的简报，不重复渲染） -->
    <section v-if="screen === 'home' && mode === 'topics'" class="brief">
      <div>
        <div class="eyebrow">
          <span class="pulse" />
          <span>INSIGHTS · SELF AUDIT</span>
          <span class="eyebrow-date">{{ todayLabel }}</span>
        </div>
        <h1>你的文档里，有 <em>{{ insightStats.themes }}</em> 条反复出现的线索</h1>
        <p class="brief-sub">
          洞察从可分析文档里抽取证据，把「你怎么判断、怎么取舍、卡在哪里」写成可追溯的报告。
          报告是不可变快照，每条结论都能回到原句；所有分析仅你本人可见。
        </p>
        <div class="chips">
          <span class="chip"><i />主题 {{ insightStats.themes }}</span>
          <span class="chip"><i />报告 {{ insightStats.reports }} 份</span>
          <span class="chip"><i />我的主题 {{ insightStats.custom }}</span>
          <span class="chip chip--ghost">管理员不可读 · 不进入团队统计</span>
        </div>
      </div>
      <div class="stats">
        <div class="stat stat--all is-on">
          <span class="stat-k s-today"><i />洞察主题</span>
          <span class="stat-v">{{ insightStats.themes }}<small>个</small></span>
        </div>
        <div class="stat">
          <span class="stat-k s-week"><i />已生成报告</span>
          <span class="stat-v">{{ insightStats.reports }}<small>份</small></span>
        </div>
        <div class="stat">
          <span class="stat-k s-pending"><i />我的主题</span>
          <span class="stat-v">{{ insightStats.custom }}<small>个</small></span>
        </div>
        <div class="stat">
          <span class="stat-k s-star"><i />运行中</span>
          <span class="stat-v">{{ insightStats.running }}<small>个</small></span>
        </div>
      </div>
    </section>

    <!-- 自我洞悉首页简报：历史版本统计 -->
    <section v-else-if="screen === 'home' && mode === 'self'" class="brief">
      <div>
        <div class="eyebrow">
          <span class="pulse" />
          <span>INSIGHTS · SELF AUDIT</span>
          <span class="eyebrow-date">{{ todayLabel }}</span>
        </div>
        <h1>你的自我说明书，已留下 <em>{{ selfVersions.length }}</em> 个版本</h1>
        <p class="brief-sub">
          每次生成都会保存为<strong>不可变快照</strong>，记录当时的主题报告、文档范围与结论；点击任意版本可回看全文，并与上一版对照变化。
          历史版本仅你本人可见，管理员不可读，也不进入团队统计。
        </p>
        <div class="chips">
          <span class="chip"><i />历史版本 {{ selfVersions.length }} 个</span>
          <span class="chip"><i />最新 {{ selfLatest ? formatTime(selfLatest.created_at) : '—' }}</span>
          <span class="chip"><i />最新覆盖 {{ selfLatest ? `${selfLatest.evidenced} / ${selfLatest.total}` : '—' }} 维度</span>
          <span class="chip chip--ghost">管理员不可读 · 不进入团队统计</span>
        </div>
      </div>
      <div class="stats">
        <div class="stat stat--all is-on">
          <span class="stat-k s-today"><i />历史版本</span>
          <span class="stat-v">{{ selfVersions.length }}<small>个</small></span>
        </div>
        <div class="stat">
          <span class="stat-k s-week"><i />最新版本</span>
          <span class="stat-v stat-v--version">{{ selfLatest ? `第 ${selfLatest.version_no}` : '—' }}<small v-if="selfLatest">版</small></span>
        </div>
        <div class="stat">
          <span class="stat-k s-pending"><i />维度覆盖</span>
          <span class="stat-v">{{ selfLatest ? selfLatest.evidenced : '—' }}<small>/ {{ selfLatest?.total || 24 }}</small></span>
        </div>
        <div class="stat">
          <span class="stat-k s-star"><i />覆盖文档</span>
          <span class="stat-v">{{ selfLatest ? selfLatest.docs : '—' }}<small>篇</small></span>
        </div>
      </div>
    </section>

    <!-- 工具条：主题洞察 -->
    <div v-if="screen === 'home' && mode === 'topics'" class="ins-toolbar">
      <label class="ins-search">
        <t-icon name="search" size="13px" />
        <input v-model="keyword" type="search" placeholder="搜索主题、结论或证据…" />
      </label>
      <select v-model="themeScope" class="ins-pill ins-select" aria-label="主题范围">
        <option value="all">全部主题</option>
        <option value="builtin">内置主题</option>
        <option value="custom">我的主题</option>
      </select>
      <select v-model.number="recentWindow" class="ins-pill ins-select" aria-label="运行时间">
        <option :value="0">全部时间</option>
        <option :value="30">近 30 天</option>
        <option :value="90">近 90 天</option>
      </select>
      <button
        type="button"
        class="ins-pill"
        :class="{ 'is-on': positiveOnly }"
        @click="positiveOnly = !positiveOnly"
      >
        仅看有报告
      </button>
      <span class="ins-sep" />
      <button type="button" class="ins-pill" @click="openRuns">运行记录</button>
      <span class="spacer" />
      <span class="ins-meta">共 {{ store.themes.length }} 个主题</span>
      <button class="ins-btn primary" @click="openNewTheme">
        <t-icon name="add" size="13px" />新建主题
      </button>
    </div>

    <!-- 工具条：自我洞悉历史版本 -->
    <div v-else-if="screen === 'home' && mode === 'self'" class="ins-toolbar">
      <label class="ins-search">
        <t-icon name="search" size="13px" />
        <input v-model="selfKeyword" type="search" placeholder="搜索版本摘要、变化或关键词…" />
      </label>
      <button
        type="button"
        class="ins-pill"
        :class="{ 'is-on': selfOnlyChanged }"
        @click="selfOnlyChanged = !selfOnlyChanged"
      >
        仅看有变化的版本
      </button>
      <span class="spacer" />
      <span class="ins-meta">共 {{ selfVersions.length }} 个版本</span>
      <span class="ins-gate" :class="{ warn: !selfGateOk }">
        <t-icon :name="selfGateOk ? 'check' : 'error-circle'" size="13px" />
        生成条件 {{ self?.gate.completed ?? 0 }} / {{ self?.gate.required ?? 6 }} 已完成
      </span>
      <button
        class="ins-btn primary"
        :disabled="!selfGateOk || selfGenerating"
        @click="regenerateSelf"
      >
        <t-icon name="chart-analytics" size="13px" />{{ selfGenerating ? '生成中…' : '生成新版本' }}
      </button>
    </div>

    <!-- 子屏（运行 / 证据 / 报告）才显示返回顶栏；个性探索在 home 层自带完整页面，不能用 v-else 兜底 -->
    <header
      v-if="screen !== 'home' && screen !== 'self-version' && screen !== 'self-change'"
      class="ins-topbar"
      :class="{ compact: screen === 'report' }"
    >
      <div class="ins-topbar-main">
        <div class="ins-title-row">
          <button class="ins-icon-btn" @click="backHome"><t-icon name="chevron-left" size="16px" /></button>
          <h1 v-if="screen !== 'report'">{{ topbarTitle }}</h1>
          <div v-else class="crumb">洞察 / <b>{{ reportThemeName }}</b> / 报告</div>
        </div>
        <p v-if="screen !== 'report'" class="ins-sub">{{ topbarSub }}</p>
      </div>
      <div class="ins-topbar-actions">
        <template v-if="screen === 'run'">
          <button class="ins-btn ghost danger" @click="stopRun">终止运行</button>
        </template>
        <template v-else-if="screen === 'evidence'">
          <span class="ins-tag outline"><t-icon name="lock-on" size="11px" />仅你可见</span>
        </template>
        <template v-else-if="screen === 'report'">
          <button class="ins-btn small" :disabled="savingDoc" @click="saveReportAsDoc">
            <t-icon name="file-add" size="12px" />{{ savingDoc ? '保存中…' : '存为文档' }}
          </button>
          <button class="ins-btn small" @click="exportReportMarkdown">
            <t-icon name="download" size="12px" />导出 .md
          </button>
          <button class="ins-btn small" @click="printReportMarkdown">
            <t-icon name="print" size="12px" />打印 / PDF
          </button>
          <button class="ins-btn small" @click="copyReportMarkdown">
            <t-icon name="file" size="12px" />复制 Markdown
          </button>
        </template>
      </div>
    </header>

    <!-- ===== 主题洞察首页 ===== -->
    <div v-if="mode === 'topics' && screen === 'home'" class="home-grid">
      <aside class="theme-pane">
        <div class="pane-head"><span>主题清单</span><span>{{ store.themes.length }}</span></div>
        <div class="theme-scroll">
          <div class="list-label"><span>内置主题</span><span>{{ builtinThemes.length }}</span></div>
          <button
            v-for="t in builtinThemes"
            :key="t.id"
            class="theme-item"
            :class="{ 'is-active': t.id === store.selectedId }"
            :title="t.description"
            @click="store.selectTheme(t.id)"
          >
            <span class="theme-glyph"><t-icon :name="glyphIcon(t.glyph)" size="13px" /></span>
            <span class="theme-copy">
              <span class="theme-name">
                {{ t.name }}
                <span v-if="t.sensitive" class="ins-tag amber tiny">敏感</span>
              </span>
              <span class="theme-desc">{{ t.description }}</span>
              <span class="theme-meta">
                <span class="dot" :class="{ run: t.running }" />
                {{ themeMeta(t) }}
              </span>
            </span>
          </button>
          <div class="list-label"><span>我的主题</span><span>{{ customThemes.length }}</span></div>
          <button
            v-for="t in customThemes"
            :key="t.id"
            class="theme-item"
            :class="{ 'is-active': t.id === store.selectedId }"
            :title="t.description"
            @click="store.selectTheme(t.id)"
          >
            <span class="theme-glyph"><t-icon :name="glyphIcon(t.glyph)" size="13px" /></span>
            <span class="theme-copy">
              <span class="theme-name">{{ t.name }}</span>
              <span class="theme-desc">{{ t.description }}</span>
              <span class="theme-meta">
                <span class="dot" :class="{ run: t.running }" />
                {{ themeMeta(t) }}
              </span>
            </span>
          </button>
          <div v-if="!store.themes.length" class="empty-box">
            <b>还没有洞察主题</b>点击右上角「新建主题」，用一句话让 AI 生成草稿，或参考内置模板。
          </div>
        </div>
      </aside>

      <div class="detail-pane">
        <div v-if="selected" class="detail-inner">
          <div class="detail-head">
            <div>
              <div class="detail-title">
                <h2>{{ selected.name }}</h2>
                <span class="ins-tag" :class="selected.builtin ? 'green' : 'outline'">
                  {{ selected.builtin ? '内置模板' : '自定义主题' }}
                </span>
                <span v-if="selected.sensitive" class="ins-tag amber">敏感</span>
              </div>
              <p class="detail-desc">{{ selected.description }}</p>
            </div>
            <div class="detail-actions">
              <button class="ins-btn ghost" @click="openEditTheme">
                <t-icon name="edit" size="12px" />编辑主题
              </button>
              <button class="ins-btn primary" @click="startFlow">
                {{ selected.report_count ? '再次分析' : '开始分析' }}
              </button>
            </div>
          </div>

          <div class="meta-strip">
            <div><span>分析维度</span><b>{{ selected.dimensions.length }} 个</b></div>
            <div><span>覆盖文档</span><b>{{ store.docCount }} 篇</b></div>
            <div><span>引用证据</span><b>{{ themeEvidenceCount }} 条</b></div>
            <div><span>上次运行</span><b>{{ relativeTime(selected.last_run_at) }}</b></div>
          </div>

          <div class="scope-card">
            <t-icon name="book" size="16px" />
            <div class="scope-main">
              <b>工作知识库 · {{ scopeLabel }}</b>
              <p>{{ store.docCount }} 篇 · 范围只影响本次分析，体检与运行使用同一口径</p>
            </div>
            <button class="ins-btn small" @click="openScope">调整范围</button>
          </div>

          <div v-if="selected.running" class="stale-bar">
            <t-icon name="time" size="14px" />
            <span>
              这个主题有一次分析还没结束（可能停在证据确认），关闭页面不会中断后台任务。
            </span>
            <button class="ins-btn small primary" @click="resumeCurrentThemeRun">回到过程页</button>
          </div>

          <div v-if="selected.updated_docs" class="stale-bar">
            <t-icon name="history" size="14px" />
            <span>
              上次报告后有 <b>{{ selected.updated_docs }}</b> 篇文档更新，新内容可能没进入上一份报告。
            </span>
            <button class="ins-btn small" @click="startFlow">纳入新内容</button>
          </div>

          <div class="section-title">分析维度<span class="right">主题只讲口径，不评分</span></div>
          <div class="dimgrid">
            <div v-for="d in selected.dimensions" :key="d.name" class="dimcard">
              <b>{{ d.name }}<em class="dimscale">{{ d.scale }}</em></b>
              <span>{{ d.criteria }}</span>
            </div>
          </div>

          <div class="section-title">
            报告记录 <span class="count">{{ store.reports.length }}</span>
            <span class="right">报告为不可变快照 · 正文在二级页查看</span>
          </div>
          <div v-if="store.reports.length" class="reps">
            <div v-for="(r, i) in store.reports" :key="r.id" class="report-row" @click="openReport(r.id)">
              <span class="date">{{ shortDate(r.created_at) }}</span>
              <span class="name">
                {{ r.title || `${selected.name}洞察报告` }}
                <span v-if="i === 0" class="ins-tag amber tiny">最新</span>
              </span>
              <span class="facts">{{ r.docs_covered }} 篇 · {{ r.evidence_count }} 条证据</span>
              <span class="open">查看 →</span>
            </div>
          </div>
          <div v-else class="empty-box">
            <b>还没有运行过这个主题</b>建议先跑一次小样（最近 20 篇），确认分析口径后再全量。
          </div>

          <div class="privacy-note">
            <t-icon name="lock-on" size="13px" />
            <span>洞察仅你本人可见：报告、证据集与运行记录管理员不可读，也不进入团队统计。删除运行会同时删除它的证据集。</span>
          </div>
        </div>
        <div v-else class="detail-inner empty-box">
          <b>选择一个主题</b>左侧内置了思维模式、价值观、思维陷阱、价值澄清、MBTI 与主要矛盾。
        </div>
      </div>
    </div>

    <!-- ===== 运行中 ===== -->
    <div v-else-if="screen === 'run'" class="run-body">
      <div class="run-main">
        <div class="stepper">
          <div class="step" :class="{ done: stepIndex >= 2 }">
            <span class="num"><t-icon v-if="stepIndex > 1" name="check" size="11px" /><template v-else>1</template></span>素材体检
          </div>
          <div class="step-line" :class="{ done: stepIndex > 1 }" />
          <div class="step" :class="{ done: stepIndex >= 3, active: stepIndex === 2 }">
            <span class="num"><t-icon v-if="stepIndex > 2" name="check" size="11px" /><template v-else>2</template></span>证据抽取
          </div>
          <div class="step-line" :class="{ done: stepIndex > 2 }" />
          <div class="step" :class="{ done: stepIndex >= 4, active: stepIndex === 3 }">
            <span class="num"><t-icon v-if="stepIndex > 3" name="check" size="11px" /><template v-else>3</template></span>证据确认
          </div>
          <div class="step-line" :class="{ done: stepIndex >= 4 }" />
          <div class="step" :class="{ active: stepIndex === 4 }">
            <span class="num">4</span>生成报告
          </div>
        </div>

        <div class="run-card">
          <div class="run-card-head">
            <b>{{ runStageLabel }}</b>
            <span>{{ run?.progress ?? 0 }}%</span>
          </div>
          <div class="bar"><i :style="{ width: `${run?.progress ?? 0}%` }" /></div>
          <div class="run-stats">
            <span>已处理 <b>{{ run?.docs_processed ?? 0 }}</b>/{{ run?.docs_total ?? 0 }} 篇</span>
            <span>证据 <b>{{ run?.evidence_count ?? 0 }}</b> 条</span>
            <span>{{ run?.status === 'failed' ? '已失败' : run?.status === 'cancelled' ? '已终止' : '后台任务执行中' }}</span>
          </div>
          <div class="log">
            <div><span class="t">状态</span>{{ run?.message || '正在准备…' }}</div>
            <div v-if="run?.error" style="color: var(--sop-red)"><span class="t">错误</span>{{ run.error }}</div>
          </div>
        </div>
      </div>
      <div class="run-aside">
        <div class="tip-card">
          <b>为什么先跑阶段一</b>
          逐篇抽取只做「找证据」，不做判断。跑完你会先看到证据集，可以剔除噪声文档或误判条目，再进入归并生成。
        </div>
        <div class="tip-card">
          <b>只读一次的素材</b>
          本次范围：工作知识库{{ scopeLabel }} · {{ checkup?.analyzable ?? run?.docs_total ?? 0 }} 篇可分析；已排除
          {{ excludedDocs }} 篇（空 {{ checkup?.empty ?? 0 }} / 过短 {{ checkup?.too_short ?? 0 }} / 纯附件
          {{ checkup?.attachment ?? 0 }} / 重复 {{ checkup?.duplicate ?? 0 }}）。
        </div>
      </div>
    </div>

    <!-- ===== 证据集 ===== -->
    <div v-else-if="screen === 'evidence'" class="evidence-page">
      <div class="evidence-toolbar">
        <button class="chip" :class="{ on: evidenceDim === '' }" @click="evidenceDim = ''">
          全部 <span class="n">{{ store.evidence.length }}</span>
        </button>
        <button
          v-for="d in evidenceDims"
          :key="d"
          class="chip"
          :class="{ on: evidenceDim === d }"
          @click="evidenceDim = d"
        >
          {{ d }}
          <span class="n">{{ evidenceDimCounts[d] ?? 0 }}</span>
        </button>
        <button class="chip" :class="{ on: onlyInference }" @click="onlyInference = !onlyInference">
          仅看推断 <span class="n">{{ inferenceCount }}</span>
        </button>
        <div style="flex: 1" />
        <div class="search table-search">
          <t-icon name="search" size="13px" />
          <input v-model="evidenceKeyword" placeholder="搜索证据或文档" />
        </div>
      </div>
      <div class="evidence-wrap">
        <table class="ev">
          <thead>
            <tr>
              <th style="width: 34px" />
              <th style="width: 42%">证据摘录</th>
              <th style="width: 96px">维度</th>
              <th style="width: 30%">来源</th>
              <th style="width: 84px">类型</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in filteredEvidence" :key="item.id" :class="{ 'is-excluded': item.excluded }">
              <td>
                <span class="chk" :class="{ on: item.excluded }" @click="toggleEvidence(item)">
                  <t-icon v-if="item.excluded" name="check" size="9px" />
                </span>
              </td>
              <td><div class="q">{{ item.quote }}</div></td>
              <td><span class="ins-tag outline">{{ item.dimension }}</span></td>
              <td>
                <div class="src">
                  <b>《{{ item.knowledge_title }}》 · 第 {{ item.chunk_index }} 段</b><br />
                  {{ shortDate(item.created_at) }}
                </div>
                <button class="link-btn" @click="excludeByDocument(item.knowledge_id)">剔除该文档全部证据</button>
              </td>
              <td>
                <span class="ins-tag" :class="item.evidence_type === 'inference' ? 'amber' : 'green'">
                  {{ item.evidence_type === 'inference' ? '推断' : '有证据' }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!filteredEvidence.length" class="empty-box" style="margin: 24px">
          <b>没有匹配的证据</b>调整筛选条件，或返回上一阶段。
        </div>
      </div>
      <div class="evidence-foot">
        <span class="stat">有效 <b>{{ validEvidence }}</b> 条</span>
        <span class="stat">已排除 <b>{{ store.evidenceExcluded }}</b> 条</span>
        <span class="foot-hint">证据只可剔除、不可编辑 —— 保证结论始终可回溯到原文</span>
        <div style="flex: 1" />
        <button class="ins-btn primary" :disabled="validEvidence === 0 || confirming" @click="confirmEvidence">
          {{ confirming ? '生成中…' : '确认证据集，生成报告' }}
        </button>
      </div>
    </div>

    <!-- ===== 报告 ===== -->
    <div v-else-if="screen === 'report'" class="report-layout">
      <div class="report-scroll">
        <article v-if="report" class="report">
          <div class="report-cover">
            <div class="snapshot">
              <t-icon name="lock-on" size="10px" />不可变快照<template v-if="reportOrdinal"> · 第 {{ reportOrdinal }} 次运行</template>
            </div>
            <h1>{{ report.title || `${report.theme_name}洞察报告` }}</h1>
            <div class="report-meta">
              <span>{{ formatTime(report.created_at) }}</span><span>·</span>
              <span>{{ report.model_id || '默认模型' }}</span><span>·</span>
              <span>覆盖 {{ report.docs_covered }} 篇</span><span>·</span>
              <span>{{ report.evidence_count }} 条证据</span><span>·</span>
              <span>仅你可见</span>
              <template v-if="maskConfigured"><span>·</span><span>导出脱敏已开启</span></template>
            </div>
            <div class="disclaimer">
              本报告是基于你归档文档的倾向性推断，不是心理测量结果，也不构成任何专业或医疗建议。你可以删除本次运行及其证据。
            </div>
          </div>

          <section id="ins-r1" class="r-sec">
            <div class="r-sec-head"><span class="idx">01</span><h2>素材覆盖度</h2></div>
            <p class="cov-note">{{ report.content.coverage_note || '本次分析覆盖了你工作知识库中的归档文档。' }}</p>
          </section>

          <section id="ins-r2" class="r-sec">
            <div class="r-sec-head"><span class="idx">02</span><h2>核心发现</h2><span class="aside">{{ report.content.findings.length }} 条</span></div>
            <div
              v-for="(f, i) in report.content.findings"
              :key="i"
              class="finding"
              :class="{ inferred: f.kind === 'inference' }"
            >
              <div class="finding-head">
                <span class="ins-tag" :class="f.kind === 'inference' ? 'amber' : 'green'">
                  {{ f.kind === 'inference' ? '推断' : '有证据' }}
                </span>
                <span class="ins-tag outline">置信度 {{ f.confidence || '中' }}</span>
                <h3>{{ f.title }}</h3>
              </div>
              <p>{{ f.detail }}</p>
              <div v-if="f.refs?.length" class="refs">
                <span v-for="(r, ri) in f.refs" :key="ri" class="ref">{{ r }}</span>
              </div>
            </div>
          </section>

          <section id="ins-r3" class="r-sec">
            <div class="r-sec-head"><span class="idx">03</span><h2>证据链</h2><span class="aside">{{ report.content.evidence_groups.length }} 条代表证据</span></div>
            <blockquote v-for="(q, i) in report.content.evidence_groups" :key="i">
              {{ q.quote }}
              <span class="quote-src">{{ q.source }}</span>
            </blockquote>
          </section>

          <section id="ins-r4" class="r-sec">
            <div class="r-sec-head"><span class="idx">04</span><h2>反证与不确定性</h2><span class="aside">已主动检索反例</span></div>
            <div v-for="(c, i) in report.content.counterpoints" :key="i" class="bullet"><i /><span>{{ c }}</span></div>
          </section>

          <section id="ins-r5" class="r-sec">
            <div class="r-sec-head"><span class="idx">05</span><h2>维度评分</h2><span class="aside">倾向参考，非量表</span></div>
            <div v-for="(s, i) in report.content.scores" :key="i" class="score-row">
              <span>{{ s.name }}</span>
              <div class="score-track"><i :style="{ width: `${clamp(s.value)}%` }" /></div>
              <span class="score-val">{{ s.label }} {{ clamp(s.value) }}</span>
            </div>
            <p class="scale-note">分数只表示「在该维度上证据更偏向哪一端」，不表示能力高低；同一个人在不同领域可以有不同倾向。</p>
          </section>

          <section id="ins-r6" class="r-sec">
            <div class="r-sec-head"><span class="idx">06</span><h2>结论</h2><span class="aside">文字总结</span></div>
            <div class="conclusion">
              <p v-for="(para, i) in conclusionParagraphs" :key="i" :class="{ lead: i === 0 }">{{ para }}</p>
              <div v-if="report.content.conclusion_basis" class="basis">{{ report.content.conclusion_basis }}</div>
            </div>
          </section>

          <section id="ins-r7" class="r-sec">
            <div class="r-sec-head"><span class="idx">07</span><h2>建议与下一步</h2></div>
            <div v-for="(a, i) in report.content.actions" :key="i" class="action">
              <span class="n">{{ i + 1 }}</span><span>{{ a }}</span>
            </div>
          </section>
        </article>
      </div>
      <aside class="ask-rail">
        <div class="ask-head">
          <b><t-icon name="chart-analytics" size="13px" />就这份报告追问</b>
          <p>只检索本次报告与它的 {{ report?.evidence_count ?? 0 }} 条证据，不会重新扫描全部文档。</p>
        </div>
        <div class="toc">
          <a href="#ins-r1">01 素材覆盖度</a>
          <a href="#ins-r2">02 核心发现</a>
          <a href="#ins-r3">03 证据链</a>
          <a href="#ins-r4">04 反证与不确定性</a>
          <a href="#ins-r5">05 维度评分</a>
          <a href="#ins-r6">06 结论</a>
          <a href="#ins-r7">07 建议与下一步</a>
        </div>
        <div class="chat">
          <div
            v-for="m in store.reportMessages"
            :key="m.id"
            class="msg"
            :class="m.role === 'user' ? 'user' : 'ai'"
          >
            <template v-if="m.role === 'assistant'">
              <div class="ai-name">洞察助手</div>
              <div class="ai-body">{{ plainAnswer(m.content) }}</div>
            </template>
            <template v-else>{{ m.content }}</template>
          </div>
          <div v-if="asking" class="msg ai">
            <div class="ai-name">洞察助手</div>
            <div class="ai-body">正在基于本报告与证据作答…</div>
          </div>
          <div v-else-if="!store.reportMessages.length" class="msg ai">
            <div class="ai-name">洞察助手</div>
            <div class="ai-body">
              可以问：某条发现的证据够不够、某个维度为什么这样评分、报告里的反例是否成立。回答只使用这份报告和它的证据集。
            </div>
          </div>
        </div>
        <div class="ask-input">
          <div class="ask-box">
            <textarea
              v-model="reportAsk"
              placeholder="比如：这条结论的证据够吗？"
              @keydown.enter.exact.prevent="sendReportAsk"
            />
            <button class="send" :disabled="asking" @click="sendReportAsk">
              <t-icon name="arrow-right" size="12px" />
            </button>
          </div>
        </div>
      </aside>
    </div>

    <!-- ===== 自我洞悉：历史版本首页 ===== -->
    <div v-else-if="mode === 'self' && screen === 'home'" class="self-home-scroll">
      <div class="self-home-inner">
        <!-- 我的改变：入口条（至少 3 个历史版本解锁） -->
        <div v-if="selfChangeUnlocked" class="change-entry is-ready">
          <span class="ce-icon"><t-icon name="chart-analytics" size="16px" /></span>
          <div class="ce-main">
            <div class="ce-title">
              我的改变 <span class="ins-tag green">已解锁</span>
              <span v-if="selfChangeHasReport" class="ins-tag outline">上次分析 {{ formatTime(selfChange?.created_at ?? null) }}</span>
            </div>
            <p>
              已积累 <b>{{ selfVersions.length }} 个版本</b>（{{ shortDate(selfChangeFirstDate) }} → {{ shortDate(selfChangeLastDate) }}）。对比各版自我说明书，输出一份个人变化分析报告。
            </p>
          </div>
          <div class="ce-side">
            <span class="ce-progress">已满足 {{ selfVersions.length }} / {{ selfChangeNeed }} 版</span>
            <template v-if="selfChangeGenerating">
              <button class="ins-btn" @click="openSelfChange">查看进度</button>
            </template>
            <template v-else-if="selfChangeHasReport">
              <button class="ins-btn" @click="openSelfChange">查看最新分析</button>
              <button class="ins-btn primary" @click="openChangeConfig">
                <t-icon name="chart-analytics" size="12px" />重新分析
              </button>
            </template>
            <template v-else>
              <button class="ins-btn primary" @click="openChangeConfig">
                <t-icon name="chart-analytics" size="12px" />分析我的改变
              </button>
            </template>
          </div>
        </div>
        <div v-else class="change-entry is-locked">
          <span class="ce-icon"><t-icon name="lock-on" size="16px" /></span>
          <div class="ce-main">
            <div class="ce-title">我的改变 <span class="ins-tag outline">未解锁</span></div>
            <p>
              已积累 <b>{{ selfVersions.length }} / {{ selfChangeNeed }} 个版本</b>，再生成 {{ selfChangeNeed - selfVersions.length }} 版即可分析各版本之间的变化。至少 3 个历史版本才能对比变化。{{ selfChangeHasReport ? '上次分析报告仍保留，补足 3 版后可继续查看。' : '' }}
            </p>
          </div>
          <div class="ce-side">
            <span class="ce-progress">{{ selfVersions.length }} / {{ selfChangeNeed }} 版</span>
            <button class="ins-btn" disabled><t-icon name="lock-on" size="12px" />分析我的改变</button>
          </div>
          <div class="ce-lockbar"><i :style="{ width: `${Math.round(selfVersions.length / selfChangeNeed * 100)}%` }" /></div>
        </div>

        <!-- 历史版本卡片 -->
        <div class="vgrid">
          <div v-if="selfGenerating" class="vcard is-generating">
            <div class="vgen-head">
              <span class="vchip">第 {{ selfNextVersionNo }} 版</span>
              <span class="ins-tag green"><t-icon name="loading" size="11px" class="spinning" />生成中…</span>
              <span class="vcard-date">刚刚开始</span>
            </div>
            <div class="vcard-title">自我说明书 <small>V{{ selfNextVersionNo }}</small></div>
            <p class="vcard-note">
              正在综合 6 个内置主题的 {{ selfLatest?.reports ?? 0 }} 份报告与 {{ selfLatest?.docs ?? 0 }} 篇文档，完成后自动保存为不可变快照{{ selfLatest ? `，不会覆盖第 ${selfLatest.version_no} 版` : '' }}。
            </p>
            <div class="vgenbar"><i /></div>
            <p class="vcard-note">生成期间可以离开本页，任务在后台继续；失败或取消不会产生版本。</p>
          </div>

          <article
            v-for="v in filteredSelfVersions"
            :key="v.id"
            class="vcard"
            :class="{ 'is-latest': v.latest }"
            :title="`查看第 ${v.version_no} 版详情`"
            @click="openSelfVersion(v.id)"
          >
            <div class="vcard-top">
              <span class="vchip">第 {{ v.version_no }} 版</span>
              <span v-if="v.latest" class="ins-tag amber">最新</span>
              <span v-if="!v.changed && v.baseline" class="ins-tag outline">基线</span>
              <span v-else-if="!v.changed" class="ins-tag outline">无变化</span>
              <span class="vcard-date">{{ formatTime(v.created_at) }}</span>
            </div>
            <div class="vcard-title">自我说明书 <small>V{{ v.version_no }}</small></div>
            <div class="vcard-meta">
              <span class="vmeta"><i />{{ v.themes.length || 6 }} 个主题 · {{ v.reports }} 份报告 · {{ v.docs }} 篇文档</span>
              <span class="vmeta"><i />{{ v.evidenced }} / {{ v.total }} 维度有证据</span>
              <span class="vmeta"><i />{{ v.model_id }}</span>
            </div>
            <p class="vcard-portrait" v-html="sanitizeHTML(v.portrait)" />
            <div class="vbars">
              <div
                v-for="layer in v.layers"
                :key="layer.no"
                class="vbar"
                :class="{ 'is-low': layerPct(layer.evidenced, layer.total) < 60 }"
              >
                <div class="k"><span>L{{ layer.no }}</span><span>{{ layer.evidenced }}/{{ layer.total }}</span></div>
                <div class="track"><i :style="{ width: `${layerPct(layer.evidenced, layer.total)}%` }" /></div>
              </div>
            </div>
            <div class="vdelta" :class="{ 'is-base': v.baseline }">
              <t-icon name="history" size="12px" /><span>{{ v.delta }}</span>
            </div>
            <div class="vcard-foot">
              <span class="vopen">查看详情 <t-icon name="arrow-right" size="12px" /></span>
              <span class="spacer" />
              <button class="ins-btn small" @click.stop="exportSelfVersion(v)">
                <t-icon name="download" size="12px" />导出
              </button>
              <button class="ins-btn small" @click.stop="saveSelfVersionAsDoc(v)">
                <t-icon name="file-add" size="12px" />存为文档
              </button>
              <button class="ins-btn small danger" @click.stop="confirmDeleteSelfVersion(v)">
                <t-icon name="delete" size="12px" />删除
              </button>
            </div>
          </article>

          <div v-if="!selfVersions.length && !selfGenerating" class="empty-box" style="grid-column: 1 / -1">
            <b>还没有历史版本</b>点击右上角「生成新版本」，生成成功后会保存为第 1 个不可变快照。
          </div>
          <div v-else-if="!filteredSelfVersions.length && !selfGenerating" class="empty-box" style="grid-column: 1 / -1">
            <b>没有匹配的版本</b>换一个关键词，或取消「仅看有变化的版本」。
          </div>
        </div>

        <div class="privacy-note">
          <t-icon name="lock-on" size="13px" />
          <span>
            历史版本仅你本人可见：版本内容、引用的主题报告与追问记录管理员不可读，也不进入团队统计。每次生成都会新增一个版本，不会覆盖旧版；删除版本会同时删除它的追问记录，删除后不可恢复。
          </span>
        </div>
      </div>
    </div>

    <!-- ===== 自我洞悉：历史版本详情 ===== -->
    <div v-else-if="mode === 'self' && screen === 'self-version' && selfVersion" class="self-detail-host">
      <div class="detail-top">
        <button class="ins-icon-btn" title="返回历史版本" aria-label="返回历史版本" @click="backToSelfHome">
          <t-icon name="chevron-left" size="16px" />
        </button>
        <div class="detail-crumb">洞察 <span class="sep">/</span> 自我洞悉 <span class="sep">/</span> <b>第 {{ selfVersion.version_no }} 版</b></div>
        <div class="detail-acts">
          <button class="ins-btn small" :disabled="savingDoc" @click="saveSelfVersionAsDoc(selfVersion)">
            <t-icon name="file-add" size="12px" />{{ savingDoc ? '保存中…' : '存为文档' }}
          </button>
          <button class="ins-btn small" @click="exportSelfVersion(selfVersion)">
            <t-icon name="download" size="12px" />导出 .md
          </button>
          <button class="ins-btn small" @click="printSelfVersion(selfVersion)">
            <t-icon name="print" size="12px" />打印 / PDF
          </button>
          <button class="ins-btn small" @click="copySelfVersionMarkdown(selfVersion)">
            <t-icon name="file" size="12px" />复制 Markdown
          </button>
          <button class="ins-btn small danger" @click="confirmDeleteSelfVersion(selfVersion)">
            <t-icon name="delete" size="12px" />删除
          </button>
        </div>
      </div>
      <div class="report-layout">
        <div class="report-scroll">
          <article class="report">
            <div class="report-cover">
              <div class="snapshot-row">
                <span class="snapshot"><t-icon name="lock-on" size="10px" />不可变快照 · 第 {{ selfVersion.version_no }} 版</span>
                <span v-if="selfVersion.latest" class="ins-tag amber">最新版本</span>
                <span class="ins-tag outline">仅你可见</span>
              </div>
              <h1>自我说明书 · 第 {{ selfVersion.version_no }} 版</h1>
              <div class="report-meta">
                <span>{{ formatTime(selfVersion.created_at) }}</span><span>·</span>
                <span>{{ selfVersion.model_id }}</span><span>·</span>
                <span>综合 6 个内置主题 · {{ selfVersion.reports }} 份报告</span><span>·</span>
                <span>{{ selfVersion.docs }} 篇文档</span><span>·</span>
                <span>{{ selfVersion.evidenced }} / {{ selfVersion.total }} 维度有证据</span>
              </div>
              <div class="disclaimer">
                本说明书是基于你归档文档的倾向性总结，不是心理测量结果，也不构成任何专业或医疗建议。此版本为不可变快照，之后重新生成不会修改这里的内容。
              </div>
              <p class="portrait" v-html="sanitizeHTML(selfVersion.portrait)" />
              <div class="layer-nav">
                <a
                  v-for="layer in selfDetailCoverage"
                  :key="layer.no"
                  class="layer-chip"
                  :class="{ 'is-low': layerPct(layer.evidenced, layer.total) < 60 }"
                  :href="`#self-l${layer.no}`"
                >
                  <span class="n">L{{ layer.no }}</span>
                  <b>{{ selfLayerShort(layer.name) }}</b>
                  <span class="cov"><i :style="{ width: `${layerPct(layer.evidenced, layer.total)}%` }" /></span>
                </a>
              </div>
            </div>

            <section id="self-overview" class="r-sec">
              <div class="r-sec-head">
                <span class="idx">01</span><h2>关于我的速览</h2>
                <span class="aside">6 个结论 · 先看结论再往下看证据</span>
              </div>
              <div class="overview-grid">
                <div v-for="(o, i) in selfDetailContent?.overview ?? []" :key="i" class="ov-card">
                  <div class="h">
                    <t-icon :name="overviewIcon(o.key)" size="13px" />{{ o.title }}
                    <a v-if="o.link" :href="overviewHref(o.link)">{{ overviewLinkText(o) }}</a>
                  </div>
                  <p>{{ o.text }}</p>
                </div>
              </div>
            </section>

            <section
              v-for="item in selfDetailLayerViews"
              :id="`self-l${item.layer.no}`"
              :key="item.layer.no"
              class="r-sec"
            >
              <div class="r-sec-head">
                <span class="idx">{{ pad2(item.idx + 2) }}</span>
                <div class="layer-title">
                  <h2>L{{ item.layer.no }} {{ layerTitle(item.layer) }}</h2>
                  <div class="q">核心提问：{{ item.layer.question }}</div>
                </div>
                <span class="ins-tag cov-tag" :class="item.tone">{{ item.coverageText }}</span>
              </div>
              <p class="layer-lead">{{ item.layer.lead }}</p>
              <div
                v-for="(d, di) in item.layer.dims ?? []"
                :key="di"
                class="ldim"
                :class="{ 'is-blank': d.status === 'blank' }"
              >
                <div class="ldim-head">
                  <b>{{ d.name }}</b>
                  <span class="ins-tag" :class="selfDimTone(d.status)">{{ selfDimLabel(d.status) }}</span>
                  <span v-if="d.source && d.status !== 'blank'" class="src">{{ d.source }}</span>
                </div>
                <p>{{ d.text }}</p>
              </div>
            </section>

            <section id="self-cross" class="r-sec">
              <div class="r-sec-head">
                <span class="idx">09</span><h2>四类贯穿性视角</h2>
                <span class="aside">不属于任何单层，但决定可信度</span>
              </div>
              <div class="cross-grid">
                <div v-for="(c, i) in selfDetailContent?.cross ?? []" :key="i" class="cross">
                  <div class="t"><t-icon :name="crossIcon(c.title)" size="12px" />{{ c.title }}</div>
                  <p>{{ c.text }}</p>
                </div>
              </div>
            </section>

            <section id="self-trio" class="r-sec">
              <div class="r-sec-head">
                <span class="idx">10</span><h2>用三元组替代优缺点</h2>
                <span class="aside">同一特质在不同情境下既是资产也是负债</span>
              </div>
              <table class="trio">
                <thead><tr><th style="width: 22%">特质</th><th style="width: 40%">适用情境</th><th>代价 / 失效条件</th></tr></thead>
                <tbody>
                  <tr v-for="(t, i) in selfDetailContent?.trios ?? []" :key="i">
                    <td><b>{{ t.trait }}</b></td><td>{{ t.situation }}</td><td>{{ t.cost }}</td>
                  </tr>
                </tbody>
              </table>
            </section>

            <section id="self-next" class="r-sec">
              <div class="r-sec-head">
                <span class="idx">11</span><h2>空白区与下一步</h2>
                <span class="aside">{{ selfDetailNextQ }}</span>
              </div>
              <div v-for="(n, i) in selfDetailContent?.next ?? []" :key="i" class="action">
                <span class="n">{{ i + 1 }}</span><span><b>{{ n.title }}</b>：{{ n.text }}</span>
              </div>
              <p class="next-note">{{ selfDetailNextNote }}</p>
            </section>

            <div class="report-end">
              第 {{ selfVersion.version_no }} 版 · 生成于 {{ formatTime(selfVersion.created_at) }} · 不可变快照
            </div>
          </article>
        </div>
        <aside class="ask-rail">
          <div class="ask-head">
            <b><t-icon name="chart-analytics" size="13px" />就这一版说明书追问</b>
            <p>上下文限定为第 {{ selfVersion.version_no }} 版说明书 + 它引用的主题报告与证据集，不读取其他版本。</p>
          </div>
          <!-- Tab 切换：导航（含本版综合了什么） / 洞察助手 互斥显示，默认导航 -->
          <div class="rail-tabs" role="tablist">
            <button
              type="button"
              role="tab"
              class="rail-tab"
              :class="{ 'is-on': selfRailTab === 'nav' }"
              :aria-selected="selfRailTab === 'nav'"
              @click="selfRailTab = 'nav'"
            >
              导航
            </button>
            <button
              type="button"
              role="tab"
              class="rail-tab"
              :class="{ 'is-on': selfRailTab === 'ask' }"
              :aria-selected="selfRailTab === 'ask'"
              @click="selfRailTab = 'ask'"
            >
              洞察助手
            </button>
          </div>
          <div class="rail-panel rail-panel--self" :class="{ 'is-off': selfRailTab !== 'nav' }">
            <div class="toc2">
              <a href="#self-overview">01 关于我的速览</a>
              <a
                v-for="item in selfDetailLayerViews"
                :key="item.layer.no"
                :href="`#self-l${item.layer.no}`"
              >
                {{ pad2(item.idx + 2) }} L{{ item.layer.no }} {{ selfLayerShort(item.layer.name) }}
              </a>
              <a href="#self-cross">09 四类贯穿性视角</a>
              <a href="#self-trio">10 用三元组替代优缺点</a>
              <a href="#self-next">11 空白区与下一步</a>
            </div>
            <div class="src-box">
              <b>本版综合了什么</b>
              <div v-for="t in selfVersion.themes" :key="t.name" class="src-row">
                <span>{{ t.name }}</span><em>{{ t.reports }} 份报告</em>
              </div>
              <div class="src-row divider"><span>工作知识库</span><em>{{ selfVersion.docs }} 篇文档</em></div>
              <div class="src-row gate"><span>生成条件</span><em>{{ selfVersion.gate_completed }} / {{ selfVersion.gate_required }} 已满足</em></div>
            </div>
          </div>
          <div class="rail-panel rail-panel--ask" :class="{ 'is-off': selfRailTab !== 'ask' }">
            <div class="chat">
              <template v-if="store.selfMessages.length">
                <div
                  v-for="m in store.selfMessages"
                  :key="m.id"
                  class="msg"
                  :class="m.role === 'user' ? 'user' : 'ai'"
                >
                  <template v-if="m.role === 'assistant'">
                    <div class="ai-name">洞察助手</div>
                    <div class="ai-body">{{ plainAnswer(m.content) }}</div>
                  </template>
                  <template v-else>{{ m.content }}</template>
                </div>
              </template>
              <div v-else class="msg ai">
                <div class="ai-name">洞察助手</div>
                <div class="ai-body">
                  可以问：这一版里某个维度为什么这样判断、与上一版有什么变化、哪条结论证据还不足。回答只使用第 {{ selfVersion.version_no }} 版说明书与它引用的报告摘要。
                </div>
              </div>
              <div v-if="selfAsking" class="msg ai">
                <div class="ai-name">洞察助手</div>
                <div class="ai-body">正在基于第 {{ selfVersion.version_no }} 版说明书作答…</div>
              </div>
            </div>
            <div class="ask-input">
              <div class="ask-box">
                <textarea
                  v-model="selfAsk"
                  placeholder="比如：这一版里「行为层」的判断依据是什么？"
                  @keydown.enter.exact.prevent="sendSelfAsk"
                />
                <button class="send" :disabled="selfAsking" @click="sendSelfAsk">
                  <t-icon name="arrow-right" size="12px" />
                </button>
              </div>
            </div>
          </div>
        </aside>
      </div>
    </div>

    <!-- 历史版本加载中（首次打开时短暂出现） -->
    <div v-else-if="mode === 'self' && screen === 'self-version'" class="self-detail-host">
      <div class="detail-top">
        <button class="ins-icon-btn" title="返回历史版本" aria-label="返回历史版本" @click="backToSelfHome">
          <t-icon name="chevron-left" size="16px" />
        </button>
        <div class="detail-crumb">洞察 <span class="sep">/</span> 自我洞悉 <span class="sep">/</span> <b>历史版本</b></div>
      </div>
      <div class="chg-gen">
        <div class="chg-gen-inner"><p class="sub">正在加载版本内容…</p></div>
      </div>
    </div>

    <!-- ===== 我的改变：生成中 / 失败 / 分析报告 ===== -->
    <div v-else-if="mode === 'self' && screen === 'self-change'" class="self-detail-host">
      <!-- 生成中 -->
      <template v-if="selfChangeGenerating || (!selfChangeReady && !selfChangeFailed)">
        <div class="detail-top">
          <button class="ins-icon-btn" title="返回自我洞悉" aria-label="返回自我洞悉" @click="backToSelfHome">
            <t-icon name="chevron-left" size="16px" />
          </button>
          <div class="detail-crumb">洞察 <span class="sep">/</span> 自我洞悉 <span class="sep">/</span> <b>我的改变</b></div>
          <div class="detail-acts"><span class="ins-tag outline"><t-icon name="lock-on" size="10px" />仅你可见</span></div>
        </div>
        <div class="chg-gen">
          <div class="chg-gen-inner">
            <div class="eyebrow"><span class="pulse" /><span>INSIGHTS · CHANGE ANALYSIS</span></div>
            <h2>正在分析 {{ selfChangeRunVersions.length }} 个版本之间的变化</h2>
            <p class="sub">
              将对比第 {{ selfChangeRunVersions[0]?.version_no ?? '—' }} 版 → 第 {{ selfChangeRunVersions[selfChangeRunVersions.length - 1]?.version_no ?? '—' }} 版，只读取各版自我说明书的结构化内容，不重读文档原文。
            </p>
            <div class="bar"><i :style="{ width: `${selfChangeProgress}%` }" /></div>
            <div class="chg-steps">
              <div
                v-for="(step, i) in changeSteps"
                :key="i"
                class="chg-step"
                :class="{ 'is-done': i < selfChangeStep, 'is-run': i === selfChangeStep }"
              >
                <span class="n">{{ pad2(i + 1) }}</span>
                <b>{{ step }}</b>
                <span class="st">{{ i < selfChangeStep ? '已完成' : i === selfChangeStep ? '进行中' : '等待' }}</span>
              </div>
            </div>
            <div class="chg-foot">
              <t-icon name="info-circle" size="12px" />
              <span>分析完成后会覆盖上一份分析报告（仅保留最新一份）。</span>
            </div>
          </div>
        </div>
      </template>

      <!-- 失败 -->
      <template v-else-if="selfChangeFailed">
        <div class="detail-top">
          <button class="ins-icon-btn" title="返回自我洞悉" aria-label="返回自我洞悉" @click="backToSelfHome">
            <t-icon name="chevron-left" size="16px" />
          </button>
          <div class="detail-crumb">洞察 <span class="sep">/</span> 自我洞悉 <span class="sep">/</span> <b>我的改变</b></div>
          <div class="detail-acts"><span class="ins-tag outline"><t-icon name="lock-on" size="10px" />仅你可见</span></div>
        </div>
        <div class="chg-gen">
          <div class="chg-gen-inner">
            <div class="eyebrow"><span class="pulse" /><span>INSIGHTS · CHANGE ANALYSIS</span></div>
            <h2>分析没有完成</h2>
            <p class="sub">{{ selfChange?.error || '个人变化分析生成失败，请稍后重试。' }}</p>
            <div class="chg-foot" style="margin-top: 18px">
              <button class="ins-btn primary" @click="openChangeConfig">
                <t-icon name="chart-analytics" size="12px" />重新分析
              </button>
              <button class="ins-btn" @click="backToSelfHome">返回自我洞悉</button>
            </div>
          </div>
        </div>
      </template>

      <!-- 分析报告 -->
      <template v-else-if="selfChangeReady && changeContent">
        <div class="detail-top">
          <button class="ins-icon-btn" title="返回自我洞悉" aria-label="返回自我洞悉" @click="backToSelfHome">
            <t-icon name="chevron-left" size="16px" />
          </button>
          <div class="detail-crumb">洞察 <span class="sep">/</span> 自我洞悉 <span class="sep">/</span> <b>我的改变</b></div>
          <div class="detail-acts">
            <button class="ins-btn small" :disabled="savingDoc" @click="saveSelfChangeAsDoc">
              <t-icon name="file-add" size="12px" />{{ savingDoc ? '保存中…' : '存为文档' }}
            </button>
            <button class="ins-btn small" @click="exportSelfChangeMarkdown">
              <t-icon name="download" size="12px" />导出 .md
            </button>
            <button class="ins-btn small" @click="printSelfChangeMarkdown">
              <t-icon name="print" size="12px" />打印 / PDF
            </button>
            <button class="ins-btn small" @click="copySelfChangeMarkdown">
              <t-icon name="file" size="12px" />复制 Markdown
            </button>
            <button class="ins-btn small" @click="openChangeConfig">
              <t-icon name="chart-analytics" size="12px" />重新分析
            </button>
          </div>
        </div>
        <div class="report-layout">
          <div class="report-scroll">
            <article class="report">
              <div class="report-cover">
                <div class="snapshot-row">
                  <span class="snapshot">
                    <t-icon name="lock-on" size="10px" />基于 {{ changeRunVersions.length }} 个版本 · 第 {{ changeFirstVersion?.version_no ?? '—' }} 版 → 第 {{ changeLastVersion?.version_no ?? '—' }} 版
                  </span>
                  <span class="ins-tag amber">最新分析</span>
                  <span class="ins-tag outline">仅你可见</span>
                </div>
                <h1>我的改变 · 个人变化分析报告</h1>
                <div class="report-meta">
                  <span>{{ formatTime(selfChange?.created_at ?? null) }}</span><span>·</span>
                  <span>{{ selfChange?.model_id }}</span><span>·</span>
                  <span>分析 {{ changeRunVersions.length }} 个版本（{{ shortDate(changeFirstVersion?.created_at) }} → {{ shortDate(changeLastVersion?.created_at) }}）</span><span>·</span>
                  <span>维度覆盖 {{ changeFirstVersion?.evidenced ?? 0 }} → {{ changeLastVersion?.evidenced ?? 0 }}</span>
                </div>
                <div class="disclaimer">
                  这是一份关于你如何变化的成长观察，不是各版说明书的变更记录。变化可能来自文档范围扩大、生活事件或模型表述差异，不构成心理诊断；如果你觉得某条描述不像自己，以你的感受为准。
                </div>
              </div>

              <section id="chg-1" class="r-sec">
                <div class="r-sec-head">
                  <span class="idx">01</span><h2>一句话看变化</h2>
                  <span class="aside">先给结论，后面展开</span>
                </div>
                <p class="growth-hint">如果只留一句话：</p>
                <div class="growth-quote" v-html="sanitizeHTML(changeContent.summary)" />
                <div class="growth-chips">
                  <span class="growth-chip is-done"><i />已发生 {{ changeStructure?.new_count ?? 0 }} 项</span>
                  <span class="growth-chip is-loose"><i />正在松动 {{ changeStructure?.loosening_count ?? 0 }} 项</span>
                  <span class="growth-chip"><i />基本没变 {{ changeStructure?.steady_count ?? 0 }} 项</span>
                </div>
                <div class="growth-timeline">
                  <div
                    v-for="(item, i) in changeTimeline"
                    :key="item.version_no"
                    class="tl-item"
                    :class="{ 'is-last': i === changeTimeline.length - 1 }"
                  >
                    <b>{{ item.stage }}</b>
                    <span class="tl-ver">第 {{ item.version_no }} 版 · {{ shortDate(item.created_at) }} · {{ item.evidenced }} / {{ item.total }}</span>
                    <p>{{ item.note }}</p>
                  </div>
                </div>
                <p class="next-note">阶段名为分析命名，仅用于阅读，不代表人生阶段判定。</p>
              </section>

              <section id="chg-2" class="r-sec">
                <div class="r-sec-head">
                  <span class="idx">02</span><h2>三条成长主线</h2>
                  <span class="aside">{{ changeRunVersions.length }} 个版本里的变化轨迹</span>
                </div>
                <article v-for="(theme, i) in changeContent.themes" :key="i" class="growth-theme">
                  <div class="gt-head">
                    <span class="gt-idx">主线{{ changeThemeIndex(i) }}</span>
                    <h3>{{ theme.title }}</h3>
                    <span class="ins-tag" :class="changeThemeTagTone(theme.tag)">{{ theme.tag }}</span>
                  </div>
                  <p class="gt-open">{{ theme.opening }}</p>
                  <div v-if="theme.past" class="gt-para"><b>过去</b><p>{{ theme.past }}</p></div>
                  <div v-if="theme.turning" class="gt-para"><b>转折</b><p>{{ theme.turning }}</p></div>
                  <div v-if="theme.now" class="gt-para"><b>现在</b><p>{{ theme.now }}</p></div>
                  <div v-if="theme.tension" class="gt-para"><b>仍在拉扯</b><p>{{ theme.tension }}</p></div>
                  <div v-if="theme.refs" class="gt-ref"><b>依据</b>：{{ theme.refs }}</div>
                </article>
              </section>

              <section id="chg-3" class="r-sec">
                <div class="r-sec-head">
                  <span class="idx">03</span><h2>正在松动的地方</h2>
                  <span class="aside">{{ changeContent.loosening.length }} 件事正在变化中</span>
                </div>
                <p class="layer-lead">这些不是缺点，是变化正在发生的位置：旧习惯还没退场，新反应已经出现。</p>
                <div class="loose-list">
                  <div v-for="(item, i) in changeContent.loosening" :key="i" class="loose-item">
                    <div class="li-head"><b>{{ item.title }}</b><span class="ins-tag amber">正在松动</span></div>
                    <p>{{ item.text }}</p>
                  </div>
                </div>
              </section>

              <section id="chg-4" class="r-sec">
                <div class="r-sec-head">
                  <span class="idx">04</span><h2>没有变的部分</h2>
                  <span class="aside">{{ changeStructure?.steady_count ?? 0 }} 个维度基本没变</span>
                </div>
                <p class="layer-lead">成长不是全盘换人。以下部分在所选版本中保持稳定，它们既是你可靠的原因，也可能是你需要留意的惯性。</p>
                <div class="growth-stable">
                  <div v-for="(item, i) in changeContent.stable" :key="i" class="gs-item">
                    <span class="n">{{ pad2(i + 1) }}</span>
                    <div><b>{{ item.title }}</b><p>{{ item.text }}</p></div>
                  </div>
                </div>
                <p class="next-note">{{ changeStableNote }}</p>
              </section>

              <section id="chg-5" class="r-sec">
                <div class="r-sec-head">
                  <span class="idx">05</span><h2>变化可能从哪里来</h2>
                  <span class="aside">替代解释与反例</span>
                </div>
                <div v-for="(text, i) in changeContent.origins" :key="i" class="bullet">
                  <i /><span>{{ text }}</span>
                </div>
              </section>

              <section id="chg-6" class="r-sec">
                <div class="r-sec-head">
                  <span class="idx">06</span><h2>接下来可以怎么走</h2>
                  <span class="aside">把变化落到下一步</span>
                </div>
                <div v-for="(item, i) in changeContent.next" :key="i" class="action">
                  <span class="n">{{ i + 1 }}</span><span><b>{{ item.title }}</b>：{{ item.text }}</span>
                </div>
                <p class="next-note">本报告只保留最新一份：再次分析会覆盖当前内容；如需留档，请先「存为文档」或导出 .md。</p>
              </section>

              <details class="appendix">
                <summary>附录 · 逐维度变化表（{{ changeStructure?.total_dims ?? 24 }} 维 × {{ changeRunVersions.length }} 版）</summary>
                <div class="matrix-wrap">
                  <table class="matrix">
                    <thead>
                      <tr>
                        <th style="width: 24%">维度</th>
                        <th v-for="v in changeStructure?.versions ?? []" :key="v.version_no">第 {{ v.version_no }} 版</th>
                        <th style="width: 20%">变化</th>
                      </tr>
                    </thead>
                    <tbody>
                      <template v-for="layer in changeStructure?.layers ?? []" :key="layer.no">
                        <tr class="m-layer">
                          <td :colspan="changeRunVersions.length + 2">
                            L{{ layer.no }} {{ layer.name }}
                            <span class="m-layer-note">{{ layer.evidenced_from }} → {{ layer.evidenced_to }} / {{ layer.total }} 有证据</span>
                          </td>
                        </tr>
                        <tr v-for="(dim, di) in layer.dims" :key="di">
                          <td class="dim">{{ dim.name }}</td>
                          <td v-for="(cell, ci) in dim.cells" :key="ci">
                            <span class="mcell" :class="cell === 'ok' ? 'ok' : cell === 'part' ? 'part' : 'blank'">
                              <i />{{ cell === 'ok' ? '有证据' : cell === 'part' ? '部分' : '—' }}
                            </span>
                          </td>
                          <td class="chg" :class="{ new: dim.change_kind === 'new' }">{{ dim.change }}</td>
                        </tr>
                      </template>
                    </tbody>
                  </table>
                </div>
                <p class="next-note appendix-note">图例：有证据 = 记录足以支撑判断；部分 = 只有初步或间接证据；— = 待补证据。变化列以所选版本中的最早一版为基线。</p>
              </details>

              <div class="report-end">
                基于第 {{ changeRunVersions.map((v) => v.version_no).join('、') }} 版 · 生成于 {{ formatTime(selfChange?.created_at ?? null) }} · 仅保留最新一份
              </div>
            </article>
          </div>
          <aside class="ask-rail">
            <div class="ask-head">
              <b><t-icon name="chart-analytics" size="13px" />就这份成长报告追问</b>
              <p>上下文限定为本次变化分析 + 它引用的 {{ changeRunVersions.length }} 个版本（第 {{ changeRunVersions.map((v) => v.version_no).join('、') }} 版），不读取其他版本。</p>
            </div>
            <div class="rail-tabs" role="tablist">
              <button
                type="button"
                role="tab"
                class="rail-tab"
                :class="{ 'is-on': selfRailTab === 'nav' }"
                :aria-selected="selfRailTab === 'nav'"
                @click="selfRailTab = 'nav'"
              >
                导航
              </button>
              <button
                type="button"
                role="tab"
                class="rail-tab"
                :class="{ 'is-on': selfRailTab === 'src' }"
                :aria-selected="selfRailTab === 'src'"
                @click="selfRailTab = 'src'"
              >
                本次分析范围
              </button>
            </div>
            <div class="rail-panel" :class="{ 'is-off': selfRailTab !== 'nav' }">
              <div class="toc2">
                <a href="#chg-1">01 一句话看变化</a>
                <a href="#chg-2">02 三条成长主线</a>
                <a href="#chg-3">03 正在松动的地方</a>
                <a href="#chg-4">04 没有变的部分</a>
                <a href="#chg-5">05 变化可能从哪里来</a>
                <a href="#chg-6">06 接下来可以怎么走</a>
              </div>
            </div>
            <div class="rail-panel" :class="{ 'is-off': selfRailTab !== 'src' }">
              <div class="src-box">
                <b>本次分析范围</b>
                <div v-for="v in changeRunVersions" :key="v.version_no" class="src-row">
                  <span>
                    第 {{ v.version_no }} 版{{ v.version_no === changeFirstVersion?.version_no ? '（基线）' : '' }}{{ v.version_no === changeLastVersion?.version_no ? '（最新）' : '' }}
                  </span>
                  <em>{{ v.evidenced }} / {{ v.total }} 维度</em>
                </div>
                <div class="src-row divider"><span>已发生</span><em>{{ changeStructure?.new_count ?? 0 }} 项新证据</em></div>
                <div class="src-row"><span>正在松动 / 基本没变</span><em>{{ changeStructure?.loosening_count ?? 0 }} / {{ changeStructure?.steady_count ?? 0 }} 项</em></div>
                <div class="src-row"><span>模型</span><em>{{ selfChange?.model_id }}</em></div>
                <div class="src-row"><span>保留方式</span><em>仅保留最新一份</em></div>
              </div>
            </div>
            <div class="chat">
              <template v-if="store.selfChangeMessages.length">
                <div
                  v-for="m in store.selfChangeMessages"
                  :key="m.id"
                  class="msg"
                  :class="m.role === 'user' ? 'user' : 'ai'"
                >
                  <template v-if="m.role === 'assistant'">
                    <div class="ai-name">洞察助手</div>
                    <div class="ai-body">{{ plainAnswer(m.content) }}</div>
                  </template>
                  <template v-else>{{ m.content }}</template>
                </div>
              </template>
              <div v-else class="msg ai">
                <div class="ai-name">洞察助手</div>
                <div class="ai-body">
                  可以问：哪条变化最确定、哪些可能只是文档变多导致的、某个维度为什么首次有证据。回答只使用本次变化分析与其引用的 {{ changeRunVersions.length }} 个版本。
                </div>
              </div>
              <div v-if="changeAsking" class="msg ai">
                <div class="ai-name">洞察助手</div>
                <div class="ai-body">正在基于本次变化分析作答…</div>
              </div>
            </div>
            <div class="ask-input">
              <div class="ask-box">
                <textarea
                  v-model="changeAsk"
                  placeholder="比如：这条成长主线有哪些依据？"
                  @keydown.enter.exact.prevent="sendChangeAsk"
                />
                <button class="send" :disabled="changeAsking" @click="sendChangeAsk">
                  <t-icon name="arrow-right" size="12px" />
                </button>
              </div>
            </div>
          </aside>
        </div>
      </template>
    </div>

    <!-- ===== 个性探索 ===== -->
    <InsightsExplore v-else-if="mode === 'explore'" @switch-mode="setMode" />
    </div>

    <!-- ===== 分析范围 ===== -->
    <div v-if="dialogs.scope" class="mask" @click.self="dialogs.scope = false">
      <div class="modal">
        <div class="modal-head">
          <div>
            <h3>调整分析范围</h3>
            <p>范围只影响本次分析；素材体检与运行使用同一口径。</p>
          </div>
          <button class="ins-icon-btn" @click="dialogs.scope = false"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="modal-body">
          <div class="rule-list">
            <div class="rule clickable" @click="setScopeDays(0)">
              <div class="rule-main"><b>全部归档</b><span>分析工作知识库中的全部可分析文档</span></div>
              <span class="radio" :class="{ on: scope.recent_days === 0 }" />
            </div>
            <div class="rule clickable" @click="setScopeDays(90)">
              <div class="rule-main"><b>最近 90 天</b><span>只看近三个月有更新的文档</span></div>
              <span class="radio" :class="{ on: scope.recent_days === 90 }" />
            </div>
            <div class="rule clickable" @click="setScopeDays(180)">
              <div class="rule-main"><b>最近 180 天</b><span>只看近半年有更新的文档</span></div>
              <span class="radio" :class="{ on: scope.recent_days === 180 }" />
            </div>
          </div>
          <div class="field">
            <label>限定文件夹（可选）</label>
            <select v-model="scope.folder_path">
              <option value="">不限定文件夹</option>
              <option v-for="folder in store.checkup?.folders ?? []" :key="folder" :value="folder">
                {{ folder }}
              </option>
            </select>
          </div>
          <div class="hint-box">
            <t-icon name="info-circle" size="13px" />
            <span>当前范围：{{ scopeLabel }}。开始分析前还会展示素材体检，可再确认可分析文档数。</span>
          </div>
        </div>
        <div class="modal-foot">
          <button class="ins-btn ghost" @click="dialogs.scope = false">取消</button>
          <div style="flex: 1" />
          <button class="ins-btn primary" @click="dialogs.scope = false">完成</button>
        </div>
      </div>
    </div>

    <!-- ===== 运行记录 ===== -->
    <div v-if="dialogs.runs" class="mask" @click.self="dialogs.runs = false">
      <div class="modal wide">
        <div class="modal-head">
          <div>
            <h3>运行记录 · {{ selected?.name }}</h3>
            <p>删除运行会同时删除它的证据集；已经生成的报告仍可查看。</p>
          </div>
          <button class="ins-icon-btn" @click="dialogs.runs = false"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="modal-body" style="padding-top: 14px">
          <div v-if="!store.runs.length" class="empty-box">
            <b>还没有运行记录</b>回到主题详情点击「开始分析」。
          </div>
          <div v-else class="run-list">
            <div v-for="item in store.runs" :key="item.id" class="run-row">
              <span class="ins-tag" :class="runStatusTone(item.status)">{{ runStatusLabel(item.status) }}</span>
              <div class="run-copy">
                <b>{{ formatTime(item.created_at) }}</b>
                <span>{{ item.docs_processed }}/{{ item.docs_total }} 篇 · {{ item.evidence_count }} 条证据 · {{ item.message || '—' }}</span>
              </div>
              <button v-if="isRunningStatus(item.status)" class="ins-btn small primary" @click="resumeRunFlow(item)">
                {{ item.status === 'waiting_confirm' ? '去确认证据' : '进入过程页' }}
              </button>
              <button v-if="reportForRun(item.id)" class="ins-btn small" @click="openReportFromRun(item.id)">
                查看报告
              </button>
              <button class="ins-btn small danger" :disabled="isRunningStatus(item.status)" @click="confirmDeleteRun(item.id)">
                删除
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- ===== 素材体检 ===== -->
    <div v-if="dialogs.checkup" class="mask" @click.self="dialogs.checkup = false">
      <div class="modal">
        <div class="modal-head">
          <div>
            <h3>分析前确认</h3>
            <p>{{ selected?.name }} · 工作知识库全部归档</p>
          </div>
          <button class="ins-icon-btn" @click="dialogs.checkup = false"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="modal-body">
          <div class="stat-grid">
            <div class="stat-cell"><span>归档</span><b>{{ checkup?.archived ?? 0 }}</b></div>
            <div class="stat-cell"><span>可分析</span><b>{{ checkup?.analyzable ?? 0 }}</b></div>
            <div class="stat-cell muted"><span>过短</span><b>{{ checkup?.too_short ?? 0 }}</b></div>
            <div class="stat-cell muted"><span>空/附件</span><b>{{ (checkup?.empty ?? 0) + (checkup?.attachment ?? 0) }}</b></div>
            <div class="stat-cell muted"><span>重复</span><b>{{ checkup?.duplicate ?? 0 }}</b></div>
          </div>
          <div class="rule-list">
            <div class="rule">
              <div class="rule-main"><b>排除空文档与过短内容</b><span>少于 120 字的文档不参与分析</span></div>
              <div class="switch on fixed" title="固定策略，由服务端执行" />
            </div>
            <div class="rule">
              <div class="rule-main"><b>排除纯附件与纯图片文档</b><span>没有可提取正文的文件跳过</span></div>
              <div class="switch on fixed" title="固定策略，由服务端执行" />
            </div>
            <div class="rule">
              <div class="rule-main"><b>重复文档只保留最新</b><span>按标题 + 正文相似度判重</span></div>
              <div class="switch on fixed" title="固定策略，由服务端执行" />
            </div>
            <div class="rule">
              <div class="rule-main"><b>超长文档部分截取</b><span>超过 4 万字的文档取开头 / 结尾与主题相关段落，不整篇排除</span></div>
              <div class="switch on fixed" title="固定策略，由服务端执行" />
            </div>
            <div class="rule">
              <div class="rule-main"><b>先跑小样（最近 20 篇）</b><span>约 2 分钟，确认分析口径后再全量</span></div>
              <div class="switch" :class="{ on: sampleRun }" @click="sampleRun = !sampleRun" />
            </div>
            <div class="rule">
              <div class="rule-main">
                <b>无需确认证据，直接生成报告</b>
                <span>跳过人工确认环节，证据抽取完成后自动生成；证据仍可在运行记录里查看</span>
              </div>
              <div class="switch" :class="{ on: skipConfirm }" @click="skipConfirm = !skipConfirm" />
            </div>
          </div>
          <div class="hint-box">
            <t-icon name="lock-on" size="13px" />
            <span>本次分析仅你可见，管理员也无法查看报告与证据。服务端会跳过空文档、纯附件与重复文档；人名 / 组织名脱敏在首页「脱敏设置」里配置，作用于复制、导出与存文档。</span>
          </div>
        </div>
        <div class="modal-foot">
          <span class="hint">阶段一约 4–6 分钟，可随时终止</span>
          <div style="flex: 1" />
          <button class="ins-btn ghost" @click="dialogs.checkup = false">取消</button>
          <button class="ins-btn primary" :disabled="!checkup?.analyzable" @click="confirmCheckup">确认并开始</button>
        </div>
      </div>
    </div>

    <!-- ===== 导出脱敏设置 ===== -->
    <div v-if="dialogs.masking" class="mask" @click.self="dialogs.masking = false">
      <div class="modal wide">
        <div class="modal-head">
          <div>
            <h3>导出脱敏</h3>
            <p>只作用于复制、导出、打印与存为文档；页面正文和报告追问仍是原文。</p>
          </div>
          <button class="ins-icon-btn" @click="dialogs.masking = false">
            <t-icon name="close" size="15px" />
          </button>
        </div>
        <div class="modal-body">
          <div class="mask-grid">
            <label class="mask-field">
              <span>人名<em>导出时替换为「某人」</em></span>
              <textarea v-model="maskDraft.persons" rows="4" placeholder="每行一个，例如：张三" />
            </label>
            <label class="mask-field">
              <span>组织<em>导出时替换为「组织」</em></span>
              <textarea v-model="maskDraft.organizations" rows="4" placeholder="每行一个，例如：某某公司" />
            </label>
            <label class="mask-field">
              <span>项目 / 代号<em>导出时替换为「项目」</em></span>
              <textarea v-model="maskDraft.projects" rows="4" placeholder="每行一个，例如：星河计划" />
            </label>
          </div>
          <div class="confirm-line" @click="maskDraft.hide_evidence_quotes = !maskDraft.hide_evidence_quotes">
            <span class="box" :class="{ on: maskDraft.hide_evidence_quotes }">
              <t-icon v-if="maskDraft.hide_evidence_quotes" name="check" size="10px" />
            </span>
            <span>导出时隐藏证据原文，只保留来源文档名</span>
          </div>
          <p class="mask-hint">
            只做精确文本替换，不猜测人名；长词优先，避免「张三丰」被「张三」截断。同类多个词按输入顺序编号为「某人1、某人2」。
          </p>
        </div>
        <div class="modal-foot">
          <span class="hint">{{ maskSummary }}</span>
          <div style="flex: 1" />
          <button class="ins-btn ghost" @click="dialogs.masking = false">取消</button>
          <button class="ins-btn primary" :disabled="savingMask" @click="saveMasking">
            {{ savingMask ? '保存中…' : '保存' }}
          </button>
        </div>
      </div>
    </div>

    <!-- ===== 敏感主题隐私确认 ===== -->
    <div v-if="dialogs.privacy" class="mask" @click.self="dialogs.privacy = false">
      <div class="modal">
        <div class="modal-head">
          <div>
            <div class="shield"><t-icon name="lock-on" size="20px" /></div>
            <h3>这是一次敏感分析</h3>
            <p>「{{ selected?.name }}」会对你本人做出高敏感推断，首次运行前需要确认数据如何使用。</p>
          </div>
          <button class="ins-icon-btn" @click="dialogs.privacy = false"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="modal-body">
          <div class="priv-list">
            <div class="priv-item"><t-icon name="lock-on" size="13px" /><span>报告、证据集与运行记录<strong>仅你本人可见</strong>，管理员不可读。</span></div>
            <div class="priv-item"><t-icon name="lock-on" size="13px" /><span>正文会经过你配置的模型服务商，请确认该服务商可接收这类内容。</span></div>
            <div class="priv-item"><t-icon name="delete" size="13px" /><span>你可以随时删除本次运行及其证据，删除后不可恢复。</span></div>
          </div>
          <div class="confirm-line" @click="agreeChecked = !agreeChecked">
            <span class="box" :class="{ on: agreeChecked }"><t-icon v-if="agreeChecked" name="check" size="10px" /></span>
            <span>我了解这类分析只是基于文档的倾向性推断，不是心理诊断。</span>
          </div>
        </div>
        <div class="modal-foot">
          <button class="ins-btn ghost" @click="dialogs.privacy = false">取消</button>
          <div style="flex: 1" />
          <button class="ins-btn primary" :disabled="!agreeChecked" @click="privacyConfirmed">继续</button>
        </div>
      </div>
    </div>

    <!-- ===== 新建 / 编辑主题 ===== -->
    <div v-if="dialogs.theme" class="mask mask-modal" @click.self="closeThemeDialog">
      <div class="modal wide">
        <div class="modal-head">
          <div>
            <h3>{{ editingThemeId ? '编辑洞察主题' : '新建洞察主题' }}</h3>
            <p>主题只声明「看什么、怎么判断」，报告结构由系统统一，保证不同时间的报告可对比。</p>
          </div>
          <button class="ins-icon-btn" @click="closeThemeDialog"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="modal-body" style="padding-top: 14px">
          <!-- AI 辅助创建：只生成可编辑草稿，用户确认后才落库 -->
          <div v-if="!editingThemeId" class="suggest-card">
            <div class="suggest-head">
              <t-icon name="lightbulb" size="13px" />
              <b>AI 辅助创建</b>
              <span>用一句话说清想从文档里看什么，AI 帮你补全分析维度与判断口径</span>
            </div>
            <textarea
              v-model="suggestText"
              rows="2"
              placeholder="例如：我在做取舍时真正看重什么，说的和做的有没有差别"
            />
            <div class="suggest-foot">
              <span class="suggest-hint">生成结果会填进下面的表单，可继续修改</span>
              <button class="ins-btn small" :disabled="suggesting || !suggestText.trim()" @click="runSuggest">
                <t-icon :name="suggesting ? 'loading' : 'robot'" :class="{ spinning: suggesting }" size="12px" />
                {{ suggesting ? '生成中…' : 'AI 生成草稿' }}
              </button>
            </div>
            <div class="preset-row">
              <span>参考内置模板</span>
              <button
                v-for="p in presets"
                :key="p.name"
                class="preset-chip"
                :title="p.description"
                @click="applyPreset(p)"
              >
                <t-icon :name="presetIcon(p.name)" size="11px" />{{ p.name }}
              </button>
            </div>
          </div>

          <div class="field"><label>主题名称</label><input v-model="draft.name" placeholder="例如：我的决策复盘" /></div>
          <div class="field"><label>一句话说明</label><input v-model="draft.description" placeholder="这个主题想回答什么问题？" /></div>
          <div class="field">
            <label>分析维度与判断口径</label>
            <div v-for="(d, i) in draft.dimensions" :key="i" class="dim-edit">
              <input v-model="d.name" placeholder="维度名称" />
              <input v-model="d.criteria" placeholder="判断标准" />
              <select v-model="d.scale"><option value="0–100">0–100</option></select>
              <button class="ins-icon-btn" @click="draft.dimensions.splice(i, 1)"><t-icon name="close" size="12px" /></button>
            </div>
            <button class="ins-btn small" @click="draft.dimensions.push({ name: '', criteria: '', scale: '0–100' })">
              <t-icon name="add" size="12px" />添加维度
            </button>
          </div>
          <div class="field">
            <label>分析口径（选填）</label>
            <textarea
              v-model="draft.instructions"
              rows="3"
              placeholder="例如：只看实际选择与代价，不看自述；推断要标注，不用标签替代证据"
            />
          </div>
          <div class="rule" style="border: 1px solid var(--sop-line); border-radius: 9px">
            <div class="rule-main"><b>标记为敏感主题</b><span>首次运行需要额外确认，报告中带敏感声明</span></div>
            <div class="switch" :class="{ on: draft.sensitive }" @click="draft.sensitive = !draft.sensitive" />
          </div>
        </div>
        <div class="modal-foot">
          <span class="hint">创建后不会自动运行</span>
          <div style="flex: 1" />
          <button class="ins-btn ghost" @click="closeThemeDialog">取消</button>
          <button class="ins-btn primary" :disabled="!draft.name.trim()" @click="saveTheme">保存</button>
        </div>
      </div>
    </div>

    <!-- ===== 删除历史版本确认弹窗 ===== -->
    <div v-if="selfDeleteTarget" class="mask" @click.self="selfDeleteTarget = null">
      <div class="modal narrow">
        <div class="modal-head">
          <div><h3>删除第 {{ selfDeleteTarget.version_no }} 版？</h3></div>
        </div>
        <div class="modal-body">
          <p class="delete-note">
            将删除「自我说明书 · 第 {{ selfDeleteTarget.version_no }} 版」（{{ formatTime(selfDeleteTarget.created_at) }} 生成）及其追问记录，
            <span class="warn">删除后不可恢复</span>。不影响其他版本，也不会改变其他版本的编号。
          </p>
        </div>
        <div class="modal-foot">
          <div style="flex: 1" />
          <button class="ins-btn ghost" @click="selfDeleteTarget = null">取消</button>
          <button class="ins-btn danger" @click="doDeleteSelfVersion">删除</button>
        </div>
      </div>
    </div>

    <!-- ===== 我的改变：版本选择弹窗 ===== -->
    <div v-if="dialogs.changeConfig" class="mask" @click.self="closeChangeConfig">
      <div class="modal change-modal">
        <div class="modal-head">
          <div>
            <h3>分析我的改变</h3>
            <p>只读取各版自我说明书的结构化内容，不重读文档原文；至少选择 3 个版本，最早选中的版本作为基线。</p>
          </div>
          <button class="ins-icon-btn" @click="closeChangeConfig"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="modal-body">
          <div class="pick-list">
            <div
              v-for="v in selfVersions"
              :key="v.id"
              class="pick-row"
              :class="{ 'is-off': !changePickedSet.has(v.id) }"
              @click="toggleChangePick(v.id)"
            >
              <span class="pick-box" :class="{ 'is-on': changePickedSet.has(v.id) }">
                <t-icon v-if="changePickedSet.has(v.id)" name="check" size="10px" />
              </span>
              <div class="pick-main">
                <b>
                  第 {{ v.version_no }} 版
                  <span v-if="v.latest" class="ins-tag amber tiny">最新</span>
                  <span v-if="changeBaselineId === v.id" class="ins-tag green tiny">基线</span>
                </b>
                <span>{{ formatTime(v.created_at) }} · {{ v.evidenced }} / {{ v.total }} 维度有证据 · {{ v.reports }} 份报告 · {{ v.docs }} 篇文档</span>
              </div>
              <div class="pick-meta">{{ v.model_id }}</div>
            </div>
          </div>
          <div class="modal-note">
            <t-icon name="info-circle" size="13px" />
            <span>
              {{ selfChangeHasReport
                ? '重新分析会覆盖上一份分析报告（仅保留最新一份），已有追问记录也会清空。'
                : '只保留最新一份分析报告，不保留历史分析记录；重新分析会直接覆盖上一份。' }}
            </span>
          </div>
        </div>
        <div class="modal-foot">
          <span class="hint" style="margin-right: auto; align-self: center">
            已选 {{ changeSelected.length }} / {{ selfVersions.length }} 版
          </span>
          <button class="ins-btn ghost" @click="closeChangeConfig">取消</button>
          <button class="ins-btn primary" :disabled="changeSelected.length < 3" @click="startChangeAnalysis">
            开始分析
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * 洞察页。
 *
 * 一个组件承载四个屏（主题首页 / 运行 / 证据 / 报告）与自我洞悉，
 * 与原型保持同一套视觉与交互顺序；轮询只在本组件内，离开即清理。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { getInsightSelfVersion } from '@/api/insight'
import { useInsightStore } from '@/stores/insight'
import InsightsExplore from '@/views/workbench/components/InsightsExplore.vue'
import { sanitizeHTML } from '@/utils/security'
import { maskSensitiveTerms } from '@/workbench/insight-mask'
import { plainAnswer } from '@/workbench/insight-plain'
import { printMarkdown } from '@/workbench/insight-print'
import type {
  CreateThemePayload,
  InsightEvidence,
  InsightRun,
  InsightScope,
  InsightSelfContent,
  InsightSelfLayer,
  InsightSelfVersionDetail,
  InsightSelfVersionSummary,
  InsightTheme,
} from '@/api/insight'

const store = useInsightStore()

/** 简报统计：主题数 / 报告总数 / 我的主题 / 运行中，全部来自已加载的主题列表。 */
const insightStats = computed(() => {
  const themes = store.themes
  return {
    themes: themes.length,
    reports: themes.reduce((sum, theme) => sum + (theme.report_count ?? 0), 0),
    custom: themes.filter((theme) => !theme.builtin).length,
    running: themes.filter((theme) => theme.running).length,
  }
})

/** 简报右上角日期：与其它模块同一格式。 */
const todayLabel = computed(() => {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()} / ${pad(now.getMonth() + 1)} / ${pad(now.getDate())}`
})

const mode = ref<'topics' | 'self' | 'explore'>('topics')
const screen = ref<'home' | 'run' | 'evidence' | 'report' | 'self-version' | 'self-change'>('home')
/** 顶栏动作挂载点由父布局渲染；直接刷新本页时等 DOM 就绪再挂 Teleport，避免挂载失败。 */
const topbarReady = ref(false)
const keyword = ref('')
/** 工具条胶囊：仅看有报告的主题（真实筛选，不做假交互） */
const positiveOnly = ref(false)
/** 工具条下拉：主题范围（全部 / 内置 / 我的）与最近运行时间窗 */
const themeScope = ref<'all' | 'builtin' | 'custom'>('all')
const recentWindow = ref<0 | 30 | 90>(0)
/** 分析前确认弹窗里的「先跑小样」开关：默认关闭，直接按全量素材分析。 */
const sampleRun = ref(false)
/** 分析前确认弹窗里的开关：开启后证据抽取完直接生成报告。 */
const skipConfirm = ref(false)
const runningThemeName = ref('')
const runningThemeId = ref('')
const acknowledged = ref<Set<string>>(new Set())
const agreeChecked = ref(false)
const confirming = ref(false)
const evidenceDim = ref('')
const onlyInference = ref(false)
const evidenceKeyword = ref('')
const dialogs = reactive({
  checkup: false,
  privacy: false,
  theme: false,
  scope: false,
  runs: false,
  masking: false,
  changeConfig: false,
})
/** 脱敏弹窗的本地草稿：textarea 按行编辑，保存时再拆成数组。 */
const maskDraft = reactive({
  persons: '',
  organizations: '',
  projects: '',
  hide_evidence_quotes: false,
})
const savingMask = ref(false)

const maskSummary = computed(() => {
  const count = (text: string) => text.split('\n').filter((line) => line.trim()).length
  const total = count(maskDraft.persons) + count(maskDraft.organizations) + count(maskDraft.projects)
  if (!total) return '尚未配置敏感词'
  return `将替换 ${total} 个词${maskDraft.hide_evidence_quotes ? '，并隐藏证据原文' : ''}`
})
const scope = reactive<InsightScope>({ folder_path: '', recent_days: 0 })
/** 新建时展示 AI 辅助创建：一句需求 → 可编辑草稿；编辑时不展示。 */
const suggestText = ref('')
const suggesting = ref(false)
const editingThemeId = ref('')
let pollTimer: number | null = null
let selfTimer: number | null = null
let selfChangeTimer: number | null = null
let changeProgressTimer: number | null = null

const draft = reactive<CreateThemePayload>({
  name: '',
  description: '',
  sensitive: false,
  instructions: '',
  dimensions: [],
})

/** 内置模板卡片图标：只影响展示，不写入主题数据。 */
const PRESET_ICONS: Record<string, string> = {
  思维模式: 'chart-bubble',
  价值观: 'star',
  思维陷阱: 'info-circle',
  价值澄清: 'layers',
  'MBTI 倾向分析': 'table',
  主要矛盾: 'time',
}
function presetIcon(name: string) {
  return PRESET_ICONS[name] || 'file'
}

const presets: CreateThemePayload[] = [
  {
    name: '思维模式',
    description: '识别稳定的思考路径与决策惯性',
    sensitive: false,
    instructions: '关注反复出现的判断方式，而不是单次情绪表达。',
    dimensions: [
      { name: '决策偏好', criteria: '先行动再校准 / 先穷举再决定', scale: '0–100' },
      { name: '归因方式', criteria: '对己与人分别倾向内部还是外部归因', scale: '0–100' },
      { name: '时间视角', criteria: '短期交付与长期方向的注意力分配', scale: '0–100' },
      { name: '抽象层级', criteria: '偏好具体案例还是抽象原则', scale: '0–100' },
    ],
  },
  {
    name: '价值观',
    description: '找到真正看重的东西与言行落差',
    sensitive: true,
    instructions: '只看取舍，不看自述；优先采信付出过真实代价的选择。',
    dimensions: [
      { name: '价值排序', criteria: '在冲突取舍中优先保留什么', scale: '0–100' },
      { name: '言行落差', criteria: '宣称价值与实际选择之间的差距', scale: '0–100' },
      { name: '长期承诺', criteria: '反复投入时间的方向', scale: '0–100' },
    ],
  },
  {
    name: '思维陷阱',
    description: '过度概括、确认偏误、沉没成本',
    sensitive: false,
    instructions: '逐条检查认知偏差，允许结论为「未发现」。',
    dimensions: [
      { name: '过度概括', criteria: '从个别事件推出普遍结论', scale: '0–100' },
      { name: '确认偏误', criteria: '只记录支持既有判断的证据', scale: '0–100' },
      { name: '沉没成本', criteria: '因已投入而继续错误的投入', scale: '0–100' },
      { name: '二元对立', criteria: '把连续问题表述成非此即彼', scale: '0–100' },
    ],
  },
  {
    name: '价值澄清',
    description: '核心价值观、反价值与领域权重',
    sensitive: true,
    instructions: '区分核心价值观与反价值，避免抽象口号。',
    dimensions: [
      { name: '核心价值观', criteria: '反复出现且愿意付出代价的原则', scale: '0–100' },
      { name: '反价值', criteria: '明确不愿成为的样子', scale: '0–100' },
      { name: '领域权重', criteria: '工作 / 关系 / 成长 / 健康的投入比', scale: '0–100' },
    ],
  },
  {
    name: 'MBTI 倾向分析',
    description: '四个维度的倾向与证据分布',
    sensitive: true,
    instructions: '只给倾向参考，不做人格诊断；每个维度都要有行为证据。',
    dimensions: [
      { name: 'E / I', criteria: '能量来自外部交互还是独处', scale: '0–100' },
      { name: 'S / N', criteria: '关注具体事实还是可能性', scale: '0–100' },
      { name: 'T / F', criteria: '决策依据逻辑还是关系', scale: '0–100' },
      { name: 'J / P', criteria: '偏好计划还是开放选项', scale: '0–100' },
    ],
  },
  {
    name: '主要矛盾',
    description: '目标冲突、资源约束、关系张力',
    sensitive: false,
    instructions: '找出当前最消耗人的一组冲突，而不是罗列所有问题。',
    dimensions: [
      { name: '目标冲突', criteria: '两个都想达成但相互挤压的目标', scale: '0–100' },
      { name: '资源约束', criteria: '时间 / 精力 / 权限的硬约束', scale: '0–100' },
      { name: '关系张力', criteria: '反复出现的人际摩擦点', scale: '0–100' },
    ],
  },
]

const selected = computed(() => store.selected)
/** 当前主题已产出报告里累计引用的证据条数（设计稿四格里的「引用证据」） */
const themeEvidenceCount = computed(() =>
  store.reports.reduce((sum, r) => sum + (r.evidence_count ?? 0), 0),
)
/** 列表共用的过滤：关键词 + 仅看有报告 + 最近运行时间窗 */
function keepTheme(t: InsightTheme): boolean {
  if (!t.name.includes(keyword.value)) return false
  if (positiveOnly.value && !(t.report_count ?? 0)) return false
  if (recentWindow.value > 0) {
    const at = t.last_run_at ? new Date(t.last_run_at).getTime() : 0
    if (!at || Date.now() - at > recentWindow.value * 86_400_000) return false
  }
  return true
}

const builtinThemes = computed(() =>
  themeScope.value === 'custom' ? [] : store.builtinThemes.filter(keepTheme),
)
const customThemes = computed(() =>
  themeScope.value === 'builtin' ? [] : store.customThemes.filter(keepTheme),
)
const checkup = computed(() => store.checkup)
/** 体检里四类被排除的文档总数，用于运行页副卡片。 */
const excludedDocs = computed(() => {
  const c = checkup.value
  if (!c) return 0
  return (c.empty ?? 0) + (c.too_short ?? 0) + (c.attachment ?? 0) + (c.duplicate ?? 0)
})
const run = computed(() => store.run)
const report = computed(() => store.report)
const self = computed(() => store.self)
/** 报告页顶栏的面包屑主题名。 */
const reportThemeName = computed(() => {
  const current = report.value
  if (!current) return ''
  return current.theme_name || store.themes.find((item) => item.id === current.theme_id)?.name || ''
})
/** 报告在主题历史里的序号（从 1 开始），对应原型「不可变快照 · 第 N 次运行」。
 * 历史列表按时间倒序，找不到（如从别处直接打开）时不展示序号。
 */
const reportOrdinal = computed(() => {
  const id = report.value?.id
  if (!id) return 0
  const index = store.reports.findIndex(
    (item) => item.id === id && item.theme_id === report.value?.theme_id,
  )
  return index >= 0 ? store.reports.length - index : 0
})
/** 七层副标题：与提示词里的七层口径保持一致。 */
const LAYER_SUBTITLES: Record<number, string> = {
  1: '我是谁',
  2: '我为什么这样',
  3: '我实际怎么做',
  4: '我怎么和人相处',
  5: '哪里让我最好',
  6: '我怎么走到这',
  7: '我为了什么',
}
/** 速览卡片图标按 key 固定映射，未知 key 退回通用图标。 */
const OVERVIEW_ICONS: Record<string, string> = {
  personality: 'chart-bubble',
  values: 'star',
  strengths: 'layers',
  weaknesses: 'info-circle',
  relationship: 'book-open',
  environment: 'time',
}
function layerTitle(layer: { no: number | string; name: string }) {
  const subtitle = LAYER_SUBTITLES[Number(layer.no)]
  return subtitle ? `${layer.name} · ${subtitle}` : layer.name
}
function overviewIcon(key?: string) {
  return (key && OVERVIEW_ICONS[key]) || 'chart-analytics'
}
function overviewHref(link: string) {
  return link === 'trio' ? '#self-trio' : `#${link.replace('layer-', 'self-l')}`
}
function overviewLinkText(o: { key?: string; link?: string }) {
  if (o.link === 'trio') return o.key === 'strengths' ? '看适用条件' : '看代价'
  return `详见 L${o.link?.replace('layer-', '') ?? ''}`
}
const validEvidence = computed(() => store.validEvidence)
/** 报告封面上的「导出脱敏已开启」只在确实配置了词表或隐藏原文时出现。 */
const maskConfigured = computed(() => {
  const privacy = store.privacy
  return !!(
    privacy.persons.length ||
    privacy.organizations.length ||
    privacy.projects.length ||
    privacy.hide_evidence_quotes
  )
})
const selfGateOk = computed(() => {
  const gate = store.self?.gate
  return !!gate && gate.completed >= gate.required
})

const topbarTitle = computed(() => {
  if (screen.value === 'report') return report.value?.title || `${report.value?.theme_name ?? runningThemeName.value}洞察报告`
  if (screen.value === 'evidence') return `证据集 · ${runningThemeName.value}`
  return `${runningThemeName.value} · 分析进行中`
})
const topbarSub = computed(() => {
  if (screen.value === 'report') return '报告为不可变快照；可另存为墨匣文档继续编辑'
  if (screen.value === 'evidence') {
    const docs = run.value?.docs_processed ?? 0
    return `${docs} 篇文档 → ${store.evidenceTotal} 条证据。确认后进入阶段二，只基于确认后的证据集生成报告；证据不可编辑，只能剔除。`
  }
  if (run.value?.stage === 'synthesis' || run.value?.status === 'stage2') {
    return '证据集已确认，正在归并生成报告'
  }
  return '素材体检已完成，正在逐篇抽取证据'
})
const stepIndex = computed(() => {
  if (screen.value === 'evidence') return 3
  if (screen.value === 'report') return 5
  if (run.value?.stage === 'synthesis' || run.value?.status === 'stage2') return 4
  if (run.value?.status === 'waiting_confirm') return 3
  return 2
})
const runStageLabel = computed(() => {
  if (run.value?.status === 'stage2' || run.value?.stage === 'synthesis') return '阶段二 · 归并生成报告'
  return '阶段一 · 证据抽取'
})
const evidenceDims = computed(() => Array.from(new Set(store.evidence.map((e) => e.dimension))))
/** 证据维度筛选 chip 上显示条数。 */
const evidenceDimCounts = computed(() => {
  const counts: Record<string, number> = {}
  for (const item of store.evidence) counts[item.dimension] = (counts[item.dimension] ?? 0) + 1
  return counts
})
const inferenceCount = computed(
  () => store.evidence.filter((item) => item.evidence_type === 'inference').length,
)
const reportAsk = ref('')
const asking = ref(false)
const selfAsk = ref('')
const selfAsking = ref(false)
/** 自我洞悉历史版本：搜索与「仅看有变化」筛选 */
const selfKeyword = ref('')
const selfOnlyChanged = ref(false)
/** 待确认删除的版本 */
const selfDeleteTarget = ref<InsightSelfVersionSummary | null>(null)
/** 详情右栏 Tab：导航 / 本版综合了什么（默认导航，省出的高度留给追问） */
const selfRailTab = ref<'nav' | 'src' | 'ask'>('nav')
/** 我的改变：版本选择草稿与追问状态 */
const changeSelected = ref<string[]>([])
const changeAsk = ref('')
const changeAsking = ref(false)
const selfChangeProgress = ref(4)
const savingDoc = ref(false)
const scopeLabel = computed(() => {
  const parts: string[] = []
  if (scope.recent_days > 0) parts.push(`最近 ${scope.recent_days} 天`)
  if (scope.folder_path) parts.push(`文件夹「${scope.folder_path}」`)
  return parts.length ? parts.join(' · ') : '全部归档'
})

/** 报告内追问：服务端上下文限定为这份报告 + 它的证据集。 */
async function sendReportAsk() {
  const text = reportAsk.value.trim()
  if (!text || asking.value || !report.value) return
  reportAsk.value = ''
  asking.value = true
  try {
    await store.askReport(report.value.id, text)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '追问失败，请稍后重试')
    reportAsk.value = text
  } finally {
    asking.value = false
  }
}
function themeMeta(t: InsightTheme) {
  if (!t.report_count) return '未运行'
  // 列表只留两段（报告数 + 最近运行），更新提示放到详情里，避免每项三行把清单拉长
  return `${t.report_count} 份报告 · ${relativeTime(t.last_run_at)}`
}

/** 自我洞悉追问：上下文限定为当前查看的那一版说明书。 */
async function sendSelfAsk() {
  const versionId = store.selfVersion?.id
  const text = selfAsk.value.trim()
  if (!text || selfAsking.value || !versionId) return
  selfAsk.value = ''
  selfAsking.value = true
  try {
    await store.askSelf(versionId, text)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '追问失败，请稍后重试')
    selfAsk.value = text
  } finally {
    selfAsking.value = false
  }
}

/** 变化分析追问：上下文限定为本次分析 + 它引用的版本。 */
async function sendChangeAsk() {
  const text = changeAsk.value.trim()
  if (!text || changeAsking.value) return
  changeAsk.value = ''
  changeAsking.value = true
  try {
    await store.askSelfChange(text)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '追问失败，请稍后重试')
    changeAsk.value = text
  } finally {
    changeAsking.value = false
  }
}

const filteredEvidence = computed(() => {
  const kw = evidenceKeyword.value.trim()
  return store.evidence.filter((e) => {
    if (evidenceDim.value && e.dimension !== evidenceDim.value) return false
    if (onlyInference.value && e.evidence_type !== 'inference') return false
    if (kw && !`${e.quote}${e.knowledge_title}${e.dimension}`.includes(kw)) return false
    return true
  })
})
const conclusionParagraphs = computed(() =>
  (report.value?.content.conclusion || '').split(/\n+/).map((s) => s.trim()).filter(Boolean),
)
/* ================= 自我洞悉历史版本 ================= */
const selfVersions = computed<InsightSelfVersionSummary[]>(() => store.self?.versions ?? [])
const selfLatest = computed<InsightSelfVersionSummary | null>(() => selfVersions.value[0] ?? null)
const selfGenerating = computed(() => store.self?.status === 'generating')
const selfNextVersionNo = computed(() => {
  const fromServer = store.self?.next_version_no
  if (fromServer && fromServer > 0) return fromServer
  return selfVersions.value.reduce((max, v) => Math.max(max, v.version_no), 0) + 1
})
/** 卡片搜索 + 仅看有变化：对版本号、时间、画像、变化摘要做匹配。 */
function stripTags(html: string): string {
  return String(html || '').replace(/<[^>]+>/g, '')
}
const filteredSelfVersions = computed(() => {
  const kw = selfKeyword.value.trim().toLowerCase()
  return selfVersions.value.filter((v) => {
    if (selfOnlyChanged.value && !v.changed) return false
    if (!kw) return true
    const hay = `第 ${v.version_no} 版 自我说明书 v${v.version_no} ${v.created_at} ${stripTags(v.portrait)} ${v.delta} ${v.model_id}`.toLowerCase()
    return hay.includes(kw)
  })
})

const selfVersion = computed<InsightSelfVersionDetail | null>(() => store.selfVersion)
const selfDetailContent = computed<InsightSelfContent | null>(() => selfVersion.value?.content ?? null)
const selfDetailCoverage = computed(() => {
  const detail = selfVersion.value
  if (!detail) return []
  if (detail.layers?.length) return detail.layers
  return (detail.content?.layers ?? []).map((layer) => {
    const dims = layer.dims ?? []
    return {
      no: Number(layer.no),
      name: layer.name,
      evidenced: dims.filter((d) => d.status !== 'blank').length,
      total: dims.length,
    }
  })
})
const selfDetailLayerViews = computed(() =>
  (selfDetailContent.value?.layers ?? []).map((layer, idx) => {
    const dims = layer.dims ?? []
    const evidenced = dims.filter((d) => d.status !== 'blank').length
    const total = dims.length
    return {
      layer,
      idx,
      evidenced,
      total,
      coverageText: layer.coverage || `${evidenced} / ${total} 有证据`,
      tone: total > 0 && evidenced === total ? 'green' : evidenced >= total / 2 ? 'amber' : 'outline',
    }
  }),
)
const selfDetailBlankDims = computed(() =>
  (selfDetailContent.value?.layers ?? []).flatMap((layer) => layer.dims ?? []).filter((d) => d.status === 'blank'),
)
const selfDetailNextQ = computed(() => {
  const blanks = selfDetailBlankDims.value.length
  return blanks > 0 ? `${blanks} 个维度还没有证据；先补影响最大的 3 个` : '所有维度都有证据；继续保持记录'
})
const selfDetailNextNote = computed(() => {
  const blanks = selfDetailBlankDims.value
  if (!blanks.length) {
    return `补完后重新生成，会保存为第 ${selfNextVersionNo.value} 版，可在历史版本里对比变化。`
  }
  const names = blanks.map((d) => d.name).join('、')
  return `还有 ${blanks.length} 个空白维度：${names}。补完后重新生成，会保存为第 ${selfNextVersionNo.value} 版，可在历史版本里对比变化。`
})
function pad2(n: number): string {
  return String(n).padStart(2, '0')
}
function layerPct(evidenced: number, total: number): number {
  if (!total) return 0
  return Math.round((evidenced / total) * 100)
}
function selfLayerShort(name: string): string {
  const base = String(name || '').split(' · ')[0]
  return base.replace(/层$/, '') || base
}
function selfDimTone(status: string): string {
  if (status === 'evidence') return 'green'
  if (status === 'partial' || status === 'inference') return 'amber'
  return 'outline'
}
function selfDimLabel(status: string): string {
  if (status === 'evidence') return '有证据'
  if (status === 'partial' || status === 'inference') return '部分证据'
  return '待补证据'
}
function crossIcon(title: string): string {
  if (title.includes('张力')) return 'layers'
  if (title.includes('盲区')) return 'info-circle'
  if (title.includes('资源')) return 'time'
  if (title.includes('外部')) return 'search'
  return 'chart-bubble'
}
async function openSelfVersion(id: string) {
  selfRailTab.value = 'nav'
  selfAsk.value = ''
  screen.value = 'self-version'
  try {
    await store.openSelfVersion(id)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '版本加载失败')
    screen.value = 'home'
  }
}
function confirmDeleteSelfVersion(v: InsightSelfVersionSummary) {
  selfDeleteTarget.value = v
}
async function doDeleteSelfVersion() {
  const target = selfDeleteTarget.value
  if (!target) return
  selfDeleteTarget.value = null
  try {
    const inDetail = screen.value === 'self-version' && selfVersion.value?.id === target.id
    await store.removeSelfVersion(target.id)
    if (inDetail) screen.value = 'home'
    MessagePlugin.success(`已删除第 ${target.version_no} 版`)
    void store.loadSelfChange()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '删除失败，请稍后重试')
  }
}

/* ================= 我的改变 ================= */
const selfChangeNeed = 3
const selfChange = computed(() => store.selfChange)
const selfChangeUnlocked = computed(() => selfVersions.value.length >= selfChangeNeed)
const selfChangeHasReport = computed(
  () => store.selfChange?.status === 'ready' && !!store.selfChange?.content,
)
const selfChangeGenerating = computed(() => store.selfChange?.status === 'generating')
const selfChangeFailed = computed(() => store.selfChange?.status === 'failed')
const selfChangeReady = computed(
  () => store.selfChange?.status === 'ready' && !!store.selfChange?.content,
)
const selfChangeFirstDate = computed(() => {
  const asc = [...selfVersions.value].sort((a, b) => a.version_no - b.version_no)
  return asc[0]?.created_at ?? null
})
const selfChangeLastDate = computed(() => selfLatest.value?.created_at ?? null)
const changePickedSet = computed(() => new Set(changeSelected.value))
const changeBaselineId = computed(() => {
  const asc = [...selfVersions.value].sort((a, b) => a.version_no - b.version_no)
  return asc.find((v) => changePickedSet.value.has(v.id))?.id ?? ''
})
function openChangeConfig() {
  if (selfVersions.value.length < selfChangeNeed) {
    MessagePlugin.info('至少需要 3 个历史版本才能分析我的改变')
    return
  }
  changeSelected.value = selfVersions.value.map((v) => v.id)
  dialogs.changeConfig = true
}
function closeChangeConfig() {
  dialogs.changeConfig = false
}
function toggleChangePick(id: string) {
  if (changeSelected.value.includes(id)) {
    changeSelected.value = changeSelected.value.filter((item) => item !== id)
  } else {
    changeSelected.value = [...changeSelected.value, id]
  }
}
const changeSteps = [
  '读取所选版本的自我说明书',
  '对齐 24 个维度与七层覆盖状态',
  '识别首次出现、强化与稳定项',
  '生成个人变化分析报告',
]
const selfChangeStep = computed(() => Math.min(changeSteps.length - 1, Math.floor(selfChangeProgress.value / 26)))
const changeContent = computed(() => store.selfChange?.content ?? null)
const changeStructure = computed(() => changeContent.value?.structure ?? null)
const changeRunVersions = computed(() => changeStructure.value?.versions ?? [])
const changeFirstVersion = computed(() => changeRunVersions.value[0] ?? null)
const changeLastVersion = computed(() => changeRunVersions.value[changeRunVersions.value.length - 1] ?? null)
const selfChangeRunVersions = computed(() => store.selfChange?.versions ?? [])
const changeTimeline = computed(() => {
  const items = changeContent.value?.timeline ?? []
  const byNo = new Map(items.map((item) => [item.version_no, item]))
  return changeRunVersions.value.map((v) => {
    const item = byNo.get(v.version_no)
    return {
      version_no: v.version_no,
      created_at: v.created_at,
      evidenced: v.evidenced,
      total: v.total,
      stage: item?.stage || `第 ${v.version_no} 版`,
      note: item?.note || `维度覆盖 ${v.evidenced} / ${v.total}`,
    }
  })
})
const changeStableNote = computed(() => {
  const structure = changeStructure.value
  if (!structure) return ''
  const l1 = structure.layers.find((layer) => layer.no === 1)
  const l1AllStable = !!l1 && l1.dims.length > 0 && l1.dims.every((dim) => dim.change_kind === 'same')
  if (l1AllStable) {
    return `L1 内核层的 ${l1.dims.length} 项在所选 ${changeRunVersions.value.length} 个版本中始终保持有证据；共 ${structure.steady_count} 个维度没有发生方向性变化。`
  }
  return `所选 ${changeRunVersions.value.length} 个版本中，共 ${structure.steady_count} 个维度没有发生方向性变化。`
})
function changeThemeTagTone(tag: string): string {
  return tag.includes('已发生') || tag.includes('刚出现') ? 'green' : 'amber'
}
function changeThemeIndex(index: number): string {
  return ['一', '二', '三', '四', '五'][index] ?? String(index + 1)
}
async function openSelfChange() {
  if (!selfChangeHasReport.value && !selfChangeGenerating.value) {
    openChangeConfig()
    return
  }
  if (selfChangeHasReport.value) {
    const valid = store.selfChange?.versions?.length ?? 0
    if (valid < selfChangeNeed) {
      MessagePlugin.info('上次分析引用的版本已不足 3 个，请重新分析')
      openChangeConfig()
      return
    }
  }
  screen.value = 'self-change'
  selfRailTab.value = 'nav'
  changeAsk.value = ''
  try {
    const change = await store.loadSelfChange()
    if (change?.status === 'ready') {
      await store.loadSelfChangeMessages()
      selfChangeProgress.value = 100
    } else if (change?.status === 'generating') {
      startSelfChangePolling()
    }
  } catch (e: any) {
    MessagePlugin.error(e?.message || '变化分析加载失败')
  }
}
async function startChangeAnalysis() {
  if (changeSelected.value.length < selfChangeNeed) {
    MessagePlugin.info('至少选择 3 个版本')
    return
  }
  const ids = [...changeSelected.value]
  closeChangeConfig()
  screen.value = 'self-change'
  selfRailTab.value = 'nav'
  changeAsk.value = ''
  selfChangeProgress.value = 4
  try {
    await store.generateSelfChange(ids)
    startSelfChangePolling()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '开始分析失败，请稍后重试')
  }
}
function backToSelfHome() {
  screen.value = 'home'
  selfDeleteTarget.value = null
  void store.loadSelf()
  void store.loadSelfChange()
}
/** 变化分析进度条（生成期间平滑推进到 92%，完成后由轮询置 100%）。 */
function startChangeProgressTimer() {
  stopChangeProgressTimer()
  changeProgressTimer = window.setInterval(() => {
    if (selfChangeProgress.value < 92) selfChangeProgress.value += 2
  }, 900)
}
function stopChangeProgressTimer() {
  if (changeProgressTimer !== null) {
    window.clearInterval(changeProgressTimer)
    changeProgressTimer = null
  }
}
/** 变化分析是后台任务：每 2 秒刷新一次，直到成功或失败。 */
function startSelfChangePolling() {
  stopSelfChangePolling()
  startChangeProgressTimer()
  selfChangeTimer = window.setInterval(async () => {
    let current = null
    try {
      current = await store.loadSelfChange()
    } catch {
      return
    }
    if (!current || current.status !== 'generating') {
      stopSelfChangePolling()
      stopChangeProgressTimer()
      if (current?.status === 'ready') {
        selfChangeProgress.value = 100
        await store.loadSelfChangeMessages()
        MessagePlugin.success('已生成「我的改变」分析报告')
      } else if (current?.status === 'failed') {
        MessagePlugin.error(current.error || '个人变化分析生成失败')
      }
    }
  }, 2000)
}
function stopSelfChangePolling() {
  if (selfChangeTimer !== null) {
    window.clearInterval(selfChangeTimer)
    selfChangeTimer = null
  }
}

function glyphIcon(glyph: string): string {
  const map: Record<string, string> = {
    'i-spark': 'chart-bubble',
    'i-star': 'star',
    'i-info': 'info-circle',
    'i-layers': 'layers',
    'i-table': 'table',
    'i-clock': 'time',
    'i-edit': 'edit',
  }
  return map[glyph] ?? 'chart-analytics'
}
function relativeTime(value: string | null): string {
  if (!value) return '未运行'
  const diff = Date.now() - new Date(value).getTime()
  if (diff < 60000) return '刚刚'
  const mins = Math.floor(diff / 60000)
  if (mins < 60) return `${mins} 分钟前`
  const hours = Math.floor(mins / 60)
  if (hours < 24) return `${hours} 小时前`
  return `${Math.floor(hours / 24)} 天前`
}
function shortDate(value: string | null | undefined): string {
  if (!value) return ''
  return new Date(value).toISOString().slice(0, 10)
}
function formatTime(value: string | null): string {
  if (!value) return ''
  const d = new Date(value)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}
function clamp(v: number): number {
  return Math.max(0, Math.min(100, Number(v) || 0))
}
function layerCoverage(coverage: string): string {
  const m = coverage.match(/(\d+)\s*\/\s*(\d+)/)
  if (!m) return '0%'
  return `${Math.round((Number(m[1]) / Math.max(1, Number(m[2]))) * 100)}%`
}
function coverageTone(coverage: string): string {
  const pct = parseInt(layerCoverage(coverage), 10)
  if (pct >= 90) return 'green'
  if (pct >= 40) return 'amber'
  return 'outline'
}
function statusTone(status: string): string {
  if (status === 'evidence') return 'green'
  if (status === 'partial' || status === 'inference') return 'amber'
  return 'outline'
}
function statusLabel(status: string): string {
  const labels: Record<string, string> = {
    evidence: '有证据',
    partial: '部分证据',
    inference: '推断',
    blank: '待补证据',
  }
  return labels[status] ?? '待补证据'
}
function toast(msg: string) {
  MessagePlugin.info(msg)
}

function setMode(next: 'topics' | 'self' | 'explore') {
  mode.value = next
  if (next === 'self') {
    screen.value = 'home'
    void store.loadSelf().then((current) => {
      if (current?.status === 'generating') startSelfPolling()
    })
    void store.loadSelfChange().then((change) => {
      if (change?.status === 'generating') startSelfChangePolling()
    })
  } else {
    // 离开自我洞悉时停止轮询；回来时按服务端状态恢复，不丢后台任务。
    screen.value = 'home'
    stopSelfPolling()
    stopSelfChangePolling()
    stopChangeProgressTimer()
  }
}

function openReport(id: string) {
  screen.value = 'report'
  reportAsk.value = ''
  void store.openReport(id, runningThemeName.value || selected.value?.name || '')
}

/** 打开范围设置：先拉一次体检以拿到可选文件夹。 */
function openScope() {
  void store.loadCheckup(store.selectedId, scope)
  dialogs.scope = true
}

function setScopeDays(days: number) {
  scope.recent_days = days
}

function openRuns() {
  void store.loadRuns()
  void store.loadReports()
  dialogs.runs = true
}

function runStatusLabel(status: string): string {
  const labels: Record<string, string> = {
    pending: '排队中',
    stage1: '抽取证据',
    waiting_confirm: '待确认证据',
    stage2: '生成报告',
    done: '已完成',
    failed: '失败',
    cancelled: '已终止',
  }
  return labels[status] ?? status
}

function runStatusTone(status: string): string {
  if (status === 'done') return 'green'
  if (status === 'failed') return 'red'
  if (status === 'cancelled') return 'outline'
  return 'amber'
}

function isRunningStatus(status: string): boolean {
  return ['pending', 'stage1', 'waiting_confirm', 'stage2'].includes(status)
}

function reportForRun(runId: string) {
  return store.reports.find((item) => item.run_id === runId)
}

function openReportFromRun(runId: string) {
  const matched = reportForRun(runId)
  if (!matched) return
  dialogs.runs = false
  openReport(matched.id)
}

/**
 * 接管一次进行中的运行：等确认证据就跳证据页，其余状态回到过程页并继续轮询。
 * 关页或刷新后从这里重新进入，避免流程卡死。
 */
async function resumeRunFlow(item: InsightRun) {
  dialogs.runs = false
  runningThemeId.value = item.theme_id
  runningThemeName.value =
    store.themes.find((t) => t.id === item.theme_id)?.name || runningThemeName.value
  try {
    await store.resumeRun(item.id)
  } catch {
    MessagePlugin.error('读取运行状态失败')
    return
  }
  if (item.status === 'waiting_confirm') {
    try {
      await store.loadEvidence()
    } catch {
      MessagePlugin.error('读取证据失败')
      return
    }
    screen.value = 'evidence'
    return
  }
  screen.value = 'run'
  startPolling()
}

/** 主题详情页顶部提示：该主题有未结束的运行，可直接回到过程页。 */
async function resumeCurrentThemeRun() {
  if (!selected.value) return
  try {
    await store.loadRuns(selected.value.id)
  } catch {
    MessagePlugin.error('读取运行记录失败')
    return
  }
  const active = store.runs.find((item) => isRunningStatus(item.status))
  if (!active) {
    MessagePlugin.info('没有进行中的运行')
    return
  }
  await resumeRunFlow(active)
}

function confirmDeleteRun(runId: string) {
  const dialog = DialogPlugin.confirm({
    header: '删除这次运行？',
    body: '它的证据集会一并删除；已经生成的报告仍可查看。',
    theme: 'warning',
    confirmBtn: '删除',
    onConfirm: async () => {
      try {
        await store.removeRun(runId)
        MessagePlugin.success('已删除')
      } catch {
        MessagePlugin.error('删除失败')
      }
      dialog.hide()
    },
  })
}

/** 按文档批量剔除证据：同一篇文档的所有未排除条目一次处理。 */
async function excludeByDocument(knowledgeId: string) {
  const ids = store.evidence
    .filter((item) => item.knowledge_id === knowledgeId && !item.excluded)
    .map((item) => item.id)
  if (!ids.length) return
  try {
    await store.setEvidenceExcluded(ids, true)
    MessagePlugin.success(`已剔除 ${ids.length} 条证据`)
  } catch {
    MessagePlugin.error('剔除失败')
  }
}

/** 把不可变报告转成 Markdown，用于复制或下载留档。 */
function buildReportMarkdown(): string {
  const current = report.value
  if (!current) return ''
  const content = current.content
  // 可选段落（发现 / 证据 / 反证 / 建议）可能为空，按空数组处理保证导出可用。
  const findings = content.findings ?? []
  const evidenceGroups = content.evidence_groups ?? []
  const counterpoints = content.counterpoints ?? []
  const scores = content.scores ?? []
  const actions = content.actions ?? []
  const lines: string[] = [
    `# ${current.title || `${current.theme_name}洞察报告`}`,
    '',
    `> ${formatTime(current.created_at)} · 覆盖 ${current.docs_covered} 篇 · ${current.evidence_count} 条证据`,
    '',
    '## 01 素材覆盖度',
    '',
    content.coverage_note || '',
    '',
    '## 02 核心发现',
    '',
  ]
  for (const finding of findings) {
    lines.push(
      `### ${finding.title}`,
      `类型：${finding.kind === 'inference' ? '推断' : '有证据'} · 置信度：${finding.confidence || '中'}`,
      '',
      finding.detail,
      '',
    )
    if (finding.refs?.length) lines.push(`引用：${finding.refs.join('；')}`, '')
  }
  lines.push('## 03 证据链', '')
  for (const quote of evidenceGroups) {
    // 隐藏原文时只保留来源：句子本身最容易带出可识别信息。
    const body = store.privacy.hide_evidence_quotes ? '（证据原文已隐藏）' : quote.quote
    lines.push(`> ${body}`, `> — ${quote.source}`, '')
  }
  lines.push('## 04 反证与不确定性', '')
  for (const point of counterpoints) lines.push(`- ${point}`)
  lines.push('', '## 05 维度评分', '')
  for (const score of scores) lines.push(`- ${score.name}：${score.label} ${score.value}`)
  lines.push('', '## 06 结论', '', content.conclusion || '')
  if (content.conclusion_basis) lines.push('', `依据：${content.conclusion_basis}`)
  lines.push('', '## 07 建议与下一步', '')
  actions.forEach((action, index) => lines.push(`${index + 1}. ${action}`))
  return lines.join('\n')
}

/** 打开脱敏弹窗：把已保存的数组回填成按行编辑。 */
function openMasking() {
  maskDraft.persons = store.privacy.persons.join('\n')
  maskDraft.organizations = store.privacy.organizations.join('\n')
  maskDraft.projects = store.privacy.projects.join('\n')
  maskDraft.hide_evidence_quotes = store.privacy.hide_evidence_quotes
  dialogs.masking = true
}

async function saveMasking() {
  if (savingMask.value) return
  savingMask.value = true
  try {
    const toList = (text: string) =>
      text.split('\n').map((line) => line.trim()).filter(Boolean)
    await store.savePrivacy({
      persons: toList(maskDraft.persons),
      organizations: toList(maskDraft.organizations),
      projects: toList(maskDraft.projects),
      hide_evidence_quotes: maskDraft.hide_evidence_quotes,
    })
    dialogs.masking = false
    MessagePlugin.success('脱敏设置已保存')
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存失败，请稍后重试')
  } finally {
    savingMask.value = false
  }
}

/** 导出统一入口：先按设置隐藏证据原文，再按词表脱敏。 */
function maskedReportMarkdown(): string {
  const markdown = buildReportMarkdown()
  if (!markdown) return ''
  return maskSensitiveTerms(markdown, store.privacy)
}

async function copyReportMarkdown() {
  const markdown = maskedReportMarkdown()
  if (!markdown) return
  try {
    await navigator.clipboard.writeText(markdown)
    MessagePlugin.success('Markdown 已复制')
  } catch {
    MessagePlugin.error('复制失败，请改用导出')
  }
}

/** 触发浏览器下载：报告与自我说明书共用，避免两份重复逻辑。 */
function downloadMarkdown(markdown: string, filename: string) {
  const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${filename}.md`
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}

function exportReportMarkdown() {
  const markdown = maskedReportMarkdown()
  if (!markdown) return
  downloadMarkdown(markdown, report.value?.title || '洞察报告')
}

/** 打印版 PDF：走系统打印对话框，用户可另存为 PDF。 */
function printReportMarkdown() {
  const markdown = maskedReportMarkdown()
  if (!markdown) return
  printMarkdown(report.value?.title || '洞察报告', markdown)
}

/** 存为墨匣文档：Markdown → Y.Doc 在浏览器内完成，成功后可在墨匣直接打开。 */
async function saveReportAsDoc() {
  const markdown = maskedReportMarkdown()
  if (!markdown || savingDoc.value) return
  savingDoc.value = true
  try {
    const { saveMarkdownAsWorkbenchDoc } = await import('@/workbench/insight-export')
    const saved = await saveMarkdownAsWorkbenchDoc({
      title: report.value?.title || `${report.value?.theme_name ?? '洞察'}洞察报告`,
      markdown,
    })
    MessagePlugin.success(`已存为墨匣文档「${saved.title}」`)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存失败，请稍后重试')
  } finally {
    savingDoc.value = false
  }
}

/** 单版自我说明书的 Markdown，与页面上七层结构一一对应。 */
function buildSelfVersionMarkdown(detail: InsightSelfVersionDetail): string {
  const content = detail.content
  if (!content) return ''
  const overview = content.overview ?? []
  const layers = content.layers ?? []
  const cross = content.cross ?? []
  const trios = content.trios ?? []
  const next = content.next ?? []
  const lines: string[] = [
    `# 自我说明书 · 第 ${detail.version_no} 版`,
    '',
    `> 不可变快照 · 生成于 ${formatTime(detail.created_at)} · ${detail.model_id}`,
    '',
    stripTags(detail.portrait || ''),
    '',
  ]
  if (overview.length) {
    lines.push('## 自我速览', '')
    for (const item of overview) lines.push(`- **${item.title}**：${item.text}`)
    lines.push('')
  }
  lines.push('## 七层结构', '')
  for (const layer of layers) {
    lines.push(`### 第${layer.no}层 · ${layer.name}`, '')
    if (layer.question) lines.push(`> ${layer.question}`, '')
    if (layer.coverage) lines.push(`覆盖：${layer.coverage}`, '')
    if (layer.lead) lines.push('', layer.lead)
    lines.push('')
    for (const dim of layer.dims ?? []) {
      const source = dim.source ? `（${dim.source}）` : ''
      lines.push(`- **${dim.name}**：${dim.text}${source}`)
    }
    lines.push('')
  }
  if (cross.length) {
    lines.push('## 贯穿视角', '')
    for (const item of cross) lines.push(`### ${item.title}`, '', item.text, '')
  }
  if (trios.length) {
    lines.push('## 特质三元组', '')
    for (const trio of trios) {
      lines.push(`- **${trio.trait}**：在${trio.situation}；代价是${trio.cost}`)
    }
    lines.push('')
  }
  if (next.length) {
    lines.push('## 下一步', '')
    next.forEach((item, index) => lines.push(`${index + 1}. ${item.title}：${item.text}`))
  }
  return lines.join('\n')
}

function maskedSelfVersionMarkdown(detail: InsightSelfVersionDetail): string {
  const markdown = buildSelfVersionMarkdown(detail)
  if (!markdown) return ''
  return maskSensitiveTerms(markdown, store.privacy)
}

/** 列表卡片只有摘要；导出/存为文档时再取该版完整内容。 */
async function loadSelfVersionDetail(
  v: InsightSelfVersionSummary | InsightSelfVersionDetail,
): Promise<InsightSelfVersionDetail> {
  if ('content' in v && v.content) return v
  return await getInsightSelfVersion(v.id)
}

async function exportSelfVersion(v: InsightSelfVersionSummary | InsightSelfVersionDetail) {
  try {
    const detail = await loadSelfVersionDetail(v)
    const markdown = maskedSelfVersionMarkdown(detail)
    if (!markdown) {
      MessagePlugin.warning('还没有可导出的说明书')
      return
    }
    downloadMarkdown(markdown, `自我说明书-第${detail.version_no}版`)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '导出失败，请稍后重试')
  }
}

async function saveSelfVersionAsDoc(v: InsightSelfVersionSummary | InsightSelfVersionDetail) {
  if (savingDoc.value) return
  savingDoc.value = true
  try {
    const detail = await loadSelfVersionDetail(v)
    const markdown = maskedSelfVersionMarkdown(detail)
    if (!markdown) {
      MessagePlugin.warning('还没有可保存的说明书')
      return
    }
    const { saveMarkdownAsWorkbenchDoc } = await import('@/workbench/insight-export')
    const saved = await saveMarkdownAsWorkbenchDoc({
      title: `自我说明书 · 第 ${detail.version_no} 版`,
      markdown,
    })
    MessagePlugin.success(`已存为墨匣文档「${saved.title}」`)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存失败，请稍后重试')
  } finally {
    savingDoc.value = false
  }
}

async function printSelfVersion(v: InsightSelfVersionSummary | InsightSelfVersionDetail) {
  try {
    const detail = await loadSelfVersionDetail(v)
    const markdown = maskedSelfVersionMarkdown(detail)
    if (!markdown) return
    printMarkdown(`自我说明书 · 第 ${detail.version_no} 版`, markdown)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '打印失败，请稍后重试')
  }
}

async function copySelfVersionMarkdown(v: InsightSelfVersionSummary | InsightSelfVersionDetail) {
  try {
    const detail = await loadSelfVersionDetail(v)
    const markdown = maskedSelfVersionMarkdown(detail)
    if (!markdown) return
    await navigator.clipboard.writeText(markdown)
    MessagePlugin.success('Markdown 已复制')
  } catch {
    MessagePlugin.error('复制失败，请改用导出')
  }
}

/** 变化分析报告的 Markdown（用于导出 / 打印 / 存为文档）。 */
function buildSelfChangeMarkdown(): string {
  const change = store.selfChange
  const content = change?.content
  if (!change || !content) return ''
  const structure = content.structure
  const versions = structure?.versions ?? []
  const first = versions[0]
  const last = versions[versions.length - 1]
  const lines: string[] = [
    '# 我的改变 · 个人变化分析报告',
    '',
    `> 基于 ${versions.length} 个版本 · 第 ${first?.version_no ?? '—'} 版 → 第 ${last?.version_no ?? '—'} 版 · 生成于 ${formatTime(change.created_at)} · ${change.model_id}`,
    '',
    '## 01 一句话看变化',
    '',
    stripTags(content.summary || ''),
    '',
  ]
  if (content.timeline?.length) {
    lines.push('### 阶段时间线', '')
    for (const item of content.timeline) {
      lines.push(`- 第 ${item.version_no} 版 · ${item.stage}：${item.note}`)
    }
    lines.push('')
  }
  if (content.themes?.length) {
    lines.push('## 02 三条成长主线', '')
    content.themes.forEach((theme, i) => {
      lines.push(`### 主线${changeThemeIndex(i)} · ${theme.title}（${theme.tag}）`, '')
      if (theme.opening) lines.push(theme.opening, '')
      if (theme.past) lines.push(`**过去**：${theme.past}`, '')
      if (theme.turning) lines.push(`**转折**：${theme.turning}`, '')
      if (theme.now) lines.push(`**现在**：${theme.now}`, '')
      if (theme.tension) lines.push(`**仍在拉扯**：${theme.tension}`, '')
      if (theme.refs) lines.push(`依据：${theme.refs}`, '')
    })
  }
  if (content.loosening?.length) {
    lines.push('## 03 正在松动的地方', '')
    for (const item of content.loosening) lines.push(`- **${item.title}**：${item.text}`)
    lines.push('')
  }
  if (content.stable?.length) {
    lines.push('## 04 没有变的部分', '')
    for (const item of content.stable) lines.push(`- **${item.title}**：${item.text}`)
    lines.push('')
  }
  if (content.origins?.length) {
    lines.push('## 05 变化可能从哪里来', '')
    for (const text of content.origins) lines.push(`- ${text}`)
    lines.push('')
  }
  if (content.next?.length) {
    lines.push('## 06 接下来可以怎么走', '')
    content.next.forEach((item, i) => lines.push(`${i + 1}. **${item.title}**：${item.text}`))
    lines.push('')
  }
  if (structure?.layers?.length) {
    lines.push('## 附录 · 逐维度变化表', '')
    lines.push(`| 维度 | ${versions.map((v) => `第 ${v.version_no} 版`).join(' | ')} | 变化 |`)
    lines.push(`| --- | ${versions.map(() => '---').join(' | ')} | --- |`)
    for (const layer of structure.layers) {
      lines.push(
        `| **L${layer.no} ${layer.name}** | ${versions.map(() => '').join(' | ')} | ${layer.evidenced_from} → ${layer.evidenced_to} / ${layer.total} 有证据 |`,
      )
      for (const dim of layer.dims) {
        const cells = dim.cells.map((cell) => (cell === 'ok' ? '有证据' : cell === 'part' ? '部分' : '—'))
        lines.push(`| ${dim.name} | ${cells.join(' | ')} | ${dim.change} |`)
      }
    }
  }
  return lines.join('\n')
}

function maskedSelfChangeMarkdown(): string {
  const markdown = buildSelfChangeMarkdown()
  if (!markdown) return ''
  return maskSensitiveTerms(markdown, store.privacy)
}

function exportSelfChangeMarkdown() {
  const markdown = maskedSelfChangeMarkdown()
  if (!markdown) return
  downloadMarkdown(markdown, '我的改变-个人变化分析报告')
}

async function saveSelfChangeAsDoc() {
  const markdown = maskedSelfChangeMarkdown()
  if (!markdown || savingDoc.value) return
  savingDoc.value = true
  try {
    const { saveMarkdownAsWorkbenchDoc } = await import('@/workbench/insight-export')
    const saved = await saveMarkdownAsWorkbenchDoc({
      title: '我的改变 · 个人变化分析报告',
      markdown,
    })
    MessagePlugin.success(`已存为墨匣文档「${saved.title}」`)
  } catch (e: any) {
    MessagePlugin.error(e?.message || '保存失败，请稍后重试')
  } finally {
    savingDoc.value = false
  }
}

function printSelfChangeMarkdown() {
  const markdown = maskedSelfChangeMarkdown()
  if (!markdown) return
  printMarkdown('我的改变 · 个人变化分析报告', markdown)
}

async function copySelfChangeMarkdown() {
  const markdown = maskedSelfChangeMarkdown()
  if (!markdown) return
  try {
    await navigator.clipboard.writeText(markdown)
    MessagePlugin.success('Markdown 已复制')
  } catch {
    MessagePlugin.error('复制失败，请改用导出')
  }
}

function backHome() {
  stopPolling()
  screen.value = 'home'
  mode.value = 'topics'
  void store.loadThemes()
  if (store.selectedId) void store.loadReports(store.selectedId)
}

function openNewTheme() {
  editingThemeId.value = ''
  suggestText.value = ''
  Object.assign(draft, {
    name: '',
    description: '',
    sensitive: false,
    instructions: '',
    dimensions: [{ name: '', criteria: '', scale: '0–100' }],
  })
  dialogs.theme = true
}

function openEditTheme() {
  if (!selected.value) return
  editingThemeId.value = selected.value.id
  Object.assign(draft, {
    name: selected.value.name,
    description: selected.value.description,
    sensitive: selected.value.sensitive,
    instructions: selected.value.instructions,
    dimensions: selected.value.dimensions.map((d) => ({ ...d })),
  })
  dialogs.theme = true
}

/** 参考内置模板：只把模板内容填进表单，用户可继续改，不改动模板本身。 */
function applyPreset(preset: CreateThemePayload) {
  Object.assign(draft, {
    name: preset.name,
    description: preset.description,
    sensitive: preset.sensitive,
    instructions: preset.instructions,
    dimensions: preset.dimensions.map((d) => ({ ...d })),
  })
}

/** AI 辅助创建：用需求描述生成草稿，填进表单后仍需用户确认保存。 */
async function runSuggest() {
  const text = suggestText.value.trim()
  if (!text || suggesting.value) return
  suggesting.value = true
  try {
    const parsed = await store.suggestTheme(text)
    draft.name = parsed.name
    draft.description = parsed.description
    draft.sensitive = parsed.sensitive
    draft.instructions = parsed.instructions
    if (parsed.dimensions.length) {
      draft.dimensions = parsed.dimensions.map((d) => ({ ...d }))
    }
    MessagePlugin.success('草稿已生成，可继续修改')
  } catch (e: any) {
    MessagePlugin.error(e?.message || 'AI 生成失败，请稍后重试')
  } finally {
    suggesting.value = false
  }
}

function closeThemeDialog() {
  dialogs.theme = false
  editingThemeId.value = ''
}

async function saveTheme() {
  if (!draft.name.trim()) return
  try {
    const payload: CreateThemePayload = {
      name: draft.name.trim(),
      description: draft.description.trim(),
      sensitive: draft.sensitive,
      instructions: draft.instructions || '',
      dimensions: draft.dimensions.filter((d) => d.name.trim()),
    }
    if (editingThemeId.value) {
      await store.updateTheme(editingThemeId.value, payload)
    } else {
      await store.createTheme(payload)
    }
    closeThemeDialog()
    MessagePlugin.success('已保存')
  } catch {
    MessagePlugin.error('保存失败')
  }
}

async function startFlow() {
  if (!selected.value) return
  runningThemeId.value = selected.value.id
  runningThemeName.value = selected.value.name
  if (selected.value.sensitive && !acknowledged.value.has(selected.value.id)) {
    agreeChecked.value = false
    dialogs.privacy = true
    return
  }
  await openCheckup()
}

async function openCheckup() {
  try {
    await store.loadCheckup(runningThemeId.value, scope)
    // 每次打开弹窗都重置为默认关闭，避免沿用上次手动开启的状态。
    sampleRun.value = false
    dialogs.checkup = true
  } catch {
    MessagePlugin.error('素材体检失败')
  }
}

function privacyConfirmed() {
  acknowledged.value.add(runningThemeId.value)
  dialogs.privacy = false
  void openCheckup()
}

async function confirmCheckup() {
  dialogs.checkup = false
  screen.value = 'run'
  try {
    await store.beginRun({
      sample: sampleRun.value,
      max_docs: 300,
      folder_path: scope.folder_path || undefined,
      recent_days: scope.recent_days || undefined,
      skip_evidence_confirm: skipConfirm.value,
    })
    startPolling()
  } catch {
    screen.value = 'home'
    MessagePlugin.error('启动分析失败')
  }
}

function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(async () => {
    let current = null
    try {
      current = await store.refreshRun()
    } catch {
      return
    }
    if (!current) return
    if (current.status === 'waiting_confirm') {
      stopPolling()
      await store.loadEvidence()
      screen.value = 'evidence'
      return
    }
    if (current.status === 'done') {
      stopPolling()
      await store.loadReports()
      await store.loadThemes()
      if (store.reports.length) {
        screen.value = 'report'
        await store.openReport(store.reports[0].id, runningThemeName.value)
      } else {
        screen.value = 'home'
      }
      return
    }
    if (current.status === 'failed' || current.status === 'cancelled') {
      stopPolling()
    }
  }, 1500)
}

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

async function stopRun() {
  try {
    await store.cancelRun()
  } finally {
    stopPolling()
    MessagePlugin.info('已终止运行，已抽取的证据保留')
    backHome()
  }
}

async function toggleEvidence(item: InsightEvidence) {
  try {
    await store.setEvidenceExcluded([item.id], !item.excluded)
  } catch {
    MessagePlugin.error('更新证据失败')
  }
}

async function confirmEvidence() {
  confirming.value = true
  try {
    await store.confirmEvidence(run.value?.id)
    screen.value = 'run'
    startPolling()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '生成报告失败')
  } finally {
    confirming.value = false
  }
}

async function regenerateSelf() {
  try {
    await store.regenerateSelf()
    selfAsk.value = ''
    MessagePlugin.info('已开始生成，完成后会自动保存为新版本')
    startSelfPolling()
  } catch (e: any) {
    MessagePlugin.error(e?.message || '生成失败，请先完成全部内置主题')
  }
}

/** 自我洞悉是后台任务：每 2 秒刷新一次，直到成功或失败。 */
function startSelfPolling() {
  stopSelfPolling()
  selfTimer = window.setInterval(async () => {
    let current = null
    try {
      current = await store.loadSelf()
    } catch {
      return
    }
    if (!current || current.status !== 'generating') {
      stopSelfPolling()
      if (current?.status === 'ready') MessagePlugin.success('新版本已生成并保存')
      if (current?.status === 'failed') MessagePlugin.error(current.error || '生成失败')
    }
  }, 2000)
}

function stopSelfPolling() {
  if (selfTimer !== null) {
    window.clearInterval(selfTimer)
    selfTimer = null
  }
}

onMounted(async () => {
  await nextTick()
  topbarReady.value = !!document.querySelector('[data-workbench-topbar-acts]')
  try {
    await store.loadThemes()
    if (store.selectedId) await store.selectTheme(store.selectedId)
  } catch {
    MessagePlugin.error('洞察主题加载失败')
  }
  try {
    const current = await store.loadSelf()
    if (current?.status === 'generating') startSelfPolling()
  } catch {
    // 自我洞悉依赖主题报告；单独失败不影响主题列表
  }
  try {
    const change = await store.loadSelfChange()
    if (change?.status === 'generating') startSelfChangePolling()
  } catch {
    // 变化分析失败不影响主题列表与自我洞悉
  }
  // 脱敏词表失败时按空表处理，不阻断页面
  void store.loadPrivacy()
})

onBeforeUnmount(() => {
  stopPolling()
  stopSelfPolling()
  stopSelfChangePolling()
  stopChangeProgressTimer()
})
</script>

<style lang="less" scoped>
/* 视觉与 docs/design/insight-module-prototype.html 保持一致，变量复用全局主题 */
.spacer { flex: 1; }
/* 细滚动条：默认透明，悬停才轻微显形，避免原生粗滚动条抢视觉 */
.subtle-scrollbar() {
  scrollbar-width: thin;
  scrollbar-color: transparent transparent;

  &:hover {
    scrollbar-color: color-mix(in srgb, var(--sop-muted) 35%, transparent) transparent;
  }

  &::-webkit-scrollbar {
    width: 5px;
    height: 5px;
  }

  &::-webkit-scrollbar-track {
    background: transparent;
  }

  &::-webkit-scrollbar-thumb {
    border-radius: var(--app-radius-pill);
    background: transparent;
  }

  &:hover::-webkit-scrollbar-thumb {
    background: color-mix(in srgb, var(--sop-muted) 28%, transparent);
  }

  &::-webkit-scrollbar-thumb:hover {
    background: color-mix(in srgb, var(--sop-muted) 48%, transparent);
  }
}
/* 简报「最新版本」是「第 N 版」文本，按 24px 数字字号会溢出，单独收小到 18px */
.stat-v--version { font-size: var(--app-text-2xl); line-height: 1.2; white-space: nowrap; }
.ins {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  /* 与其他纸感模块同一档留白：最近 / 收藏 / 模板 / 总结都是 20 / 24 / 32 */
  padding: var(--app-space-5) var(--app-space-6) var(--app-space-4);
  /* 页面本身不做纸卡：简报 / 工具条 / 清单 / 详情各自是独立纸面，避免出现「框套框」 */
  background: transparent;
  overflow: hidden;
}
/* 容器查询边界：本页位于「全局侧栏 + 工作台二级导航」之后，可用宽度比视口少约 500px，
   用 @media 判断视口会在多数屏幕上不触发，因此断点按这段内容区自身的宽度判断 */
.ins-canvas {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  container-type: inline-size;
  container-name: insight;
}

/* 简报：横向留白交给页面 padding，这里只保留纸感层给的 16px 下边距 */
.ins .brief {
  flex: none;
}
/* 内容区偏窄时收窄简报右侧统计栏（设计稿 400px 是宽屏口径），避免左侧标题被挤碎 */
@container insight (max-width: 900px) {
  .ins .brief { grid-template-columns: minmax(0, 1fr) 260px; }
}
.ins-topbar {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 18px 22px 14px;
  border-bottom: 1px solid var(--sop-line);
}
.ins-topbar-main { min-width: 0; }
.ins-topbar.compact { align-items: center; padding: 11px 18px; }
.crumb { font-size: 11.5px; color: var(--sop-muted); }
.crumb b { font-weight: 500; color: var(--sop-ink-2); }
.ins-title-row { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.ins-title-row h1 { font-family: var(--sop-serif); font-size: 17px; font-weight: 600; margin: 0; display: flex; align-items: center; gap: 8px; letter-spacing: 0.02em; }
.ins-beta { font-family: var(--sop-mono); font-size: 10px; padding: 2px 6px; border-radius: 999px; background: var(--sop-moss-tint); color: var(--sop-moss); font-weight: 600; letter-spacing: 0.14em; }
.ins-sub { margin: 5px 0 0; font-size: 12px; color: var(--sop-muted); }
.ins-topbar-actions { display: flex; align-items: center; gap: 8px; flex: none; }
/* 工具条：与设计稿 .toolbar 同规格（搜索 + 胶囊 + 右侧视图切换与新建）；
   横向留白由页面 padding 统一提供，这里只留与简报同档的 16px 下边距 */
.ins-toolbar {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  flex-wrap: wrap;
  padding: 0 0 var(--app-space-4);
}

.ins-search {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 250px;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  color: var(--sop-muted);

  &:focus-within {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 6%, transparent);
  }
}

.ins-search input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: 0;
  background: transparent;
  font: inherit;
  font-size: var(--app-text-sm);
  color: var(--sop-ink);
}

.ins-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 11px;
  border: 1px solid var(--sop-line);
  border-radius: var(--app-radius-md);
  background: var(--sop-card);
  font-size: var(--app-text-xs);
  color: var(--sop-ink-2);
  transition:
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;

  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }

  &.is-on {
    border-color: color-mix(in srgb, var(--sop-moss) 35%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
  }
}

/* 下拉胶囊：隐去原生箭头，换成与纸感一致的内联三角 */
.ins-select {
  appearance: none;
  padding-right: 26px;
  background-image: url("data:image/svg+xml;charset=utf-8,%3Csvg xmlns='http://www.w3.org/2000/svg' width='8' height='5' viewBox='0 0 8 5'%3E%3Cpath d='M1 1l3 3 3-3' fill='none' stroke='%238b9088' stroke-width='1.2' stroke-linecap='round'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 10px center;
  cursor: pointer;
}

.ins-sep {
  width: 1px;
  height: 18px;
  margin: 0 3px;
  background: var(--sop-line);
}

.ins-meta {
  font-family: var(--sop-mono);
  font-size: var(--app-text-2xs);
  letter-spacing: 0.04em;
  color: var(--sop-muted);
}

.ins-mode { display: inline-flex; flex: none; padding: 2px; background: var(--sop-surface-soft); border: 1px solid var(--sop-line); border-radius: var(--app-radius-md); gap: 2px; }.ins-mode button { height: 26px; padding: 0 11px; border-radius: var(--app-radius-sm); border: 0; background: transparent; font-size: 12px; color: var(--sop-muted); display: inline-flex; align-items: center; gap: 5px; cursor: pointer; }
.ins-mode button.on { background: var(--sop-moss-tint); color: var(--sop-moss); font-weight: 500; box-shadow: none; }
.ins-dot { width: 5px; height: 5px; border-radius: 50%; background: var(--sop-moss); }
.ins-gate { display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 10px; border-radius: 999px; background: var(--sop-moss-tint); color: var(--sop-moss); font-size: 11px; font-weight: 500; }
.ins-gate.warn { background: var(--sop-amber-bg); color: var(--sop-amber); }
.ins-btn { display: inline-flex; align-items: center; justify-content: center; gap: 6px; height: 32px; padding: 0 13px; border: 1px solid var(--sop-line); border-radius: 8px; background: var(--sop-card); font-size: 12.5px; font-weight: 500; color: var(--sop-ink); cursor: pointer; white-space: nowrap; }
.ins-btn:hover { border-color: var(--sop-line-2); color: var(--sop-ink); }
.ins-btn.primary { background: var(--sop-moss); border-color: var(--sop-moss); color: #fff; box-shadow: none; }
.ins-btn.primary:hover { background: var(--sop-moss-bright); border-color: var(--sop-moss-bright); color: #fff; filter: none; }
.ins-btn.ghost { background: transparent; border-color: transparent; color: var(--sop-ink-2); }
.ins-btn.ghost:hover { background: var(--sop-surface-soft); color: var(--sop-ink); }
.ins-btn.ghost.danger { color: var(--sop-red); }
.ins-btn.danger { background: var(--sop-red); border-color: var(--sop-red); color: #fff; }
.ins-btn.danger:hover { background: #9a3a27; border-color: #9a3a27; color: #fff; }
.ins-btn.small.danger { background: transparent; border-color: color-mix(in srgb, var(--sop-red) 28%, transparent); color: var(--sop-red); }
.ins-btn.small.danger:hover { background: var(--sop-red-bg); border-color: color-mix(in srgb, var(--sop-red) 45%, transparent); color: var(--sop-red); }
.ins-btn.small { height: 27px; padding: 0 9px; font-size: 11.5px; border-radius: 6px; }
.ins-btn[disabled] { opacity: 0.45; pointer-events: none; }
.ins-icon-btn { width: 28px; height: 28px; border: 0; border-radius: 8px; background: transparent; color: var(--sop-muted); display: grid; place-items: center; cursor: pointer; }
.ins-icon-btn:hover { background: var(--sop-surface-soft); color: var(--sop-ink); }
.ins-tag { display: inline-flex; align-items: center; gap: 4px; padding: 2px 7px; border-radius: 999px; font-size: 10.5px; line-height: 1.6; background: var(--sop-surface-soft); color: var(--sop-ink-2); font-weight: 500; white-space: nowrap; }
.ins-tag.green { background: var(--sop-moss-tint); color: var(--sop-moss); }
.ins-tag.amber { background: var(--sop-amber-bg); color: var(--sop-amber); }
.ins-tag.red { background: var(--sop-red-bg); color: var(--sop-red); }
.ins-tag.outline { background: transparent; border: 1px solid var(--sop-line); color: var(--sop-muted); }
.ins-tag.tiny { padding: 0 5px; font-size: 9px; }
.ins-tag.fit { justify-self: start; }

/* 主题清单 + 详情：228 固定窄栏 + 自适应详情（对照设计稿 .themes） */
.home-grid { display: grid; grid-template-columns: 228px minmax(0, 1fr); gap: 14px; flex: 1; min-height: 0; padding: 0 0 var(--app-space-4); overflow: hidden; }
.theme-pane { display: flex; flex-direction: column; min-height: 0; border: 1px solid var(--sop-line); border-radius: var(--app-radius-lg); background: var(--sop-card); overflow: hidden; }
.pane-head { display: flex; align-items: center; padding: 10px 12px 8px; border-bottom: 1px solid var(--sop-line); font-family: var(--sop-mono); font-size: var(--app-text-2xs); letter-spacing: 0.16em; color: var(--sop-muted); }
.pane-head span { font-family: var(--sop-mono); font-size: 11px; font-weight: 400; color: var(--sop-muted); }
.pane-head span:last-child { margin-left: auto; color: var(--sop-line-2); }
.search { display: flex; align-items: center; gap: 6px; margin: 8px 12px; padding: 0 9px; height: 30px; border: 1px solid var(--sop-line); border-radius: 8px; color: var(--sop-muted); background: var(--sop-card); }
.search:focus-within { border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 6%, transparent); }
.search input { flex: 1; min-width: 0; border: 0; background: transparent; font-size: 12px; color: var(--sop-ink); outline: none; }
.table-search { margin: 0; width: 200px; }
.theme-scroll { flex: 1; min-height: 0; overflow-y: auto; padding: 0 0 var(--app-space-2); .subtle-scrollbar(); }
.list-label { display: flex; align-items: center; justify-content: space-between; padding: 10px 12px 4px; font-family: var(--sop-mono); font-size: var(--app-text-2xs); letter-spacing: 0.14em; color: var(--sop-line-2); }
/* 维度卡：2×2 纸卡，名称 + 口径说明，评分只作右上角小注 */
.dimgrid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 7px; }
.dimcard { padding: 8px 10px; border: 1px solid var(--sop-line); border-radius: var(--app-radius-md); background: var(--sop-card); }
.dimcard b { display: flex; align-items: center; gap: 6px; font-size: var(--app-text-xs); font-weight: 500; color: var(--sop-ink); }
.dimcard span { display: block; margin-top: 3px; font-size: var(--app-text-2xs); line-height: 1.7; color: var(--sop-muted); }
.dimcard .dimscale { margin-left: auto; flex: none; font-family: var(--sop-mono); font-size: var(--app-text-2xs); font-style: normal; font-weight: 400; color: var(--sop-line-2); }
.theme-item { position: relative; display: flex; align-items: center; gap: 9px; width: 100%; padding: 7px 12px; border-top: 1px solid var(--sop-line); background: transparent; text-align: left; cursor: pointer; transition: background var(--app-motion-fast) ease; }
.theme-item:hover { background: var(--sop-surface-soft); }
.theme-item.is-active { background: var(--sop-moss-tint); }
.theme-item.is-active::before { content: ''; position: absolute; left: 0; top: 9px; bottom: 9px; width: 2px; border-radius: var(--app-radius-xs); background: var(--sop-moss); }
.theme-glyph { width: 24px; height: 24px; flex: none; display: grid; place-items: center; border: 1px solid var(--sop-line); border-radius: var(--app-radius-sm); background: var(--sop-card); font-family: var(--sop-serif); color: var(--sop-ink-2); }
.theme-item.is-active .theme-glyph { border-color: color-mix(in srgb, var(--sop-moss) 30%, transparent); color: var(--sop-moss); background: var(--sop-card); }
.theme-copy { min-width: 0; flex: 1; display: block; overflow: hidden; }
.theme-name { display: flex; align-items: center; gap: 5px; min-width: 0; font-size: 12.5px; font-weight: 500; color: var(--sop-ink); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.theme-name .ins-tag { flex: none; }
.theme-desc { display: none; width: 100%; margin-top: 2px; font-size: 11px; color: var(--sop-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.theme-meta { margin-top: 4px; display: flex; align-items: center; gap: 6px; font-family: var(--sop-mono); font-size: 10px; letter-spacing: 0.02em; color: var(--sop-muted); }
.dot { width: 5px; height: 5px; border-radius: 50%; background: var(--sop-line-2); }
.dot.run { background: var(--sop-moss); box-shadow: 0 0 0 3px var(--sop-moss-tint); }

.detail-pane { flex: 1; min-width: 0; overflow-y: auto; .subtle-scrollbar(); }
.detail-inner { max-width: none; padding: 15px 17px; border: 1px solid var(--sop-line); border-radius: var(--app-radius-lg); background: var(--sop-card); box-shadow: var(--sop-shadow-panel); }
.detail-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; }
.detail-title { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.detail-title h2 { font-family: var(--sop-serif); font-size: 20px; font-weight: 600; margin: 0; letter-spacing: 0.02em; color: var(--sop-ink); }
.detail-desc { margin-top: 8px; font-size: 12.5px; line-height: 1.7; color: var(--sop-ink-2); max-width: 640px; }
.detail-actions { display: flex; gap: 8px; flex: none; }
.meta-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 1px; margin-top: 13px; border: 1px solid var(--sop-line); border-radius: var(--app-radius-sm); background: var(--sop-line); overflow: hidden; }
.meta-strip div { display: flex; flex-direction: column; gap: 3px; background: var(--sop-card); padding: 8px 10px; }
.meta-strip span { font-family: var(--sop-mono); font-size: var(--app-text-2xs); letter-spacing: 0.1em; color: var(--sop-muted); }
.meta-strip b { font-family: var(--sop-mono); font-size: var(--app-text-sm); font-weight: 500; font-variant-numeric: tabular-nums; color: var(--sop-ink); }
.scope-card { margin-top: 14px; padding: 13px 14px; border: 1px solid var(--sop-line); border-radius: 10px; display: flex; align-items: center; gap: 12px; }
.scope-main { flex: 1; min-width: 0; }
.scope-main b { font-size: 12.5px; }
.scope-main p { margin: 3px 0 0; font-size: 11.5px; color: var(--sop-muted); }
/* 上次报告后文档有更新的提醒条：只提示，不阻断任何操作 */
.stale-bar { margin-top: 10px; padding: 10px 13px; border-radius: 10px; display: flex; align-items: center; gap: 9px; font-size: 11.5px; line-height: 1.6; color: var(--sop-ink-2); background: var(--sop-amber-bg, #fff7e6); border: 1px solid var(--sop-amber-3, #f5c26b); }
.stale-bar span { flex: 1; min-width: 0; }
.stale-bar b { font-weight: 600; }
.section-title { display: flex; align-items: center; gap: 9px; margin: 15px 0 8px; font-family: var(--sop-mono); font-size: var(--app-text-2xs); letter-spacing: 0.16em; font-weight: 400; color: var(--sop-muted); }
.section-title .count { font-family: var(--sop-mono); font-size: 11px; color: var(--sop-muted); font-weight: 400; }
.section-title::after { content: ''; flex: 1; height: 1px; background: var(--sop-line); }
.section-title .right { margin-left: auto; font-size: 11.5px; font-weight: 400; color: var(--sop-muted); }
.dim-table { border: 1px solid var(--sop-line); border-radius: 10px; overflow: hidden; }
.dim-row { display: grid; grid-template-columns: 150px 1fr 130px; gap: 12px; padding: 10px 13px; border-bottom: 1px solid var(--sop-line); font-size: 12px; align-items: center; }
.dim-row:last-child { border-bottom: 0; }
.dim-row.head { background: var(--sop-surface-soft); font-size: 10.5px; color: var(--sop-muted); }
.dim-row b { font-weight: 500; }
.dim-row span { color: var(--sop-ink-2); line-height: 1.6; }
.reps { border-top: 1px solid var(--sop-line); }
.report-row { display: flex; align-items: center; gap: 10px; padding: 8px 4px; border-bottom: 1px solid var(--sop-line); font-size: 11.5px; cursor: pointer; }
.report-row:hover { background: var(--sop-surface-soft); }
.report-row .date { width: 68px; flex: none; font-family: var(--sop-mono); font-size: 9.5px; color: var(--sop-muted); font-variant-numeric: tabular-nums; }
.report-row .name { flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; font-weight: 500; color: var(--sop-ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.report-row .facts { flex: none; font-size: 9.5px; color: var(--sop-line-2); }
.report-row .open { flex: none; font-size: 9.5px; color: var(--sop-moss); }
.empty-box { margin-top: 10px; padding: 26px; border: 1px dashed var(--sop-line); border-radius: 10px; text-align: center; color: var(--sop-muted); font-size: 12px; }
.empty-box b { display: block; font-size: 12.5px; color: var(--sop-ink-2); margin-bottom: 4px; }
.privacy-note { margin-top: 22px; display: flex; gap: 8px; padding: 10px 12px; border-radius: 9px; background: var(--sop-surface-soft); color: var(--sop-muted); font-size: 11px; line-height: 1.7; }

.run-body { padding: 26px 30px; display: flex; gap: 24px; overflow-y: auto; .subtle-scrollbar(); }
.run-main { flex: 1; max-width: 760px; }
.stepper { display: flex; align-items: center; margin-bottom: 26px; }
.step { display: flex; align-items: center; gap: 8px; font-size: 11.5px; color: var(--sop-muted); white-space: nowrap; }
.step .num { width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; border: 1px solid var(--sop-line); font-size: 10.5px; background: var(--sop-card); }
.step.done { color: var(--sop-moss); }
.step.done .num { background: var(--sop-moss-tint); border-color: var(--sop-moss-tint); color: var(--sop-moss); }
.step.active { color: var(--sop-ink); font-weight: 500; }
.step.active .num { background: var(--sop-moss); border-color: var(--sop-moss); color: #fff; }
.step-line { flex: 1; height: 1px; background: var(--sop-line); margin: 0 10px; }
.step-line.done { background: var(--sop-moss-bright); }
.run-card { border: 1px solid var(--sop-line); border-radius: 12px; padding: 18px; }
.run-card-head { display: flex; align-items: center; justify-content: space-between; }
.run-card-head b { font-size: 13px; }
.run-card-head span { font-size: 11.5px; color: var(--sop-muted); font-variant-numeric: tabular-nums; }
.bar { height: 6px; border-radius: 99px; background: var(--sop-surface-soft); margin-top: 12px; overflow: hidden; }
.bar i { display: block; height: 100%; border-radius: 99px; background: linear-gradient(90deg, var(--sop-moss-bright), var(--sop-moss)); transition: width 0.4s ease; }
.run-stats { display: flex; gap: 20px; margin-top: 12px; font-size: 11px; color: var(--sop-muted); }
.run-stats b { color: var(--sop-ink-2); font-weight: 500; }
.log { margin-top: 16px; padding: 12px; border-radius: 9px; background: var(--sop-surface-soft); font-size: 11px; line-height: 1.9; color: var(--sop-ink-2); font-family: var(--app-font-family-mono); max-height: 180px; overflow-y: auto; }
.log .t { color: var(--sop-muted); margin-right: 8px; }
.run-aside { width: 260px; flex: none; }
.tip-card { border: 1px solid var(--sop-line); border-radius: 12px; padding: 14px; font-size: 11.5px; line-height: 1.8; color: var(--sop-ink-2); }
.tip-card + .tip-card { margin-top: 12px; }
.tip-card b { display: block; font-size: 12px; color: var(--sop-ink); margin-bottom: 6px; }

.evidence-page { display: flex; flex-direction: column; flex: 1; min-height: 0; }
.evidence-toolbar { display: flex; align-items: center; gap: 8px; padding: 12px 22px; border-bottom: 1px solid var(--sop-line); flex-wrap: wrap; }
.chip { height: 27px; padding: 0 10px; border-radius: 999px; border: 1px solid var(--sop-line); background: var(--sop-card); font-size: 11.5px; color: var(--sop-ink-2); display: inline-flex; align-items: center; gap: 5px; cursor: pointer; }
.chip.on { background: var(--sop-moss-tint); border-color: var(--sop-moss-tint); color: var(--sop-moss); font-weight: 500; }
.chip .n { font-size: 10px; color: var(--sop-muted); }
.evidence-wrap { flex: 1; overflow: auto; padding: 0 22px; .subtle-scrollbar(); }
table.ev { width: 100%; border-collapse: collapse; font-size: 12px; }
table.ev th { position: sticky; top: 0; background: var(--sop-card); text-align: left; font-size: 10.5px; font-weight: 500; color: var(--sop-muted); padding: 9px 8px; border-bottom: 1px solid var(--sop-line); z-index: 1; }
table.ev td { padding: 11px 8px; border-bottom: 1px solid var(--sop-line); vertical-align: top; }
table.ev tr.is-excluded td { color: var(--sop-muted); }
table.ev tr.is-excluded .q { text-decoration: line-through; text-decoration-color: var(--sop-line-2); }
.q { line-height: 1.6; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.src { font-size: 10.5px; color: var(--sop-muted); line-height: 1.6; }
.src b { font-weight: 500; color: var(--sop-ink-2); }
.link-btn { margin-top: 4px; padding: 0; border: 0; background: none; font-size: 10px; color: var(--sop-muted); text-decoration: underline; cursor: pointer; }
.link-btn:hover { color: var(--sop-moss); }
.chk { width: 15px; height: 15px; border-radius: 4px; border: 1.5px solid var(--sop-line-2); display: inline-grid; place-items: center; background: var(--sop-card); cursor: pointer; color: #fff; }
.chk.on { background: var(--sop-moss); border-color: var(--sop-moss); }
.evidence-foot { display: flex; align-items: center; gap: 14px; padding: 12px 22px; border-top: 1px solid var(--sop-line); }
.evidence-foot .stat { font-size: 11.5px; color: var(--sop-ink-2); }
.evidence-foot .stat b { font-weight: 600; color: var(--sop-ink); }
.foot-hint { font-size: 10.5px; color: var(--sop-muted); }

.report-layout { flex: 1; min-height: 0; display: flex; }
.report-scroll { flex: 1; overflow-y: auto; min-width: 0; .subtle-scrollbar(); }
.report { max-width: 780px; margin: 0 auto; padding: 30px 28px 70px; }
.report-cover { padding-bottom: 18px; border-bottom: 1px solid var(--sop-line); }
.snapshot { display: inline-flex; align-items: center; gap: 5px; padding: 2px 8px; border-radius: 999px; background: var(--sop-surface-soft); color: var(--sop-ink-2); font-size: 10px; margin-bottom: 12px; }
.report-cover h1 { font-size: 24px; font-weight: 600; margin: 0; letter-spacing: -0.02em; }
.report-meta { margin-top: 8px; font-size: 11px; color: var(--sop-muted); display: flex; gap: 6px; flex-wrap: wrap; }
.disclaimer { margin-top: 14px; padding: 9px 11px; border-radius: 8px; background: var(--sop-surface-soft); font-size: 11px; line-height: 1.7; color: var(--sop-muted); }
.r-sec { margin-top: 30px; }
.r-sec-head { display: flex; align-items: baseline; gap: 8px; margin-bottom: 12px; }
.r-sec-head .idx { font-size: 10.5px; color: var(--sop-moss); font-weight: 600; letter-spacing: 0.06em; }
.r-sec-head h2 { font-size: 15px; font-weight: 600; margin: 0; }
.r-sec-head .aside { margin-left: auto; font-size: 10.5px; color: var(--sop-muted); }
.cov-note { font-size: 12px; line-height: 1.8; color: var(--sop-ink-2); }
.finding { border: 1px solid var(--sop-line); border-left: 3px solid var(--sop-moss); border-radius: 0 9px 9px 0; padding: 13px 14px; margin-bottom: 10px; }
.finding.inferred { border-left-color: var(--sop-amber); }
.finding-head { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.finding-head h3 { font-size: 13px; font-weight: 600; line-height: 1.5; margin: 0; }
.finding p { margin: 7px 0 0; font-size: 12.5px; line-height: 1.8; color: var(--sop-ink-2); }
.refs { display: flex; gap: 5px; margin-top: 9px; flex-wrap: wrap; }
.ref { font-size: 10px; padding: 1px 6px; border-radius: 5px; background: var(--sop-surface-soft); color: var(--sop-ink-2); }
blockquote { margin: 0 0 10px; padding: 11px 13px; border-left: 2px solid var(--sop-line); background: var(--sop-surface-soft); border-radius: 0 8px 8px 0; font-size: 12.5px; line-height: 1.75; color: var(--sop-ink-2); }
.quote-src { display: block; margin-top: 6px; font-size: 10.5px; color: var(--sop-muted); }
.bullet { display: flex; gap: 8px; font-size: 12.5px; line-height: 1.8; color: var(--sop-ink-2); margin-bottom: 8px; }
.bullet i { width: 4px; height: 4px; border-radius: 50%; background: var(--sop-line-2); margin-top: 9px; flex: none; }
.score-row { display: grid; grid-template-columns: 96px 1fr 92px; gap: 12px; align-items: center; margin-bottom: 11px; font-size: 12px; }
.score-track { height: 6px; border-radius: 99px; background: var(--sop-surface-soft); overflow: hidden; }
.score-track i { display: block; height: 100%; border-radius: 99px; background: linear-gradient(90deg, var(--sop-moss-bright), var(--sop-moss)); }
.score-val { text-align: right; font-size: 11px; color: var(--sop-ink-2); font-variant-numeric: tabular-nums; }
.scale-note { margin-top: 4px; font-size: 10.5px; color: var(--sop-muted); }
.conclusion { padding: 16px 18px; border-radius: 10px; background: var(--sop-moss-tint); border: 1px solid var(--sop-moss-tint); }
.conclusion p { font-size: 12.5px; line-height: 1.95; color: var(--sop-ink-2); margin: 0 0 10px; }
.conclusion p:last-of-type { margin-bottom: 0; }
.conclusion p.lead { font-size: 14px; line-height: 1.9; font-weight: 500; color: var(--sop-ink); }
.conclusion .basis { margin-top: 12px; padding-top: 9px; border-top: 1px dashed var(--sop-moss-tint); font-size: 10.5px; line-height: 1.7; color: var(--sop-muted); }
.action { display: flex; gap: 10px; padding: 11px 12px; border: 1px solid var(--sop-line); border-radius: 9px; margin-bottom: 8px; font-size: 12.5px; line-height: 1.7; }
.action .n { width: 19px; height: 19px; flex: none; border-radius: 50%; background: var(--sop-moss-tint); color: var(--sop-moss); display: grid; place-items: center; font-size: 10px; font-weight: 600; margin-top: 1px; }

.ask-rail { width: 332px; flex: none; border-left: 1px solid var(--sop-line); display: flex; flex-direction: column; min-height: 0; background: var(--sop-surface-soft); }
.ask-head { padding: 14px 16px 10px; border-bottom: 1px solid var(--sop-line); }
.ask-head b { font-size: 12.5px; display: flex; align-items: center; gap: 6px; }
.ask-head p { margin: 4px 0 0; font-size: 10.5px; color: var(--sop-muted); line-height: 1.6; }
.rail-tabs { display: flex; gap: 4px; padding: 8px 12px; border-bottom: 1px solid var(--sop-line); }
.rail-tab { flex: 1; height: 26px; border: 1px solid transparent; border-radius: 7px; background: transparent; font-size: 11.5px; color: var(--sop-muted); cursor: pointer; }
.rail-tab:hover { color: var(--sop-ink); }
.rail-tab.is-on { background: var(--sop-card); border-color: var(--sop-line); color: var(--sop-moss); font-weight: 600; box-shadow: var(--sop-shadow-panel); }
.rail-nav-panel { flex: 1; min-height: 0; overflow-y: auto; padding-bottom: 12px; .subtle-scrollbar(); }
.toc { padding: 10px 16px; border-bottom: 1px solid var(--sop-line); }
.toc a { display: block; font-size: 11.5px; color: var(--sop-ink-2); text-decoration: none; padding: 4px 0; }
.toc a:hover { color: var(--sop-moss); }
.chat { flex: 1; min-height: 200px; overflow-y: auto; padding: 14px 16px; display: flex; flex-direction: column; gap: 12px; .subtle-scrollbar(); }
.msg { font-size: 12px; line-height: 1.75; }
.msg.ai .ai-name { font-size: 10px; color: var(--sop-muted); margin-bottom: 4px; }
.msg.ai .ai-body { background: var(--sop-card); border: 1px solid var(--sop-line); border-radius: 2px 10px 10px 10px; padding: 9px 11px; color: var(--sop-ink-2); white-space: pre-wrap; }
.msg.user { align-self: flex-end; max-width: 85%; background: var(--sop-moss-tint); color: var(--sop-ink); padding: 8px 10px; border-radius: 10px 10px 2px 10px; white-space: pre-wrap; }
.ask-input { padding: 10px 12px; border-top: 1px solid var(--sop-line); background: var(--sop-card); }
.ask-box { display: flex; align-items: flex-end; gap: 6px; border: 1px solid var(--sop-line); border-radius: 10px; padding: 6px 6px 6px 10px; }
.ask-box:focus-within { border-color: var(--sop-moss); box-shadow: 0 0 0 3px var(--sop-moss-tint); }
.ask-box textarea { flex: 1; min-width: 0; border: 0; resize: none; height: 40px; line-height: 1.6; font-size: 12px; background: transparent; outline: none; color: var(--sop-ink); font-family: inherit; }
.send { width: 26px; height: 26px; flex: none; border: 0; border-radius: 7px; background: var(--sop-moss); color: #fff; display: grid; place-items: center; cursor: pointer; }
.send[disabled] { opacity: 0.45; pointer-events: none; }
.src-box-wrap { padding: 0 16px; }
.src-box { border: 1px solid var(--sop-line); border-radius: 10px; padding: 11px 12px; margin-top: 10px; background: var(--sop-card); }
.src-box b { display: block; font-size: 11.5px; margin-bottom: 7px; }
.src-row { display: flex; align-items: center; font-size: 11px; color: var(--sop-ink-2); padding: 2px 0; }
.src-row em { margin-left: auto; font-style: normal; color: var(--sop-muted); font-size: 10.5px; }

.self-wrap { max-width: 860px; margin: 0 auto; padding: 24px 28px 60px; }
.self-hero { padding: 20px 22px; border-radius: 14px; background: var(--sop-moss-tint); border: 1px solid var(--sop-moss-tint); }
.self-hero .badges { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; margin-bottom: 12px; }
.portrait { font-size: 14.5px; line-height: 1.95; color: var(--sop-ink); margin: 0; }
.portrait :deep(strong) { font-weight: 600; color: var(--sop-moss); }
.self-hero .foot { margin-top: 12px; padding-top: 10px; border-top: 1px dashed var(--sop-moss-tint); font-size: 10.5px; line-height: 1.7; color: var(--sop-muted); }
.layer-nav { display: grid; grid-template-columns: repeat(7, 1fr); gap: 6px; margin-top: 14px; }
.layer-chip { border: 1px solid var(--sop-line); border-radius: 9px; padding: 8px 6px; background: var(--sop-card); text-align: center; text-decoration: none; color: inherit; display: block; }
.layer-chip:hover { border-color: var(--sop-moss); }
.layer-chip .n { font-size: 9px; color: var(--sop-muted); }
.layer-chip b { display: block; font-size: 11px; margin-top: 2px; font-weight: 500; color: var(--sop-ink-2); white-space: nowrap; }
.layer-chip .cov { display: block; margin-top: 6px; height: 3px; border-radius: 99px; background: var(--sop-surface-soft); overflow: hidden; }
.layer-chip .cov i { display: block; height: 100%; border-radius: 99px; background: var(--sop-moss); }
.layer-sec { margin-top: 24px; padding-top: 18px; border-top: 1px solid var(--sop-line); scroll-margin-top: 12px; }
.layer-head { display: flex; align-items: flex-start; gap: 10px; }
.layer-no { width: 28px; height: 28px; flex: none; border-radius: 8px; display: grid; place-items: center; background: var(--sop-moss-tint); color: var(--sop-moss); font-size: 11.5px; font-weight: 600; }
.layer-head h2 { font-size: 15px; font-weight: 600; margin: 0; }
.layer-head .q { margin-top: 3px; font-size: 10.5px; color: var(--sop-muted); }
.layer-head .cov-tag { margin-left: auto; flex: none; }
.layer-lead { margin: 10px 0 0; font-size: 12.5px; line-height: 1.9; color: var(--sop-ink-2); }
.ldim { border: 1px solid var(--sop-line); border-radius: 9px; padding: 10px 12px; margin-top: 8px; }
.ldim-head { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.ldim-head b { font-size: 12.5px; font-weight: 600; }
.ldim-head .src { margin-left: auto; font-size: 10px; color: var(--sop-muted); }
.ldim p { margin: 5px 0 0; font-size: 12px; line-height: 1.8; color: var(--sop-ink-2); }
.ldim.is-blank { background: var(--sop-surface-soft); border-style: dashed; }
.overview-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 9px; margin-top: 10px; }
.ov-card { border: 1px solid var(--sop-line); border-radius: 10px; padding: 12px; }
.ov-card .h { display: flex; align-items: center; gap: 6px; font-size: 12px; font-weight: 600; }
.ov-card p { margin: 6px 0 0; font-size: 12px; line-height: 1.8; color: var(--sop-ink-2); }
.ov-card .h a { margin-left: auto; font-size: 10px; font-weight: 400; color: var(--sop-muted); text-decoration: none; }
.ov-card .h a:hover { color: var(--sop-moss); }
.src-row.gate { color: var(--sop-moss); }
.src-row.gate em { color: var(--sop-moss); }
.cross-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 9px; margin-top: 10px; }
.cross { border: 1px solid var(--sop-line); border-radius: 10px; padding: 12px; }
.cross .t { font-size: 12px; font-weight: 600; }
.cross p { margin: 6px 0 0; font-size: 12px; line-height: 1.8; color: var(--sop-ink-2); }
.trio { width: 100%; border-collapse: collapse; font-size: 12px; margin-top: 10px; }
.trio th { background: var(--sop-surface-soft); text-align: left; font-size: 10.5px; color: var(--sop-muted); font-weight: 500; padding: 8px 10px; border-bottom: 1px solid var(--sop-line); }
.trio td { padding: 9px 10px; border-bottom: 1px solid var(--sop-line); vertical-align: top; line-height: 1.75; color: var(--sop-ink-2); }
.trio td b { color: var(--sop-ink); font-weight: 600; }
.gate-list { margin-top: 14px; border: 1px solid var(--sop-line); border-radius: 10px; overflow: hidden; background: var(--sop-card); }
.gate-row { display: flex; align-items: center; gap: 8px; padding: 9px 12px; border-bottom: 1px solid var(--sop-line); font-size: 12px; }
.gate-row:last-child { border-bottom: 0; }
.gate-row em { margin-left: auto; font-style: normal; font-size: 10.5px; color: var(--sop-muted); }

.mask { position: fixed; inset: 0; background: rgba(20, 24, 22, 0.38); display: flex; align-items: center; justify-content: center; z-index: 1200; padding: 24px; }
/* 新建主题弹窗遮罩：对齐「新建事项」弹窗的模态遮罩（压暗 + 轻微模糊） */
.mask-modal { background: rgba(22, 29, 24, 0.32); backdrop-filter: blur(3px); }
.modal { width: 560px; max-width: 100%; max-height: 88vh; background: var(--sop-card); border-radius: 16px; box-shadow: 0 24px 64px rgba(0, 0, 0, 0.24); display: flex; flex-direction: column; overflow: hidden; }
.modal.wide { width: 720px; }
.modal-head { display: flex; align-items: flex-start; gap: 10px; padding: 18px 20px 12px; }
.modal-head h3 { font-size: 15px; font-weight: 600; margin: 0; }
.modal-head p { margin: 4px 0 0; font-size: 11.5px; color: var(--sop-muted); line-height: 1.6; }
.modal-head .ins-icon-btn { margin-left: auto; }
.modal-body { padding: 0 20px 18px; overflow-y: auto; .subtle-scrollbar(); }
.modal-foot { display: flex; align-items: center; gap: 8px; padding: 12px 20px; border-top: 1px solid var(--sop-line); background: var(--sop-surface-soft); }
.modal-foot .hint { font-size: 10.5px; color: var(--sop-muted); }
.stat-grid { display: grid; grid-template-columns: repeat(5, 1fr); gap: 7px; margin-bottom: 16px; }
.stat-cell { border: 1px solid var(--sop-line); border-radius: 9px; padding: 9px 10px; }
.stat-cell span { font-size: 10px; color: var(--sop-muted); }
.stat-cell b { display: block; margin-top: 3px; font-size: 17px; font-weight: 600; font-variant-numeric: tabular-nums; }
.stat-cell.muted b { color: var(--sop-muted); }
.rule-list { border: 1px solid var(--sop-line); border-radius: 10px; overflow: hidden; margin-bottom: 14px; }
.rule { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border-bottom: 1px solid var(--sop-line); }
.rule:last-child { border-bottom: 0; }
.rule.clickable { cursor: pointer; }
.rule.clickable:hover { background: var(--sop-surface-soft); }
.radio { width: 15px; height: 15px; border-radius: 50%; border: 1.5px solid var(--sop-line-2); display: grid; place-items: center; flex: none; }
.radio.on { border-color: var(--sop-moss); }
.radio.on::after { content: ''; width: 7px; height: 7px; border-radius: 50%; background: var(--sop-moss); }
.run-list { border: 1px solid var(--sop-line); border-radius: 10px; overflow: hidden; }
.run-row { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border-bottom: 1px solid var(--sop-line); }
.run-row:last-child { border-bottom: 0; }
.run-copy { flex: 1; min-width: 0; }
.run-copy b { display: block; font-size: 12px; font-weight: 500; }
.run-copy span { display: block; margin-top: 2px; font-size: 10.5px; color: var(--sop-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rule-main { flex: 1; }
.rule-main b { display: block; font-size: 12px; font-weight: 500; }
.rule-main span { font-size: 10.5px; color: var(--sop-muted); line-height: 1.6; }
.switch { width: 32px; height: 18px; border-radius: 99px; background: var(--sop-track); position: relative; transition: 0.15s; flex: none; cursor: pointer; }
.switch::after { content: ''; position: absolute; top: 2px; left: 2px; width: 14px; height: 14px; border-radius: 50%; background: #fff; transition: 0.15s; box-shadow: 0 1px 2px rgba(0, 0, 0, 0.2); }
.switch.on { background: var(--sop-moss); }
.switch.on::after { transform: translateX(14px); }
/* 固定策略：保持「已开启」外观，但不接受点击 */
.switch.fixed { cursor: default; opacity: 0.9; }
.hint-box { display: flex; gap: 8px; padding: 9px 11px; border-radius: 9px; background: var(--sop-moss-tint); color: var(--sop-ink-2); font-size: 11px; line-height: 1.7; }
.field { margin-bottom: 12px; }
.field label { display: block; font-size: 11px; color: var(--sop-muted); margin-bottom: 5px; }
.field input, .field select, .field textarea { width: 100%; border: 1px solid var(--sop-line); border-radius: 8px; padding: 7px 9px; font-size: 12px; background: var(--sop-card); color: var(--sop-ink); outline: none; box-sizing: border-box; font-family: inherit; }
.field textarea { resize: vertical; line-height: 1.7; }
.field input:focus, .field textarea:focus { border-color: var(--sop-moss); }
/* AI 辅助创建：需求描述 + 参考内置模板 */
.suggest-card { border: 1px solid var(--sop-line); border-radius: 10px; padding: 11px 12px; margin-bottom: 14px; background: var(--sop-surface-soft); }
.suggest-head { display: flex; align-items: center; gap: 6px; font-size: 12px; color: var(--sop-moss); margin-bottom: 8px; }
.suggest-head span { font-weight: 400; font-size: 10.5px; color: var(--sop-muted); line-height: 1.6; }
.suggest-card textarea { width: 100%; resize: vertical; font-size: 12px; line-height: 1.7; border: 1px solid var(--sop-line); border-radius: 8px; padding: 7px 9px; background: var(--sop-card); color: var(--sop-ink); outline: none; box-sizing: border-box; font-family: inherit; }
.suggest-card textarea:focus { border-color: var(--sop-moss); }
.suggest-foot { display: flex; align-items: center; gap: 8px; margin-top: 8px; }
.suggest-hint { flex: 1; font-size: 10.5px; color: var(--sop-muted); line-height: 1.6; }
.preset-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 10px; padding-top: 9px; border-top: 1px dashed var(--sop-line); }
.preset-row > span { font-size: 10.5px; color: var(--sop-muted); margin-right: 2px; }
.preset-chip { display: inline-flex; align-items: center; gap: 4px; height: 24px; padding: 0 9px; border: 1px solid var(--sop-line); border-radius: 999px; background: var(--sop-card); font-size: 11px; color: var(--sop-ink-2); cursor: pointer; }
.preset-chip:hover { border-color: var(--sop-moss); color: var(--sop-moss); }
.spinning { animation: ins-spin 1s linear infinite; }
@keyframes ins-spin { to { transform: rotate(360deg); } }
.dim-edit { display: grid; grid-template-columns: 1fr 1.6fr 88px 24px; gap: 6px; margin-bottom: 6px; align-items: center; }
.dim-edit input, .dim-edit select { width: 100%; border: 1px solid var(--sop-line); border-radius: 7px; padding: 6px 8px; font-size: 11.5px; background: var(--sop-card); color: var(--sop-ink); box-sizing: border-box; }
.shield { width: 40px; height: 40px; border-radius: 12px; background: var(--sop-moss-tint); color: var(--sop-moss); display: grid; place-items: center; margin-bottom: 12px; }
.priv-list { display: flex; flex-direction: column; gap: 9px; margin: 12px 0 14px; }
.priv-item { display: flex; gap: 8px; font-size: 11.5px; line-height: 1.7; color: var(--sop-ink-2); }
.confirm-line { display: flex; align-items: flex-start; gap: 7px; font-size: 11.5px; color: var(--sop-ink-2); padding: 9px 11px; border-radius: 8px; background: var(--sop-surface-soft); cursor: pointer; }
.confirm-line .box { width: 14px; height: 14px; border: 1.5px solid var(--sop-line-2); border-radius: 4px; margin-top: 2px; display: grid; place-items: center; background: var(--sop-card); flex: none; color: #fff; }
.confirm-line .box.on { background: var(--sop-moss); border-color: var(--sop-moss); }
/* 导出脱敏：三列词表，窄屏折叠为一列 */
.mask-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; margin: 4px 0 12px; }
.mask-field { display: flex; flex-direction: column; gap: 6px; }
.mask-field > span { display: flex; flex-direction: column; gap: 2px; font-size: 11.5px; font-weight: 600; color: var(--sop-ink); }
.mask-field em { font-style: normal; font-weight: 400; font-size: 10.5px; color: var(--sop-muted); }
.mask-field textarea { min-height: 76px; resize: vertical; font-size: 12.5px; line-height: 1.6; border: 1px solid var(--sop-line); border-radius: 8px; padding: 8px 10px; background: var(--sop-card); color: var(--sop-ink); outline: none; box-sizing: border-box; }
.mask-field textarea:focus { border-color: var(--sop-moss); }
.mask-hint { margin: 10px 0 0; font-size: 10.5px; line-height: 1.7; color: var(--sop-muted); }

/* 断点按内容区自身宽度判断（容器查询只对容器后代生效，弹窗不在此列） */
@container insight (max-width: 1100px) {
  .ask-rail { width: 280px; }
  .overview-grid, .cross-grid { grid-template-columns: 1fr; }
  .layer-nav { grid-template-columns: repeat(4, 1fr); }
  .run-aside { width: 220px; }
  .detail-inner { padding: 12px 14px; }
}

@container insight (max-width: 860px) {
  .report-layout { flex-direction: column; }
  .ask-rail {
    width: auto;
    flex: none;
    max-height: 320px;
    border-left: 0;
    border-top: 1px solid var(--sop-line);
  }
  .report { padding: 22px 18px 48px; }
  .run-body { flex-direction: column; padding: 20px; gap: 16px; }
  .run-main { max-width: none; }
  .run-aside { width: auto; }
  .self-wrap { padding: 18px 16px 40px; }
  .dim-row { grid-template-columns: 110px 1fr; }
  .dim-row > :last-child { grid-column: 2; }
  .score-row { grid-template-columns: 76px 1fr; }
  .score-val { grid-column: 2; text-align: left; }
  .layer-nav { grid-template-columns: repeat(2, 1fr); }
  .ins-topbar { flex-wrap: wrap; padding: 14px 16px 12px; }
  .ins-topbar-actions { flex-wrap: wrap; }
}

@container insight (max-width: 620px) {
  /* 仅极窄内容区才把主题清单下沉，其余宽度保持设计稿「左清单 + 右详情」的主构图 */
  .home-grid { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); }
  .theme-pane { max-height: 240px; border-bottom: 1px solid var(--sop-line); }
  .ins-topbar-actions { width: 100%; }
  .meta-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .scope-card { flex-wrap: wrap; }
  .table-search { width: 100%; }
}

/* 弹窗不在容器内，按视口宽度折叠内部网格 */
@media (max-width: 1024px) {
  .mask-grid { grid-template-columns: 1fr; }
  .stat-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .dim-edit { grid-template-columns: 1fr 1fr 24px; }
  .dim-edit > :nth-child(3) { grid-column: 1 / 3; }
}

/* 容器自身不参与自身的容器查询，内边距压缩退化为视口断点 */
@media (max-width: 820px) {
  .ins { padding: var(--app-space-3); }
  .modal, .modal.wide { width: 100%; }
}

/* ================= 自我洞悉历史版本（对齐 insight-self-history-prototype） ================= */
.self-home-scroll { flex: 1; min-height: 0; overflow-y: auto; .subtle-scrollbar(); }
.self-home-inner { max-width: 1360px; margin: 0 auto; padding-bottom: 32px; }
.self-detail-host { flex: 1; min-height: 0; display: flex; flex-direction: column; }

/* 我的改变：入口条 */
.change-entry { position: relative; display: flex; align-items: center; gap: 12px; margin: 0 0 12px; padding: 13px 16px; border: 1px solid var(--sop-line); border-radius: 12px; background: var(--sop-card); box-shadow: var(--sop-shadow-panel); overflow: hidden; }
.change-entry.is-ready { border-color: color-mix(in srgb, var(--sop-moss) 30%, transparent); background: linear-gradient(90deg, color-mix(in srgb, var(--sop-moss-tint) 85%, transparent), var(--sop-card) 62%); }
.change-entry.is-locked { background: var(--sop-surface-soft); border-style: dashed; box-shadow: none; }
.ce-icon { width: 36px; height: 36px; flex: none; border-radius: 10px; display: grid; place-items: center; background: var(--sop-moss-tint); color: var(--sop-moss); border: 1px solid color-mix(in srgb, var(--sop-moss) 18%, transparent); }
.change-entry.is-locked .ce-icon { background: var(--sop-card); color: var(--sop-muted); border-color: var(--sop-line); }
.ce-main { flex: 1; min-width: 0; }
.ce-title { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; font-family: var(--sop-serif); font-size: 15px; font-weight: 600; letter-spacing: 0.02em; }
.ce-main p { margin: 4px 0 0; font-size: 11.5px; line-height: 1.7; color: var(--sop-muted); }
.ce-main p b { color: var(--sop-ink-2); font-weight: 500; }
.ce-side { flex: none; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: flex-end; }
.ce-progress { font-family: var(--sop-mono); font-size: 10px; color: var(--sop-muted); white-space: nowrap; }
.change-entry.is-ready .ce-progress { color: var(--sop-moss); }
.ce-lockbar { position: absolute; left: 0; right: 0; bottom: 0; height: 2px; background: var(--sop-surface-soft); }
.ce-lockbar i { display: block; height: 100%; background: var(--sop-amber); border-radius: 0 2px 2px 0; }

/* 历史版本卡片 */
.vgrid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.vcard { position: relative; display: flex; flex-direction: column; gap: 9px; padding: 15px 16px 13px; border: 1px solid var(--sop-line); border-radius: 12px; background: var(--sop-card); box-shadow: var(--sop-shadow-panel); cursor: pointer; transition: border-color 0.18s, box-shadow 0.18s, transform 0.18s; text-align: left; }
.vcard:hover { border-color: var(--sop-line-2); box-shadow: 0 14px 30px -26px rgba(22, 29, 24, 0.65); transform: translateY(-1.5px); }
.vcard.is-latest { border-color: color-mix(in srgb, var(--sop-moss) 32%, transparent); background: linear-gradient(180deg, color-mix(in srgb, var(--sop-moss-tint) 72%, transparent), var(--sop-card) 44%); }
.vcard-top { display: flex; align-items: center; gap: 7px; }
.vchip { display: inline-flex; align-items: center; height: 20px; padding: 0 8px; border-radius: 6px; background: var(--sop-ink); color: #fff; font-family: var(--sop-mono); font-size: 10px; letter-spacing: 0.04em; }
.vcard.is-latest .vchip { background: var(--sop-moss); }
.vcard-date { margin-left: auto; font-family: var(--sop-mono); font-size: 9.5px; color: var(--sop-muted); letter-spacing: 0.02em; font-variant-numeric: tabular-nums; }
.vcard-title { display: flex; align-items: baseline; gap: 7px; font-family: var(--sop-serif); font-size: 17px; font-weight: 600; letter-spacing: 0.02em; line-height: 1.3; }
.vcard-title small { font-family: var(--sop-mono); font-size: 9px; color: var(--sop-muted); letter-spacing: 0.12em; font-weight: 400; }
.vcard-meta { display: flex; flex-wrap: wrap; gap: 5px; }
.vmeta { display: inline-flex; align-items: center; gap: 5px; height: 20px; padding: 0 7px; border: 1px solid var(--sop-line); border-radius: 999px; font-size: 10px; color: var(--sop-ink-2); background: color-mix(in srgb, var(--sop-card) 72%, transparent); white-space: nowrap; }
.vmeta i { width: 4px; height: 4px; border-radius: 50%; background: var(--sop-moss); opacity: 0.8; flex: none; }
.vcard-portrait { margin: 0; font-size: 11.5px; line-height: 1.8; color: var(--sop-ink-2); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; min-height: 41px; }
.vcard-portrait :deep(strong) { font-weight: 600; color: var(--sop-moss); }
.vbars { display: grid; grid-template-columns: repeat(7, 1fr); gap: 6px; padding: 9px 0 8px; border-top: 1px dashed var(--sop-line); }
.vbar .k { display: flex; align-items: center; justify-content: space-between; font-family: var(--sop-mono); font-size: 8px; color: var(--sop-muted); letter-spacing: 0.02em; }
.vbar .track { height: 3px; border-radius: 99px; background: var(--sop-surface-soft); margin-top: 4px; overflow: hidden; }
.vbar .track i { display: block; height: 100%; border-radius: 99px; background: var(--sop-moss); }
.vbar.is-low .track i { background: var(--sop-amber); }
.vdelta { display: flex; gap: 6px; align-items: flex-start; font-size: 10.5px; line-height: 1.65; color: var(--sop-ink-2); padding: 7px 9px; border-radius: 7px; background: var(--sop-surface-soft); border: 1px solid var(--sop-line); }
.vdelta :deep(svg), .vdelta > :first-child { flex: none; margin-top: 2px; color: var(--sop-moss); }
.vdelta.is-base { color: var(--sop-muted); }
.vdelta.is-base > :first-child { color: var(--sop-muted); }
.vcard-foot { display: flex; align-items: center; gap: 6px; margin-top: 1px; }
.vopen { display: inline-flex; align-items: center; gap: 4px; font-size: 11.5px; color: var(--sop-moss); font-weight: 500; }
.vcard:hover .vopen :deep(svg) { transform: translateX(2px); }
.vcard.is-generating { cursor: default; border-style: dashed; border-color: color-mix(in srgb, var(--sop-moss) 35%, transparent); background: var(--sop-surface-soft); box-shadow: none; grid-column: 1 / -1; }
.vcard.is-generating:hover { transform: none; box-shadow: none; border-color: color-mix(in srgb, var(--sop-moss) 35%, transparent); }
.vgen-head { display: flex; align-items: center; gap: 7px; }
.vgenbar { height: 4px; border-radius: 99px; background: var(--sop-surface-soft); overflow: hidden; margin-top: 2px; }
.vgenbar i { display: block; height: 100%; width: 30%; border-radius: 99px; background: linear-gradient(90deg, var(--sop-moss-bright), var(--sop-moss)); animation: vgen-indet 1.6s ease-in-out infinite; }
@keyframes vgen-indet { 0% { transform: translateX(-110%); } 100% { transform: translateX(380%); } }
.vcard-note { font-size: 10.5px; line-height: 1.7; color: var(--sop-muted); margin: 0; }

/* 详情顶栏 / 封面 */
.detail-top { display: flex; align-items: center; gap: 10px; padding: 10px 18px; border-bottom: 1px solid var(--sop-line); background: color-mix(in srgb, var(--sop-card) 92%, transparent); backdrop-filter: blur(8px); flex: none; }
.detail-crumb { display: flex; align-items: center; gap: 8px; font-family: var(--sop-mono); font-size: 10px; letter-spacing: 0.1em; color: var(--sop-muted); white-space: nowrap; }
.detail-crumb b { color: var(--sop-ink-2); font-weight: 500; letter-spacing: 0.06em; }
.detail-crumb .sep { color: var(--sop-line-2); }
.detail-acts { margin-left: auto; display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.snapshot-row { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; margin-bottom: 11px; }
.snapshot-row .snapshot { margin-bottom: 0; }
.layer-chip.is-low .cov i { background: var(--sop-amber); }
.layer-title .q { margin-top: 3px; font-size: 10.5px; color: var(--sop-muted); }
.r-sec-head .cov-tag { margin-left: auto; flex: none; margin-top: 2px; }
.r-sec-head .idx { padding-top: 3px; }
.report-end { margin-top: 34px; padding-top: 14px; border-top: 1px dashed var(--sop-line); font-family: var(--sop-mono); font-size: 9.5px; letter-spacing: 0.04em; color: var(--sop-muted); text-align: center; }
.next-note { margin: 12px 0 0; font-size: 11.5px; line-height: 1.8; color: var(--sop-muted); }

/* 右栏：导航 / 来源 Tab 与固定高度面板 */
.rail-panel { flex: none; height: 184px; overflow-y: auto; border-bottom: 1px solid var(--sop-line); .subtle-scrollbar(); }
.rail-panel.is-off { display: none; }
/* 自我洞察详情：导航页承载目录 + 本版综合了什么，洞察助手页承载对话与输入 */
.rail-panel--self { flex: 1; height: auto; min-height: 0; overflow-y: auto; border-bottom: 0; padding-bottom: 12px; }
.rail-panel--ask { flex: 1; height: auto; min-height: 0; overflow: hidden; border-bottom: 0; display: flex; flex-direction: column; }
.rail-panel--ask.is-off { display: none; }
.rail-panel--ask .chat { min-height: 0; }
.toc2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 8px; padding: 8px 14px; }
.toc2 a { display: block; font-size: 10.5px; color: var(--sop-ink-2); padding: 3px 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; text-decoration: none; }
.toc2 a:hover { color: var(--sop-moss); }
.rail-panel .src-box { margin: 10px 14px; }
.src-row.divider { border-top: 1px solid var(--sop-line); margin-top: 5px; padding-top: 5px; }

/* 弹窗：删除确认 / 版本选择 */
.modal.narrow { width: 440px; }
.modal.change-modal { width: 560px; }
.delete-note { margin: 0; font-size: 12px; line-height: 1.8; color: var(--sop-muted); }
.delete-note .warn { color: var(--sop-red); }
.pick-list { margin-top: 4px; border: 1px solid var(--sop-line); border-radius: 10px; overflow: hidden; max-height: 300px; overflow-y: auto; .subtle-scrollbar(); }
.pick-row { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border-bottom: 1px solid var(--sop-line); cursor: pointer; transition: background 0.15s; }
.pick-row:last-child { border-bottom: 0; }
.pick-row:hover { background: var(--sop-surface-soft); }
.pick-row.is-off { opacity: 0.55; }
.pick-box { width: 15px; height: 15px; flex: none; border: 1px solid var(--sop-line-2); border-radius: 4px; display: grid; place-items: center; background: var(--sop-card); color: #fff; }
.pick-box.is-on { background: var(--sop-moss); border-color: var(--sop-moss); }
.pick-main { flex: 1; min-width: 0; }
.pick-main b { font-size: 12px; font-weight: 600; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.pick-main span { display: block; margin-top: 2px; font-size: 10.5px; color: var(--sop-muted); line-height: 1.6; }
.pick-meta { flex: none; font-family: var(--sop-mono); font-size: 9.5px; color: var(--sop-muted); text-align: right; line-height: 1.7; }
.modal-note { margin-top: 12px; padding: 8px 10px; border-radius: 8px; background: var(--sop-surface-soft); font-size: 10.5px; line-height: 1.7; color: var(--sop-muted); display: flex; gap: 6px; }
.modal-note :deep(svg) { flex: none; margin-top: 2px; }

/* 我的改变：生成中 */
.chg-gen { flex: 1; overflow-y: auto; padding: 36px 24px 60px; .subtle-scrollbar(); }
.chg-gen-inner { max-width: 640px; margin: 0 auto; }
.chg-gen h2 { margin: 8px 0 0; font-family: var(--sop-serif); font-size: 21px; font-weight: 600; }
.chg-gen .sub { margin: 6px 0 0; font-size: 11.5px; line-height: 1.75; color: var(--sop-muted); }
.chg-gen .bar { height: 5px; border-radius: 3px; background: var(--sop-surface-soft); overflow: hidden; margin: 18px 0 12px; }
.chg-gen .bar i { display: block; height: 100%; border-radius: 3px; background: linear-gradient(90deg, var(--sop-moss-bright), var(--sop-moss)); transition: width 0.3s ease; }
.chg-steps { border: 1px solid var(--sop-line); border-radius: 10px; overflow: hidden; background: var(--sop-card); }
.chg-step { display: flex; align-items: center; gap: 9px; padding: 10px 12px; border-bottom: 1px solid var(--sop-line); font-size: 11.5px; color: var(--sop-muted); }
.chg-step:last-child { border-bottom: 0; }
.chg-step .n { font-family: var(--sop-mono); font-size: 9px; color: var(--sop-line-2); }
.chg-step b { font-weight: 500; }
.chg-step .st { margin-left: auto; font-family: var(--sop-mono); font-size: 9.5px; }
.chg-step.is-run { background: var(--sop-moss-tint); color: var(--sop-moss); }
.chg-step.is-run b { color: var(--sop-moss); }
.chg-step.is-done b { color: var(--sop-ink-2); }
.chg-step.is-done .st { color: var(--sop-moss); }
.chg-foot { margin-top: 14px; display: flex; align-items: center; gap: 7px; font-size: 10.5px; color: var(--sop-muted); }

/* 我的改变：成长叙述版式 */
.growth-hint { margin: 0 0 8px; font-size: 11px; color: var(--sop-muted); letter-spacing: 0.02em; }
.growth-quote { margin: 0; padding: 14px 16px; border: 1px solid color-mix(in srgb, var(--sop-moss) 18%, transparent); border-radius: 10px; background: linear-gradient(180deg, var(--sop-moss-tint), var(--sop-card)); font-family: var(--sop-serif); font-size: 17px; line-height: 1.95; font-weight: 500; color: var(--sop-ink); }
.growth-quote :deep(strong), .growth-quote :deep(b) { color: var(--sop-moss); font-weight: 600; }
.growth-chips { display: flex; flex-wrap: wrap; gap: 7px; margin-top: 10px; }
.growth-chip { display: inline-flex; align-items: center; gap: 5px; height: 24px; padding: 0 9px; border: 1px solid var(--sop-line); border-radius: 999px; background: var(--sop-card); font-size: 10.5px; color: var(--sop-muted); }
.growth-chip i { width: 6px; height: 6px; border-radius: 50%; background: var(--sop-line-2); }
.growth-chip.is-done { color: var(--sop-moss); border-color: color-mix(in srgb, var(--sop-moss) 28%, transparent); background: var(--sop-moss-tint); }
.growth-chip.is-done i { background: var(--sop-moss-bright); }
.growth-chip.is-loose { color: var(--sop-amber); border-color: color-mix(in srgb, var(--sop-amber) 30%, transparent); background: var(--sop-amber-bg); }
.growth-chip.is-loose i { background: var(--sop-amber); }
.growth-timeline { display: grid; grid-template-columns: repeat(auto-fit, minmax(128px, 1fr)); gap: 12px; margin-top: 16px; padding-top: 14px; border-top: 1px solid var(--sop-line); }
.tl-item { position: relative; padding-top: 11px; }
.tl-item::before { content: ''; position: absolute; left: 0; top: 0; width: 7px; height: 7px; border-radius: 50%; background: var(--sop-line-2); }
.tl-item.is-last::before { background: var(--sop-moss-bright); box-shadow: 0 0 0 3px var(--sop-moss-tint); }
.tl-item b { display: block; font-size: 12px; font-weight: 600; }
.tl-ver { display: block; margin-top: 2px; font-family: var(--sop-mono); font-size: 9px; color: var(--sop-muted); }
.tl-item p { margin: 4px 0 0; font-size: 10.5px; line-height: 1.65; color: var(--sop-muted); }
.growth-theme { border-top: 1px solid var(--sop-line); padding: 18px 0 2px; margin-top: 4px; }
.growth-theme:first-of-type { border-top: 0; padding-top: 4px; }
.gt-head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.gt-idx { font-family: var(--sop-mono); font-size: 9px; letter-spacing: 0.1em; color: var(--sop-muted); border: 1px solid var(--sop-line); border-radius: 999px; padding: 3px 7px; background: var(--sop-card); }
.gt-head h3 { margin: 0; font-family: var(--sop-serif); font-size: 17px; font-weight: 600; line-height: 1.5; }
.gt-open { margin: 9px 0 0; font-size: 13px; line-height: 1.95; color: var(--sop-ink); }
.gt-para { display: grid; grid-template-columns: 50px 1fr; gap: 10px; margin-top: 10px; }
.gt-para b { font-family: var(--sop-mono); font-size: 9.5px; letter-spacing: 0.08em; color: var(--sop-moss); padding-top: 5px; }
.gt-para p { margin: 0; font-size: 12.5px; line-height: 2; color: var(--sop-ink-2); }
.gt-ref { margin-top: 11px; padding-top: 8px; border-top: 1px dashed var(--sop-line); font-size: 10px; line-height: 1.7; color: var(--sop-muted); }
.gt-ref b { font-weight: 500; color: var(--sop-ink-2); }
.loose-list { display: grid; gap: 9px; margin-top: 10px; }
.loose-item { border: 1px solid var(--sop-line); border-left: 3px solid var(--sop-amber); border-radius: 0 10px 10px 0; padding: 12px 14px; background: var(--sop-card); }
.li-head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.li-head b { font-size: 12.5px; font-weight: 600; }
.li-head .ins-tag { margin-left: auto; }
.loose-item p { margin: 6px 0 0; font-size: 12px; line-height: 1.9; color: var(--sop-ink-2); }
.growth-stable { display: grid; margin-top: 10px; }
.gs-item { display: grid; grid-template-columns: 26px 1fr; gap: 10px; padding: 11px 0; border-bottom: 1px solid var(--sop-line); }
.gs-item:last-child { border-bottom: 0; }
.gs-item .n { font-family: var(--sop-mono); font-size: 10px; color: var(--sop-moss); padding-top: 3px; }
.gs-item b { display: block; font-size: 12.5px; font-weight: 600; }
.gs-item p { margin: 4px 0 0; font-size: 12px; line-height: 1.9; color: var(--sop-ink-2); }
.appendix { margin-top: 18px; border: 1px solid var(--sop-line); border-radius: 10px; background: var(--sop-surface-soft); overflow: hidden; }
.appendix summary { cursor: pointer; padding: 10px 13px; font-size: 11.5px; font-weight: 600; color: var(--sop-ink-2); list-style: none; }
.appendix summary::-webkit-details-marker { display: none; }
.appendix summary::after { content: '展开'; float: right; font-family: var(--sop-mono); font-size: 9.5px; color: var(--sop-muted); }
.appendix[open] summary::after { content: '收起'; }
.appendix .matrix-wrap { margin: 0 12px 10px; background: var(--sop-card); }
.appendix-note { margin: 0 12px 12px; }
.matrix-wrap { overflow-x: auto; border: 1px solid var(--sop-line); border-radius: 10px; }
.matrix { width: 100%; border-collapse: collapse; font-size: 11px; min-width: 640px; }
.matrix th { background: var(--sop-surface-soft); text-align: left; font-size: 10px; color: var(--sop-muted); font-weight: 500; padding: 8px 9px; border-bottom: 1px solid var(--sop-line); white-space: nowrap; }
.matrix td { padding: 7px 9px; border-bottom: 1px solid var(--sop-line); vertical-align: middle; color: var(--sop-ink-2); }
.matrix tr:last-child td { border-bottom: 0; }
.matrix tr.m-layer td { background: var(--sop-moss-tint); font-weight: 600; font-size: 11px; color: var(--sop-ink); padding: 6px 9px; }
.m-layer-note { font-weight: 400; color: var(--sop-muted); margin-left: 8px; }
.matrix .dim { font-weight: 500; color: var(--sop-ink-2); }
.mcell { display: inline-flex; align-items: center; gap: 4px; font-size: 10px; color: var(--sop-muted); white-space: nowrap; }
.mcell i { width: 6px; height: 6px; border-radius: 50%; background: var(--sop-line-2); flex: none; }
.mcell.ok { color: var(--sop-moss); }
.mcell.ok i { background: var(--sop-moss-bright); }
.mcell.part { color: var(--sop-amber); }
.mcell.part i { background: var(--sop-amber); }
.mcell.blank { color: var(--sop-line-2); }
.matrix .chg { font-size: 10px; white-space: nowrap; color: var(--sop-muted); }
.matrix .chg.new { color: var(--sop-moss); font-weight: 500; }

@container insight (max-width: 1180px) {
  .vgrid { grid-template-columns: minmax(0, 1fr); }
}
@container insight (max-width: 900px) {
  .change-entry { flex-wrap: wrap; }
  .ce-side { width: 100%; justify-content: flex-start; }
  .gt-para { grid-template-columns: 1fr; gap: 2px; }
  .gt-para b { padding-top: 0; }
}
</style>
