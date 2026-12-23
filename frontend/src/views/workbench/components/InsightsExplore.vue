<template>
  <!-- 洞察 · 个性探索：方向 → 按方向生成推荐（可联网检索）；视觉对齐 docs/design/insight-explore-prototype.html -->
  <div class="explore">
    <!-- ================= 首页 ================= -->
    <template v-if="view === 'home'">
      <section class="brief">
        <div>
          <div class="eyebrow">
            <span class="pulse" />
            <span>INSIGHTS · PERSONAL EXPLORATION</span>
            <span class="eyebrow-date">{{ todayLabel }}</span>
          </div>
          <h1>在熟悉之外，给自己留 <em>{{ growthLikeCount }}</em> 个新方向</h1>
          <p class="brief-sub">
            个性探索读取<b>主题洞察、自我洞悉与 Myra 画像</b>的摘要，推荐你可能感兴趣的领域，也推荐能补齐短板的方向。
            推荐可联网检索，也可由你自定义方向；<b>所有分析仅你本人可见，不回写画像</b>。
          </p>
          <div class="chips">
            <span class="chip"><i />方向 {{ store.directions.length }}</span>
            <span class="chip"><i />已生成结果 {{ totalResults }} 份</span>
            <span class="chip"><i />兴趣向 {{ intentCount('interest') }}</span>
            <span class="chip"><i />成长向 {{ intentCount('growth') }}</span>
            <span class="chip"><i />兼顾 {{ intentCount('both') }}</span>
            <span class="chip chip--ghost">仅你可见 · 不回写画像</span>
          </div>
        </div>
        <div class="stats">
          <button type="button" class="stat stat--all" :class="{ 'is-on': filter === 'all' }" @click="filter = 'all'">
            <span class="stat-k"><i />全部方向</span>
            <span class="stat-v">{{ store.directions.length }}<small>个</small></span>
          </button>
          <button type="button" class="stat" :class="{ 'is-on': filter === 'interest' }" @click="filter = 'interest'">
            <span class="stat-k s-int"><i />兴趣向</span>
            <span class="stat-v">{{ intentCount('interest') }}<small>个</small></span>
          </button>
          <button type="button" class="stat" :class="{ 'is-on': filter === 'growth' }" @click="filter = 'growth'">
            <span class="stat-k s-gro"><i />成长向</span>
            <span class="stat-v">{{ intentCount('growth') }}<small>个</small></span>
          </button>
          <button type="button" class="stat" :class="{ 'is-on': filter === 'both' }" @click="filter = 'both'">
            <span class="stat-k s-both"><i />兼顾</span>
            <span class="stat-v">{{ intentCount('both') }}<small>个</small></span>
          </button>
        </div>
      </section>

      <!-- 数据完整度 -->
      <div class="dstrip">
        <span class="dstrip-item" title="取各内置主题最新报告的覆盖说明、发现与结论摘要">
          <span class="dot" :class="dotClass('reports')" />
          <b>主题洞察</b>
          <span class="k">{{ c.reports_completed }}/{{ c.reports_total }} 份报告</span>
        </span>
        <span class="dstrip-item" title="取自我洞悉说明书摘要；未生成时自动跳过">
          <span class="dot" :class="c.self_ready ? 'ok' : 'warn'" />
          <b>自我洞悉</b>
          <span class="k">{{ c.self_ready ? '已生成 · ' + shortDate(c.self_updated_at) : '未生成' }}</span>
        </span>
        <span class="dstrip-item" title="取 Myra 画像可读维度摘要；未建立时自动跳过">
          <span class="dot" :class="c.profile_dims ? 'ok' : 'bad'" />
          <b>Myra 画像</b>
          <span class="k">{{ c.profile_dims ? c.profile_dims + ' 个维度' : '未建立' }}</span>
        </span>
        <span class="dstrip-note">只读取三类摘要，不读工作库原文 · 不回写画像</span>
      </div>

      <div v-if="!c.can_generate" class="banner banner--red">
        <t-icon name="error-circle" size="14px" />
        <span>还没有可用的分析数据：请先到「主题洞察」完成至少 1 份报告，或等待自我洞悉 / Myra 画像生成后再来探索。</span>
        <button type="button" class="btn btn-sm" @click="goTopics">去主题洞察</button>
      </div>
      <div v-else-if="c.reports_completed < c.reports_total || !c.self_ready" class="banner banner--blue">
        <t-icon name="info-circle" size="14px" />
        <span>
          当前数据不完整（主题洞察 {{ c.reports_completed }}/{{ c.reports_total }} 份 · 自我洞悉{{ c.self_ready ? '已生成' : '未生成' }} · 画像 {{ c.profile_dims }} 维）。
          仍可探索，但推荐依据会相应减少。
        </span>
      </div>

      <!-- 工具条 -->
      <div class="toolbar">
        <label class="search">
          <t-icon name="search" size="13px" />
          <input v-model="keyword" type="search" placeholder="搜索方向…" />
        </label>
        <button type="button" class="pill" :class="{ 'is-on': filter === 'all' }" @click="filter = 'all'">全部</button>
        <button type="button" class="pill" :class="{ 'is-on': filter === 'interest' }" @click="filter = 'interest'">兴趣向</button>
        <button type="button" class="pill" :class="{ 'is-on': filter === 'growth' }" @click="filter = 'growth'">成长向</button>
        <button type="button" class="pill" :class="{ 'is-on': filter === 'both' }" @click="filter = 'both'">兼顾</button>
        <span class="spacer" />
        <button
          type="button"
          class="switch"
          :class="{ 'is-on': web }"
          title="关闭后跳过联网搜索，仅用模型知识推荐"
          @click="toggleWeb"
        >
          <i />联网搜索
        </button>
        <button type="button" class="btn" :disabled="!c.can_generate" @click="openSuggest">
          <t-icon name="chart-analytics" size="13px" />AI 推荐方向
        </button>
        <button type="button" class="btn primary" :disabled="!c.can_generate" @click="openEditor(null)">
          <t-icon name="add" size="13px" />新建方向
        </button>
      </div>

      <!-- 方向卡片 -->
      <div v-if="store.overviewLoading && store.directions.length === 0" class="empty-box">正在加载探索方向…</div>
      <div v-else-if="store.directions.length === 0" class="empty-box">
        <b>还没有任何探索方向</b>
        方向都被删除了。可以恢复内置的 8 个方向，或直接新建一个自定义方向。
        <div class="empty-acts">
          <button type="button" class="btn primary" @click="restoreBuiltin">恢复内置方向</button>
          <button type="button" class="btn" @click="openEditor(null)">+ 新建方向</button>
        </div>
      </div>
      <div v-else-if="filteredDirections.length === 0" class="empty-box">
        <b>没有匹配的方向</b>换个关键词或切换意图筛选试试。
      </div>
      <div v-else class="dcards">
        <article v-for="d in filteredDirections" :key="d.id" class="dcard">
          <div class="dcard-top">
            <span class="tag" :class="intentClass(d.intent)">{{ intentLabel(d.intent) }}</span>
            <span class="src">{{ sourceLabel(d.source) }}</span>
            <div class="dcard-acts">
              <button type="button" class="mini" @click="openEditor(d)">编辑</button>
              <button type="button" class="mini" @click="askDeleteDirection(d)">删除</button>
            </div>
          </div>
          <h3>{{ d.name }}</h3>
          <p class="dcard-desc">{{ d.description || '（未填写探索说明）' }}</p>
          <div class="dcard-status">
            <template v-if="d.latest">
              <div class="dcard-meta">
                <i :class="d.latest.status === 'generating' ? 'run' : d.latest.web ? 'ok' : 'off'" />
                <template v-if="d.latest.status === 'generating'">探索中…</template>
                <template v-else-if="d.latest.status === 'failed'">生成失败 · {{ shortTime(d.latest.created_at) }}</template>
                <template v-else-if="d.latest.status === 'cancelled'">已取消 · {{ shortTime(d.latest.created_at) }}</template>
                <template v-else>
                  {{ shortTime(d.latest.created_at) }} 生成 · {{ d.latest.web ? '已联网' : '未联网' }} · {{ d.latest.count }} 条推荐
                </template>
              </div>
              <div v-if="d.latest.stale" class="dcard-stale">
                依据的数据已更新（{{ d.latest.stale_reason || '主题洞察 / 自我洞悉 / 画像有更新' }}），建议重新探索
              </div>
            </template>
            <div v-else class="dcard-meta"><i class="none" />尚未探索</div>
          </div>
          <div class="dcard-foot">
            <template v-if="d.latest && d.latest.status === 'generating'">
              <button type="button" class="btn btn-sm primary" @click="openGenerating(d)">查看进度</button>
            </template>
            <template v-else-if="d.latest && d.latest.status === 'ready'">
              <button type="button" class="btn btn-sm primary" @click="openLatest(d)">查看结果</button>
              <button type="button" class="btn btn-sm" :disabled="!c.can_generate" @click="startExplore(d)">重新生成</button>
            </template>
            <template v-else>
              <button type="button" class="btn btn-sm primary" :disabled="!c.can_generate" @click="startExplore(d)">
                {{ d.latest ? '重新探索' : '开始探索' }}
              </button>
            </template>
          </div>
        </article>
      </div>
    </template>

    <!-- ================= 生成中 ================= -->
    <div v-else-if="view === 'generating'" class="gen">
      <div class="eyebrow"><span class="pulse" /><span>EXPLORING · 个性探索</span></div>
      <h2>正在探索「{{ activeDirection?.name ?? '' }}」…</h2>
      <p class="gen-sub">{{ result?.web ? '联网搜索已开启' : '联网搜索已关闭' }} · 生成后可离开页面，稍后回来查看结果。</p>
      <div class="genbar"><i :style="{ width: genProgress + '%' }" /></div>
      <div class="gsteps">
        <div class="gstep" :class="stepClass(1)">
          <span class="n">01</span><b>提炼中性检索词</b><span class="st">{{ stepText(1) }}</span>
        </div>
        <div class="gstep" :class="stepClass(2)">
          <span class="n">02</span><b>联网搜索</b><span class="st">{{ stepText(2) }}</span>
        </div>
        <div class="gstep" :class="stepClass(3)">
          <span class="n">03</span><b>生成推荐</b><span class="st">{{ stepText(3) }}</span>
        </div>
      </div>
      <div v-if="result && result.queries.length > 0" class="gqueries">
        <div class="k">SENT TO SEARCH · 仅以下中性词会发送给搜索服务商</div>
        <div class="qchips">
          <span v-for="q in result.queries" :key="q" class="qchip">{{ q }}</span>
        </div>
      </div>
      <div class="gen-foot">
        <button type="button" class="btn" @click="cancelExplore">取消探索</button>
        <span class="hint">画像与报告原文只发送给租户自己的模型，不会发往搜索服务商。</span>
      </div>
    </div>

    <!-- ================= 结果页 ================= -->
    <div v-else-if="view === 'result' && result && activeDirection" class="result">
      <button type="button" class="back" @click="goHome">
        <t-icon name="chevron-left" size="14px" />全部方向
      </button>

      <div class="res-head">
        <div>
          <div class="res-tags">
            <span class="tag" :class="intentClass(activeDirection.intent)">{{ intentLabel(activeDirection.intent) }}</span>
            <span class="tag">{{ sourceLabel(activeDirection.source) }}</span>
            <span class="tag" :class="result.web ? 'is-moss' : 'is-amber'">{{ result.web ? '已联网' : '未联网' }}</span>
          </div>
          <h2>{{ activeDirection.name }}</h2>
          <p v-if="activeDirection.description" class="res-desc">{{ activeDirection.description }}</p>
          <div class="res-meta">
            <span class="chip"><i />生成于 {{ formatTime(result.created_at) }}</span>
            <span v-if="result.count > 0" class="chip"><i />{{ result.count }} 条推荐</span>
            <span class="chip"><i />依据：主题洞察 {{ c.reports_completed }}/{{ c.reports_total }} · 自我洞悉 {{ c.self_ready ? '已生成' : '未生成' }} · 画像 {{ c.profile_dims }} 维</span>
          </div>
        </div>
        <div class="res-acts">
          <button type="button" class="btn primary" :disabled="!c.can_generate || result.status === 'generating'" @click="regenerate">
            <t-icon name="refresh" size="13px" />重新生成
          </button>
          <button type="button" class="btn" @click="toggleHistory">
            历史结果（{{ histItems.length || activeDirection.results_count }}）
          </button>
          <button type="button" class="btn" @click="askDeleteResult(result.id)">删除本份</button>
        </div>
      </div>

      <!-- 历史结果 -->
      <div v-if="histOpen" class="hist">
        <div class="hist-head">
          <b>历史结果</b>
          <span>共 {{ histItems.length }} 份 · 默认展示最新</span>
          <span class="meta">每次生成都会保留，可回看或删除</span>
        </div>
        <div v-if="store.historyLoading" class="hist-empty">加载中…</div>
        <div v-else-if="histItems.length === 0" class="hist-empty">暂无历史结果</div>
        <template v-else>
          <div v-for="h in histItems" :key="h.id" class="hist-row">
            <span class="t">{{ formatTime(h.created_at) }}</span>
            <span class="tag" :class="h.web ? 'is-moss' : 'is-amber'">{{ h.web ? '已联网' : '未联网' }}</span>
            <span>{{ h.status === 'ready' ? h.count + ' 条推荐' : statusText(h.status) }}</span>
            <span v-if="h.stale" class="tag is-amber">已过期</span>
            <span v-if="h.id === result.id" class="tag is-moss">当前</span>
            <span class="sp" />
            <button v-if="h.id !== result.id && h.status === 'ready'" type="button" class="btn btn-sm" @click="switchResult(h.id)">查看</button>
            <button type="button" class="btn btn-sm" @click="askDeleteResult(h.id)">删除</button>
          </div>
        </template>
      </div>

      <div v-if="result.stale" class="banner banner--amber">
        <t-icon name="info-circle" size="14px" />
        <span>依据的数据已更新（{{ result.stale_reason || '主题洞察 / 自我洞悉 / 画像有更新' }}）。这份结果基于旧数据，建议重新探索。</span>
        <button type="button" class="btn btn-sm" @click="regenerate">重新探索</button>
      </div>
      <div v-if="result.status === 'generating'" class="banner banner--blue">
        <t-icon name="time" size="14px" />
        <span>正在生成中（{{ genProgress }}%），可离开页面，稍后回来查看。</span>
        <button type="button" class="btn btn-sm" @click="view = 'generating'">查看进度</button>
      </div>
      <div v-if="result.status === 'failed'" class="banner banner--red">
        <t-icon name="error-circle" size="14px" />
        <span>{{ result.error || '生成失败，请稍后重试' }}</span>
        <button type="button" class="btn btn-sm" @click="regenerate">重试</button>
      </div>
      <div v-if="result.status === 'cancelled'" class="banner banner--amber">
        <t-icon name="info-circle" size="14px" />
        <span>{{ result.error || '已取消本次探索' }}</span>
        <button type="button" class="btn btn-sm" @click="regenerate">重新探索</button>
      </div>
      <div v-if="result.status === 'ready' && !result.web" class="banner banner--blue">
        <t-icon name="info-circle" size="14px" />
        <span>本次未联网：搜索服务未配置或调用失败，以下推荐基于模型知识，来源可能过时。</span>
      </div>

      <template v-if="result.status === 'ready' && content">
        <section class="sec">
          <div class="sec-head"><b>方向解读</b><span>READING</span></div>
          <div class="reading">
            <p>{{ content.interpretation }}</p>
            <div v-if="content.refs.length" class="refs">
              <span v-for="(ref, i) in content.refs" :key="i" class="ref">{{ ref.label }}</span>
            </div>
          </div>
        </section>

        <section v-for="(group, gi) in content.groups" :key="gi" class="sec">
          <div class="sec-head">
            <b>{{ groupTitle(group, content.groups.length) }}</b>
            <span>{{ group.items.length }} 条 · 可勾选加入 To-do</span>
          </div>
          <div
            v-for="(item, ii) in group.items"
            :key="ii"
            class="ritem"
            :class="{ 'is-picked': isPicked(group.key, ii) }"
          >
            <div class="ritem-no">{{ pad(ii + 1) }}</div>
            <div class="ritem-main">
              <div class="ritem-head">
                <b>{{ item.name }}</b>
                <span class="cat">{{ item.cat }}</span>
                <span v-if="group.key === 'growth' && item.level" class="lvl" :class="levelClass(item.level)">
                  门槛 {{ item.level }}
                </span>
                <span v-if="isAdded(group.key, ii)" class="pick is-added">✓ 已加入 To-do</span>
                <button
                  v-else
                  type="button"
                  class="pick"
                  :class="{ 'is-on': isPicked(group.key, ii) }"
                  :aria-pressed="isPicked(group.key, ii)"
                  @click="togglePick(group.key, ii)"
                >
                  <i>{{ isPicked(group.key, ii) ? '✓' : '' }}</i>{{ isPicked(group.key, ii) ? '已选' : '加入 To-do' }}
                </button>
              </div>
              <p class="why">{{ item.why }}</p>
              <div v-if="group.key === 'growth' && item.gap" class="fit">
                <span class="fit-k">对应短板</span>
                <span><span class="ref">{{ item.gap }}</span></span>
              </div>
              <div v-else-if="item.link" class="fit">
                <span class="fit-k">与你的关联</span>
                <span>{{ item.link }}</span>
              </div>
              <div v-if="group.key === 'growth' && item.step" class="step">
                <b>最小起步动作</b>{{ item.step }}
              </div>
              <div class="src-line">
                <template v-if="item.source">
                  来源：<a :href="item.source.url" target="_blank" rel="noopener noreferrer">{{ item.source.title }}</a>
                  · {{ item.source.domain || domainOf(item.source.url) }} · 检索于 {{ item.source.date }}
                </template>
                <template v-else>来源：本次未联网，未附来源</template>
              </div>
            </div>
          </div>
        </section>

        <section v-if="content.tips.length" class="sec">
          <div class="sec-head"><b>入门建议</b><span>{{ content.tips.length }} 条</span></div>
          <ul class="tips">
            <li v-for="(tip, i) in content.tips" :key="i"><span class="n">{{ pad(i + 1) }}</span><span>{{ tip }}</span></li>
          </ul>
        </section>

        <section v-if="content.resistance.length" class="sec">
          <div class="sec-head"><b>可能的阻力</b><span>{{ content.resistance.length }} 条</span></div>
          <div class="warn-list">
            <div v-for="(r, i) in content.resistance" :key="i" class="warn-item">{{ r }}</div>
          </div>
        </section>

        <section v-if="content.warnings.length" class="sec">
          <div class="sec-head"><b>提醒</b><span>{{ content.warnings.length }} 条</span></div>
          <div class="warn-list">
            <div v-for="(w, i) in content.warnings" :key="i" class="warn-item">{{ w }}</div>
          </div>
        </section>

        <section class="sec">
          <div class="sec-head"><b>检索词审计</b><span>{{ content.queries.length }} 条</span></div>
          <div v-if="content.queries.length" class="qchips">
            <span v-for="q in content.queries" :key="q" class="qchip">{{ q }}</span>
          </div>
          <div class="qnote">
            <template v-if="content.queries.length">
              以上是本次发送给搜索服务商的全部内容：由模型提炼的中性检索词，已做敏感词过滤，不含画像原文、报告原文或姓名 / 组织 / 项目名。
            </template>
            <template v-else>本次未联网，未向任何搜索服务商发送内容。</template>
          </div>
        </section>

        <div class="res-foot">
          生成时间：{{ formatTime(result.created_at) }} · {{ result.web ? '已联网（租户默认搜索服务）' : '未联网（模型知识）' }}<br />
          数据快照：主题洞察 {{ result.snapshot?.reports_completed ?? c.reports_completed }}/{{ result.snapshot?.reports_total ?? c.reports_total }} 份最新报告 ·
          自我洞悉 {{ result.snapshot?.self_ready ? '已生成' : '未生成' }} · Myra 画像 {{ result.snapshot?.profile_dims ?? c.profile_dims }} 维<br />
          本结果由模型生成，仅供自我探索参考，不构成心理或医疗建议；个性探索不回写画像。
        </div>
      </template>

      <!-- 底部 To-do 操作条 -->
      <div v-if="pickedCount > 0 && result.status === 'ready'" class="todobar">
        <span>已选 <b>{{ pickedCount }}</b> 项，可加入 To-do 作为待办事项</span>
        <span class="sp" />
        <button type="button" class="btn btn-sm" @click="clearPick">取消选择</button>
        <button type="button" class="btn btn-sm primary" @click="openTodoModal">加入 To-do（{{ pickedCount }}）</button>
      </div>
    </div>

    <!-- 弹窗统一挂到 body：洞察页外层 .ins-canvas 有 container-type，
         会让 fixed 以它为包含块，导致遮罩只盖住内容区、弹窗被裁切与滚动条异常 -->
    <Teleport to="body">
    <!-- ================= AI 推荐方向弹窗 ================= -->
    <div v-if="suggestOpen" class="mask" @click.self="suggestOpen = false">
      <div class="modal">
        <div class="modal-head">
          <div>
            <h3>AI 推荐方向</h3>
            <p>根据主题洞察、自我洞悉与 Myra 画像的摘要推荐；候选不会自动创建，需逐个「采纳」。</p>
          </div>
          <button type="button" class="ins-icon-btn" @click="suggestOpen = false"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="scope-seg">
          <button type="button" :class="{ 'is-on': suggestScope === 'both' }" @click="setSuggestScope('both')">兼顾（3 兴趣 + 2 成长）</button>
          <button type="button" :class="{ 'is-on': suggestScope === 'interest' }" @click="setSuggestScope('interest')">仅兴趣</button>
          <button type="button" :class="{ 'is-on': suggestScope === 'growth' }" @click="setSuggestScope('growth')">仅成长</button>
        </div>
        <div v-if="suggestLoading" class="sug-loading">正在读取三类摘要，提炼候选方向…</div>
        <div v-else-if="suggestError" class="sug-loading">{{ suggestError }}</div>
        <div v-else>
          <div v-for="(cand, i) in suggestCandidates" :key="cand.name + i" class="cand">
            <div class="cand-head">
              <span class="tag" :class="intentClass(cand.intent)">{{ intentLabel(cand.intent) }}</span>
              <b>{{ cand.name }}</b>
              <button
                v-if="directionExists(cand.name)"
                type="button"
                class="btn btn-sm"
                disabled
              >已存在</button>
              <button v-else type="button" class="btn btn-sm primary" :disabled="adopting" @click="adoptCandidate(cand)">采纳</button>
            </div>
            <p>{{ cand.reason }}</p>
            <div v-if="cand.refs.length" class="refs">
              <span v-for="(r, ri) in cand.refs" :key="ri" class="ref">{{ r }}</span>
            </div>
          </div>
        </div>
        <div class="sug-note">成长向候选只使用正向表述，依据会显示在结果页的「方向解读」与每条推荐的「对应短板」中。</div>
        <div class="modal-foot">
          <button type="button" class="btn" @click="suggestOpen = false">关闭</button>
          <button
            type="button"
            class="btn primary"
            :disabled="suggestLoading || adopting || pendingCandidateCount === 0"
            @click="adoptAll"
          >全部采纳（{{ pendingCandidateCount }}）</button>
        </div>
      </div>
    </div>

    <!-- ================= 新建 / 编辑方向弹窗 ================= -->
    <div v-if="editorOpen" class="mask" @click.self="editorOpen = false">
      <div class="modal" style="width: min(580px, 100%)">
        <div class="modal-head">
          <div>
            <h3>{{ editorId ? '编辑方向' : '新建方向' }}</h3>
            <p>{{ editorId ? '内置方向也可以修改说明与意图；名称改动只影响你自己的列表。' : '方向名用正向表述，例如「规律运动」而不是「克服懒散」。' }}</p>
          </div>
          <button type="button" class="ins-icon-btn" @click="editorOpen = false"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="field">
          <label><span>方向名称（必填）</span><span class="cnt">{{ editorName.length }}/{{ NAME_MAX }}</span></label>
          <input v-model="editorName" type="text" :maxlength="NAME_MAX" placeholder="例如：摄影、规律运动、城市漫步" />
        </div>
        <div class="field">
          <label><span>探索说明（选填）</span><span class="cnt">{{ editorDesc.length }}/{{ DESC_MAX }}</span></label>
          <textarea v-model="editorDesc" :maxlength="DESC_MAX" placeholder="想怎么探索？例如：偏 60 年代爵士；或：从每周一次开始，不设目标。" />
        </div>
        <div class="field">
          <label><span>探索意图</span></label>
          <div class="intents">
            <button
              v-for="opt in INTENT_OPTIONS"
              :key="opt.value"
              type="button"
              class="intent-opt"
              :class="{ 'is-on': editorIntent === opt.value }"
              @click="editorIntent = opt.value"
            >
              <b><span class="tag" :class="intentClass(opt.value)">{{ opt.label }}</span></b>
              <span>{{ opt.desc }}</span>
            </button>
          </div>
        </div>
        <div class="modal-foot">
          <button type="button" class="btn" @click="editorOpen = false">取消</button>
          <button type="button" class="btn primary" :disabled="savingEditor" @click="saveEditor">
            {{ editorId ? '保存修改' : '创建方向' }}
          </button>
        </div>
      </div>
    </div>

    <!-- ================= 加入 To-do 弹窗 ================= -->
    <div v-if="todoOpen" class="mask" @click.self="todoOpen = false">
      <div class="modal" style="width: min(620px, 100%)">
        <div class="modal-head">
          <div>
            <h3>加入 To-do（{{ todoDraft.length }} 项）</h3>
            <p>
              将写入工作台「事项」库（To-do），状态为「进行中」，来源文档标注「个性探索 · 方向名」；确认前可修改标题、截止日期与优先级。
            </p>
          </div>
          <button type="button" class="ins-icon-btn" @click="todoOpen = false"><t-icon name="close" size="15px" /></button>
        </div>
        <div class="todo-rows">
          <div v-for="(row, i) in todoDraft" :key="row.key" class="todo-row">
            <input v-model="row.title" type="text" maxlength="80" />
            <div class="todo-note">{{ row.note }}</div>
            <div class="todo-fields">
              <label>截止 <input v-model="row.due" type="date" /></label>
              <label>
                优先级
                <select v-model="row.priority">
                  <option value="P0">P0 紧急</option>
                  <option value="P1">P1 重要</option>
                  <option value="P2">P2 常规</option>
                </select>
              </label>
            </div>
          </div>
        </div>
        <div class="modal-foot">
          <button type="button" class="btn" @click="todoOpen = false">取消</button>
          <button type="button" class="btn primary" :disabled="addingTodo" @click="confirmTodo">
            {{ addingTodo ? '写入中…' : `确认加入 To-do（${todoDraft.length}）` }}
          </button>
        </div>
      </div>
    </div>

    <!-- ================= 确认弹窗 ================= -->
    <div v-if="confirmOpen" class="mask" @click.self="confirmOpen = false">
      <div class="modal" style="width: min(400px, 100%)">
        <h3>{{ confirmTitle }}</h3>
        <p class="confirm-text">{{ confirmText }}</p>
        <div class="modal-foot">
          <button type="button" class="btn" @click="confirmOpen = false">取消</button>
          <button type="button" class="btn primary" @click="confirmOk">确定</button>
        </div>
      </div>
    </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
/**
 * 个性探索页签。
 *
 * 与原型一致：方向卡片（内置 / AI 建议 / 自定义）→ 生成结果（兴趣向 / 成长向 / 兼顾）→ 历史结果；
 * 推荐条目可勾选加入 To-do：不在本页直接写事项库，而是组装 ItemCandidate 走工作台既有的
 * `setPendingCollect` → 跳到事项条目，由事项页按真实列配置落库（与会议事项、识别事项同一条链路）。
 */
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { useInsightExploreStore } from '@/stores/insight-explore'
import { useWorkbenchStore } from '@/stores/workbench'
import type { ItemCandidate } from '@/workbench/ai/item-candidates'
import type {
  ExploreCandidate,
  ExploreContent,
  ExploreDirection,
  ExploreGroup,
  ExploreIntent,
} from '@/api/insight'

const emit = defineEmits<{ (e: 'switch-mode', mode: 'topics' | 'self'): void }>()

const router = useRouter()
const store = useInsightExploreStore()
const workbenchStore = useWorkbenchStore()

const NAME_MAX = 20
const DESC_MAX = 200
const INTENT_OPTIONS: Array<{ value: ExploreIntent; label: string; desc: string }> = [
  { value: 'interest', label: '兴趣向', desc: '推荐你会喜欢的内容，引用画像偏好与优势' },
  { value: 'growth', label: '成长向', desc: '针对短板推荐，引用思维陷阱 / 自我洞悉的短板依据' },
  { value: 'both', label: '兼顾', desc: '同一方向内分「兴趣共鸣」与「成长挑战」两组' },
]

const view = ref<'home' | 'generating' | 'result'>('home')
const filter = ref<'all' | ExploreIntent>('all')
const keyword = ref('')
const web = ref(localStorage.getItem('insight-explore-web') !== 'off')
const activeDirectionId = ref('')
const activeResultId = ref('')
const histOpen = ref(false)

const c = computed(() => store.completeness)
const result = computed(() => store.result)
const activeDirection = computed(() =>
  store.directions.find((d) => d.id === activeDirectionId.value) ?? null,
)
const content = computed<ExploreContent | null>(() => result.value?.content ?? null)
/** 模板里不能用 `history`（会被解析成 window.history），统一走这个别名。 */
const histItems = computed(() => store.history)

const todayLabel = computed(() => {
  const now = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()} / ${p(now.getMonth() + 1)} / ${p(now.getDate())}`
})
const totalResults = computed(() => store.directions.reduce((sum, d) => sum + d.results_count, 0))
const growthLikeCount = computed(() => store.directions.filter((d) => d.intent !== 'interest').length)
function intentCount(intent: ExploreIntent) {
  return store.directions.filter((d) => d.intent === intent).length
}
const filteredDirections = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return store.directions.filter((d) => {
    if (filter.value !== 'all' && d.intent !== filter.value) return false
    if (!q) return true
    return d.name.toLowerCase().includes(q) || (d.description || '').toLowerCase().includes(q)
  })
})

function intentLabel(intent: string) {
  return intent === 'growth' ? '成长向' : intent === 'both' ? '兼顾' : '兴趣向'
}
function intentClass(intent: string) {
  return intent === 'growth' ? 'is-amber' : intent === 'both' ? 'is-blue' : 'is-moss'
}
function sourceLabel(source: string) {
  return source === 'builtin' ? '内置' : source === 'ai' ? 'AI 建议' : '自定义'
}
function dotClass(kind: 'reports') {
  void kind
  if (c.value.reports_completed === 0) return 'bad'
  return c.value.reports_completed >= c.value.reports_total ? 'ok' : 'warn'
}
function pad(n: number) {
  return String(n).padStart(2, '0')
}
function shortDate(iso: string | null) {
  if (!iso) return ''
  return iso.slice(5, 10)
}
function shortTime(iso: string | null) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso.slice(0, 10)
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}
function formatTime(iso: string | null) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}
function statusText(status: string) {
  if (status === 'generating') return '生成中'
  if (status === 'failed') return '生成失败'
  if (status === 'cancelled') return '已取消'
  return status
}
function domainOf(url: string) {
  try {
    return new URL(url).hostname.replace(/^www\./, '')
  } catch {
    return url
  }
}
function groupTitle(group: ExploreGroup, groupCount: number) {
  if (group.key === 'growth') return '成长挑战'
  if (groupCount > 1) return '兴趣共鸣'
  return '推荐条目'
}
function levelClass(level: string) {
  if (level === '高') return 'lvl--high'
  if (level === '中') return 'lvl--mid'
  return 'lvl--low'
}
function toast(msg: string, type: 'info' | 'success' | 'error' = 'info') {
  if (type === 'success') MessagePlugin.success(msg)
  else if (type === 'error') MessagePlugin.error(msg)
  else MessagePlugin.info(msg)
}
function goTopics() {
  emit('switch-mode', 'topics')
}

function toggleWeb() {
  web.value = !web.value
  localStorage.setItem('insight-explore-web', web.value ? 'on' : 'off')
  toast(web.value ? '已开启联网搜索' : '已关闭联网搜索：结果将基于模型知识，并标注「未联网」')
}

/* ================= 方向：新建 / 编辑 / 删除 / 恢复 ================= */
const editorOpen = ref(false)
const editorId = ref('')
const editorName = ref('')
const editorDesc = ref('')
const editorIntent = ref<ExploreIntent>('interest')
const savingEditor = ref(false)

function openEditor(d: ExploreDirection | null) {
  if (!d && !c.value.can_generate) {
    toast('暂无可用的分析数据，请先完成主题洞察')
    return
  }
  if (!d && store.directions.length >= 20) {
    toast('最多 20 个方向，请先删除不用的方向')
    return
  }
  editorId.value = d?.id ?? ''
  editorName.value = d?.name ?? ''
  editorDesc.value = d?.description ?? ''
  editorIntent.value = d?.intent ?? 'interest'
  editorOpen.value = true
}

async function saveEditor() {
  const name = editorName.value.trim()
  const desc = editorDesc.value.trim()
  if (!name) return toast('请填写方向名称', 'error')
  if (name.length > NAME_MAX) return toast(`方向名称不超过 ${NAME_MAX} 字`, 'error')
  if (desc.length > DESC_MAX) return toast(`探索说明不超过 ${DESC_MAX} 字`, 'error')
  savingEditor.value = true
  try {
    const payload = { name, description: desc, intent: editorIntent.value }
    if (editorId.value) {
      await store.editDirection(editorId.value, payload)
      toast('已更新方向', 'success')
    } else {
      await store.addDirection(payload)
      toast(`已新建方向「${name}」`, 'success')
    }
    editorOpen.value = false
  } catch (e) {
    toast(errorText(e, '保存失败，请稍后重试'), 'error')
  } finally {
    savingEditor.value = false
  }
}

async function restoreBuiltin() {
  try {
    await store.restoreBuiltin()
    toast('已恢复内置方向', 'success')
  } catch (e) {
    toast(errorText(e, '恢复失败'), 'error')
  }
}

/* ================= 确认弹窗 ================= */
const confirmOpen = ref(false)
const confirmTitle = ref('')
const confirmText = ref('')
let confirmAction: (() => void | Promise<void>) | null = null

function openConfirm(title: string, text: string, action: () => void | Promise<void>) {
  confirmTitle.value = title
  confirmText.value = text
  confirmAction = action
  confirmOpen.value = true
}
async function confirmOk() {
  const action = confirmAction
  confirmAction = null
  confirmOpen.value = false
  if (action) await action()
}

function askDeleteDirection(d: ExploreDirection) {
  openConfirm(
    '删除方向',
    `确定删除方向「${d.name}」吗？它的 ${d.results_count} 份历史结果也会一并删除，不可恢复。`,
    async () => {
      try {
        await store.removeDirection(d.id)
        if (activeDirectionId.value === d.id) goHome()
        toast('已删除方向', 'success')
      } catch (e) {
        toast(errorText(e, '删除失败'), 'error')
      }
    },
  )
}

function askDeleteResult(resultId: string) {
  const isCurrent = resultId === activeResultId.value
  openConfirm('删除结果', '确定删除这份探索结果吗？删除后不可恢复。', async () => {
    try {
      await store.removeResult(resultId)
      if (isCurrent) {
        const dir = activeDirection.value
        if (dir && dir.latest) {
          activeResultId.value = dir.latest.id
          await store.openResult(dir.latest.id)
        } else {
          goHome()
          toast('已删除结果，该方向回到「尚未探索」')
          return
        }
      } else if (activeDirectionId.value) {
        await store.loadHistory(activeDirectionId.value)
      }
      toast('已删除该份结果', 'success')
    } catch (e) {
      toast(errorText(e, '删除失败'), 'error')
    }
  })
}

/* ================= AI 推荐方向 ================= */
const suggestOpen = ref(false)
const suggestScope = ref<ExploreIntent>('both')
const suggestLoading = ref(false)
const suggestError = ref('')
const suggestCandidates = ref<ExploreCandidate[]>([])
const adopting = ref(false)

function openSuggest() {
  if (!c.value.can_generate) {
    toast('暂无可用的分析数据，请先完成主题洞察')
    return
  }
  suggestScope.value = 'both'
  suggestCandidates.value = []
  suggestError.value = ''
  suggestOpen.value = true
  void loadSuggest()
}

async function loadSuggest() {
  suggestLoading.value = true
  suggestError.value = ''
  try {
    suggestCandidates.value = await store.suggest(suggestScope.value)
  } catch (e) {
    suggestCandidates.value = []
    suggestError.value = errorText(e, 'AI 推荐方向生成失败，请稍后重试')
  } finally {
    suggestLoading.value = false
  }
}

function setSuggestScope(scope: ExploreIntent) {
  if (suggestScope.value === scope) return
  suggestScope.value = scope
  void loadSuggest()
}

function directionExists(name: string) {
  return store.directions.some((d) => d.name === name)
}
const pendingCandidateCount = computed(
  () => suggestCandidates.value.filter((cand) => !directionExists(cand.name)).length,
)

async function adoptCandidate(cand: ExploreCandidate) {
  if (store.directions.length >= 20) return toast('最多 20 个方向，请先删除不用的方向', 'error')
  if (directionExists(cand.name)) return toast('已存在同名方向')
  adopting.value = true
  try {
    await store.addDirection({
      name: cand.name,
      description: cand.description,
      intent: cand.intent,
    })
    toast(`已采纳「${cand.name}」`, 'success')
  } catch (e) {
    toast(errorText(e, '采纳失败，请稍后重试'), 'error')
  } finally {
    adopting.value = false
  }
}

async function adoptAll() {
  adopting.value = true
  let count = 0
  try {
    for (const cand of suggestCandidates.value) {
      if (directionExists(cand.name)) continue
      if (store.directions.length >= 20) break
      await store.addDirection({
        name: cand.name,
        description: cand.description,
        intent: cand.intent,
      })
      count += 1
    }
    suggestOpen.value = false
    toast(count ? `已采纳 ${count} 个方向` : '没有新的候选可采纳', count ? 'success' : 'info')
  } catch (e) {
    toast(errorText(e, '采纳失败，请稍后重试'), 'error')
  } finally {
    adopting.value = false
  }
}

/* ================= 生成与结果 ================= */
const genProgress = computed(() => {
  const r = result.value
  if (!r) return 5
  if (r.status === 'ready') return 100
  return Math.max(5, Math.min(99, r.progress || 5))
})
function stepClass(step: 1 | 2 | 3) {
  const r = result.value
  if (!r) return ''
  const stage = r.stage
  if (r.status !== 'generating') return 'is-done'
  const order: Record<string, number> = { queries: 1, search: 2, generate: 3, done: 4 }
  const cur = order[stage] ?? 1
  if (step < cur) return 'is-done'
  if (step === cur) return 'is-run'
  return ''
}
function stepText(step: 1 | 2 | 3) {
  const r = result.value
  if (!r) return '等待中'
  const done = r.status !== 'generating'
  if (done) {
    if (step === 1) return r.queries.length ? `已完成 · ${r.queries.length} 条` : '已完成 · 已关闭联网'
    if (step === 2) return r.web ? '已完成' : '已跳过（未联网）'
    return r.status === 'failed' ? '失败' : r.status === 'cancelled' ? '已取消' : '已完成'
  }
  const order: Record<string, number> = { queries: 1, search: 2, generate: 3 }
  const cur = order[r.stage] ?? 1
  if (step < cur) return step === 1 ? `已完成 · ${r.queries.length} 条` : '已完成'
  if (step === cur) return '进行中…'
  return '等待中'
}

function openLatest(d: ExploreDirection) {
  if (!d.latest) return
  activeDirectionId.value = d.id
  activeResultId.value = d.latest.id
  histOpen.value = false
  resetTodoState()
  view.value = 'result'
  void store.openResult(d.latest.id).then((r) => {
    if (r && r.status === 'generating') {
      view.value = 'generating'
      store.attachPolling(r.id, d.id, () => {
        view.value = 'result'
        activeResultId.value = r.id
      })
    }
  }).catch((e) => toast(errorText(e, '加载结果失败'), 'error'))
  void store.loadHistory(d.id)
}

async function openGenerating(d: ExploreDirection) {
  if (!d.latest) return
  activeDirectionId.value = d.id
  activeResultId.value = d.latest.id
  view.value = 'generating'
  try {
    const r = await store.openResult(d.latest.id)
    if (r.status === 'generating') {
      store.attachPolling(r.id, d.id, () => {
        view.value = 'result'
        activeResultId.value = r.id
      })
    } else {
      view.value = 'result'
    }
  } catch (e) {
    toast(errorText(e, '加载进度失败'), 'error')
    goHome()
  }
}

async function startExplore(d: ExploreDirection) {
  if (!c.value.can_generate) return toast('暂无可用的分析数据，请先完成主题洞察', 'error')
  activeDirectionId.value = d.id
  activeResultId.value = ''
  histOpen.value = false
  resetTodoState()
  view.value = 'generating'
  try {
    const created = await store.startExplore(d.id, web.value, () => {
      activeResultId.value = store.result?.id ?? ''
      view.value = 'result'
      if (activeDirectionId.value) void store.loadHistory(activeDirectionId.value)
    })
    activeResultId.value = created.id
    if (created.status !== 'generating') {
      view.value = 'result'
    }
  } catch (e) {
    view.value = 'home'
    toast(errorText(e, '启动探索失败，请稍后重试'), 'error')
  }
}

async function cancelExplore() {
  try {
    await store.cancelGenerating()
  } catch (e) {
    toast(errorText(e, '取消失败'), 'error')
  }
  goHome()
  toast('已取消本次探索')
}

async function regenerate() {
  const d = activeDirection.value
  if (d) await startExplore(d)
}

function goHome() {
  store.stopPolling()
  view.value = 'home'
  activeDirectionId.value = ''
  activeResultId.value = ''
  histOpen.value = false
  resetTodoState()
  void store.loadOverview()
}

function toggleHistory() {
  histOpen.value = !histOpen.value
  if (histOpen.value && activeDirectionId.value) void store.loadHistory(activeDirectionId.value)
}

async function switchResult(resultId: string) {
  activeResultId.value = resultId
  histOpen.value = false
  resetTodoState()
  try {
    const r = await store.openResult(resultId)
    if (r.status === 'generating') {
      view.value = 'generating'
      if (activeDirectionId.value) {
        store.attachPolling(r.id, activeDirectionId.value, () => {
          view.value = 'result'
        })
      }
    } else {
      view.value = 'result'
    }
  } catch (e) {
    toast(errorText(e, '加载结果失败'), 'error')
  }
}

/* ================= 推荐条目 → To-do ================= */
const todoSel = reactive(new Set<string>())
const todoAdded = reactive(new Set<string>())
const todoOpen = ref(false)
const addingTodo = ref(false)
const todoDraft = ref<Array<{ key: string; title: string; note: string; due: string; priority: string }>>([])

function itemKey(groupKey: string, idx: number) {
  return `${result.value?.id ?? ''}|${groupKey}|${idx}`
}
function isPicked(groupKey: string, idx: number) {
  return todoSel.has(itemKey(groupKey, idx))
}
function isAdded(groupKey: string, idx: number) {
  return todoAdded.has(itemKey(groupKey, idx))
}
const pickedCount = computed(() => {
  const r = result.value
  if (!r || !r.content) return 0
  let count = 0
  r.content.groups.forEach((g) => {
    g.items.forEach((_, i) => {
      const key = itemKey(g.key, i)
      if (todoSel.has(key) && !todoAdded.has(key)) count += 1
    })
  })
  return count
})

function resetTodoState() {
  todoSel.clear()
  todoAdded.clear()
  todoDraft.value = []
  todoOpen.value = false
}

function togglePick(groupKey: string, idx: number) {
  const key = itemKey(groupKey, idx)
  if (todoAdded.has(key)) return
  if (todoSel.has(key)) todoSel.delete(key)
  else todoSel.add(key)
}
function clearPick() {
  todoSel.clear()
}

function todayIso() {
  const d = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

function openTodoModal() {
  const r = result.value
  const dir = activeDirection.value
  if (!r || !r.content || !dir) return
  const draft: Array<{ key: string; title: string; note: string; due: string; priority: string }> = []
  r.content.groups.forEach((g) => {
    g.items.forEach((item, i) => {
      const key = itemKey(g.key, i)
      if (!todoSel.has(key) || todoAdded.has(key)) return
      const isGrowth = g.key === 'growth'
      const tail = isGrowth && item.step ? `最小起步动作：${item.step}` : item.link || item.why
      draft.push({
        key,
        title: item.name,
        note: `来自「个性探索 · ${dir.name}」 · ${tail}`,
        due: isGrowth ? todayIso() : '',
        priority: 'P1',
      })
    })
  })
  if (draft.length === 0) {
    toast('请先勾选要加入的推荐条目')
    return
  }
  todoDraft.value = draft
  todoOpen.value = true
}

async function confirmTodo() {
  if (addingTodo.value) return
  if (todoDraft.value.some((row) => !row.title.trim())) {
    toast('标题不能为空', 'error')
    return
  }
  addingTodo.value = true
  try {
    const dir = activeDirection.value
    const things = await workbenchStore.ensureThingsItem()
    // 复用工作台既有的「识别事项」写入链路：事项页按真实列配置落库（状态=进行中）。
    const candidates: ItemCandidate[] = todoDraft.value.map((row) => ({
      title: row.title.trim(),
      due: row.due || undefined,
      priority: row.priority,
      evidence: row.note,
    }))
    workbenchStore.setPendingCollect({
      itemId: things.id,
      candidates,
      origin: 'ai',
      sourceTitle: `个性探索 · ${dir?.name ?? ''}`,
    })
    todoDraft.value.forEach((row) => {
      todoAdded.add(row.key)
      todoSel.delete(row.key)
    })
    todoOpen.value = false
    const count = candidates.length
    await router.push({
      name: 'workbenchItem',
      params: { itemId: things.id },
      query: { focus: 'database' },
    })
    toast(`已加入 To-do ${count} 项`, 'success')
  } catch (e) {
    toast(errorText(e, '写入 To-do 失败，请稍后重试'), 'error')
  } finally {
    addingTodo.value = false
  }
}

/** 把服务端错误翻成一句可读提示（AppError 已带 message 时优先用它）。 */
function errorText(e: unknown, fallback: string) {
  const err = e as { response?: { data?: { message?: string } }; message?: string } | null
  return err?.response?.data?.message || err?.message || fallback
}

onMounted(() => {
  void store.loadOverview().catch(() => toast('探索方向加载失败', 'error'))
})

onBeforeUnmount(() => {
  // 轮询在 store 里：离开页签不中断，回来时按概览里的 generating 状态继续。
})
</script>

<style lang="less" scoped>
/* 视觉沿用洞察重设计令牌（--sop-* / --app-*），布局对照 docs/design/insight-explore-prototype.html */
.explore {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  padding-bottom: var(--app-space-4);
}

/* ---------- 简报 ---------- */
.brief {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 400px;
  gap: 28px;
  align-items: start;
  padding: 20px 22px 18px;
  border: 1px solid var(--sop-line);
  border-radius: 12px;
  background: var(--sop-card);
  box-shadow: var(--sop-shadow, 0 1px 0 rgba(22, 29, 24, 0.02));
  margin-bottom: 12px;
  flex: none;
}
.eyebrow {
  display: flex;
  align-items: center;
  gap: 9px;
  font-family: var(--sop-mono);
  font-size: 9.5px;
  letter-spacing: 0.16em;
  color: var(--sop-muted);
}
.pulse {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--sop-moss-bright, #17b86f);
}
.eyebrow-date {
  margin-left: auto;
  color: var(--sop-line-2);
}
.brief h1 {
  margin: 8px 0 0;
  font-family: var(--sop-serif);
  font-weight: 600;
  font-size: 24px;
  line-height: 1.35;
  letter-spacing: 0.02em;
  color: var(--sop-ink);
}
.brief h1 em {
  font-style: normal;
  color: var(--sop-moss);
}
.brief-sub {
  margin: 8px 0 0;
  font-size: 11.5px;
  line-height: 1.75;
  color: var(--sop-muted);
  max-width: 48em;
}
.brief-sub b {
  color: var(--sop-ink-2);
  font-weight: 500;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 12px;
}
.chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 22px;
  padding: 0 9px;
  border: 1px solid var(--sop-line);
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.7);
  font-size: 10.5px;
  color: var(--sop-ink-2);
  white-space: nowrap;
}
.chip i {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--sop-moss);
  opacity: 0.75;
}
.chip--ghost {
  color: var(--sop-muted);
  border-style: dashed;
  background: transparent;
}
.chip--ghost i {
  background: var(--sop-line-2);
}
.stats {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 1px;
  background: var(--sop-line);
  border: 1px solid var(--sop-line);
  border-radius: 10px;
  overflow: hidden;
}
.stat {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;
  padding: 11px 12px 10px;
  background: var(--sop-card);
  border: 0;
  text-align: left;
  cursor: pointer;
  transition: background 0.18s;
}
.stat:hover {
  background: var(--sop-surface-soft);
}
.stat.is-on {
  background: var(--sop-moss-tint);
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--sop-moss) 20%, transparent);
}
.stat-k {
  display: flex;
  align-items: center;
  gap: 6px;
  font-family: var(--sop-mono);
  font-size: 9px;
  letter-spacing: 0.1em;
  color: var(--sop-muted);
  white-space: nowrap;
}
.stat-k i {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--sop-line-2);
}
.stat-v {
  font-family: var(--sop-mono);
  font-size: 21px;
  font-weight: 500;
  line-height: 1;
  color: var(--sop-ink);
  font-variant-numeric: tabular-nums;
}
.stat-v small {
  font-family: var(--app-font-family, inherit);
  font-size: 9.5px;
  color: var(--sop-muted);
  margin-left: 3px;
  font-weight: 400;
}
.stat--all .stat-v {
  color: var(--sop-moss);
}
.s-int i {
  background: var(--sop-moss-bright, #17b86f);
}
.s-gro i {
  background: var(--sop-amber, #a56a1c);
}
.s-both i {
  background: var(--sop-blue, #2b5d8a);
}

/* ---------- 数据完整度 / 横幅 ---------- */
.dstrip {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
  padding: 10px 13px;
  border: 1px solid var(--sop-line);
  border-radius: 10px;
  background: var(--sop-card);
  margin-bottom: 12px;
  font-size: 11px;
  color: var(--sop-ink-2);
  flex: none;
}
.dstrip-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: default;
}
.dstrip-item b {
  font-weight: 500;
  color: var(--sop-ink);
}
.dstrip-item .k {
  font-family: var(--sop-mono);
  font-size: 9.5px;
  color: var(--sop-muted);
}
.dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--sop-line-2);
  flex: none;
}
.dot.ok {
  background: var(--sop-moss-bright, #17b86f);
}
.dot.warn {
  background: var(--sop-amber, #a56a1c);
}
.dot.bad {
  background: var(--sop-red, #b0452f);
}
.dstrip-note {
  margin-left: auto;
  font-size: 10px;
  color: var(--sop-muted);
}
.banner {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 9px 12px;
  border-radius: 9px;
  font-size: 11px;
  line-height: 1.7;
  margin-bottom: 12px;
  border: 1px solid;
  flex: none;
}
.banner--amber {
  background: var(--sop-amber-bg, #f7edda);
  border-color: color-mix(in srgb, var(--sop-amber, #a56a1c) 25%, transparent);
  color: #7a4d12;
}
.banner--blue {
  background: var(--sop-blue-bg, #eaf1f7);
  border-color: color-mix(in srgb, var(--sop-blue, #2b5d8a) 22%, transparent);
  color: #234c73;
}
.banner--red {
  background: var(--sop-red-bg, #f8e8e2);
  border-color: color-mix(in srgb, var(--sop-red, #b0452f) 22%, transparent);
  color: #8a3626;
}
.banner .btn {
  margin-left: auto;
  flex: none;
}

/* ---------- 工具条 ---------- */
.toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
  flex: none;
}
.search {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 230px;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--sop-line);
  border-radius: 8px;
  background: var(--sop-card);
  color: var(--sop-muted);
  &:focus-within {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 6%, transparent);
  }
  input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    font: inherit;
    font-size: 12px;
    color: var(--sop-ink);
  }
}
.pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 11px;
  border: 1px solid var(--sop-line);
  border-radius: 8px;
  background: var(--sop-card);
  font-size: 11.5px;
  color: var(--sop-ink-2);
  cursor: pointer;
  transition: 0.16s;
  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }
  &.is-on {
    border-color: color-mix(in srgb, var(--sop-moss) 35%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
    font-weight: 500;
  }
}
.spacer {
  flex: 1;
}
.switch {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 32px;
  padding: 0 4px;
  font-size: 11.5px;
  color: var(--sop-ink-2);
  cursor: pointer;
  user-select: none;
  border: 0;
  background: transparent;
  i {
    position: relative;
    width: 28px;
    height: 16px;
    border-radius: 999px;
    background: var(--sop-line-2);
    transition: 0.16s;
    flex: none;
    &::after {
      content: '';
      position: absolute;
      top: 2px;
      left: 2px;
      width: 12px;
      height: 12px;
      border-radius: 50%;
      background: #fff;
      transition: 0.16s;
      box-shadow: 0 1px 2px rgba(0, 0, 0, 0.18);
    }
  }
  &.is-on {
    color: var(--sop-moss);
    i {
      background: var(--sop-moss);
      &::after {
        left: 14px;
      }
    }
  }
}
.btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 32px;
  padding: 0 13px;
  border: 1px solid var(--sop-line);
  border-radius: 8px;
  background: var(--sop-card);
  font-size: 11.5px;
  font-weight: 500;
  color: var(--sop-ink-2);
  cursor: pointer;
  white-space: nowrap;
  transition: 0.16s;
  &:hover {
    border-color: var(--sop-line-2);
    color: var(--sop-ink);
  }
  &.primary {
    border-color: var(--sop-moss);
    background: var(--sop-moss);
    color: #fff;
    &:hover {
      background: var(--sop-moss-bright, #17b86f);
      border-color: var(--sop-moss-bright, #17b86f);
      color: #fff;
    }
  }
  &.btn-sm {
    height: 25px;
    padding: 0 8px;
    font-size: 10px;
    gap: 4px;
    border-radius: 6px;
  }
  &[disabled] {
    opacity: 0.42;
    pointer-events: none;
  }
}
.tag {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 16px;
  padding: 0 5px;
  border-radius: 3px;
  border: 1px solid var(--sop-line);
  font-size: 9.5px;
  line-height: 15px;
  color: var(--sop-ink-2);
  background: var(--sop-card);
  white-space: nowrap;
}
.tag.is-moss {
  background: var(--sop-moss-tint);
  border-color: color-mix(in srgb, var(--sop-moss) 22%, transparent);
  color: var(--sop-moss);
}
.tag.is-amber {
  background: var(--sop-amber-bg, #f7edda);
  border-color: color-mix(in srgb, var(--sop-amber, #a56a1c) 22%, transparent);
  color: var(--sop-amber, #a56a1c);
}
.tag.is-blue {
  background: var(--sop-blue-bg, #eaf1f7);
  border-color: color-mix(in srgb, var(--sop-blue, #2b5d8a) 20%, transparent);
  color: var(--sop-blue, #2b5d8a);
}

/* ---------- 方向卡片 ---------- */
.dcards {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}
.dcard {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 13px 14px 12px;
  border: 1px solid var(--sop-line);
  border-radius: 10px;
  background: var(--sop-card);
  transition: border-color 0.18s, box-shadow 0.18s, transform 0.18s;
  &:hover {
    border-color: var(--sop-line-2);
    box-shadow: 0 12px 28px -24px rgba(22, 29, 24, 0.6);
    transform: translateY(-1.5px);
  }
  h3 {
    margin: 2px 0 0;
    font-family: var(--sop-serif);
    font-size: 15px;
    font-weight: 600;
    letter-spacing: 0.02em;
    color: var(--sop-ink);
  }
}
.dcard-top {
  display: flex;
  align-items: center;
  gap: 6px;
}
.dcard-top .src {
  font-family: var(--sop-mono);
  font-size: 8.5px;
  letter-spacing: 0.08em;
  color: var(--sop-muted);
}
.dcard-acts {
  margin-left: auto;
  display: flex;
  gap: 1px;
}
.mini {
  padding: 2px 6px;
  border-radius: 5px;
  border: 0;
  background: transparent;
  font-size: 10px;
  color: var(--sop-muted);
  cursor: pointer;
  &:hover {
    background: var(--sop-surface-soft);
    color: var(--sop-ink);
  }
}
.dcard-desc {
  font-size: 10.5px;
  line-height: 1.75;
  color: var(--sop-muted);
  min-height: 37px;
  margin: 0;
}
.dcard-status {
  padding-top: 8px;
  border-top: 1px dashed var(--sop-line);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.dcard-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-family: var(--sop-mono);
  font-size: 9.5px;
  color: var(--sop-muted);
  letter-spacing: 0.02em;
  i {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--sop-line-2);
    flex: none;
    &.ok {
      background: var(--sop-moss-bright, #17b86f);
    }
    &.off {
      background: var(--sop-amber, #a56a1c);
    }
    &.run {
      background: var(--sop-moss);
      box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 16%, transparent);
    }
  }
}
.dcard-stale {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  font-size: 10px;
  color: var(--sop-amber, #a56a1c);
  line-height: 1.6;
  &::before {
    content: '';
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--sop-amber, #a56a1c);
    flex: none;
    margin-top: 5px;
  }
}
.dcard-foot {
  display: flex;
  gap: 6px;
  margin-top: 3px;
}
.empty-box {
  padding: 30px;
  border: 1px dashed var(--sop-line-2);
  border-radius: 10px;
  text-align: center;
  color: var(--sop-muted);
  font-size: 11.5px;
  line-height: 1.8;
  b {
    display: block;
    font-family: var(--sop-serif);
    font-size: 14px;
    color: var(--sop-ink-2);
    margin-bottom: 4px;
  }
}
.empty-acts {
  margin-top: 10px;
  display: flex;
  gap: 8px;
  justify-content: center;
}

/* ---------- 生成中 ---------- */
.gen {
  max-width: 700px;
  padding: 24px 4px 40px;
  h2 {
    margin: 8px 0 0;
    font-family: var(--sop-serif);
    font-size: 21px;
    font-weight: 600;
    color: var(--sop-ink);
  }
}
.gen-sub {
  margin: 6px 0 0;
  font-size: 11px;
  color: var(--sop-muted);
  line-height: 1.75;
}
.genbar {
  height: 5px;
  border-radius: 3px;
  background: var(--sop-track, #ecefec);
  overflow: hidden;
  margin: 16px 0 12px;
  i {
    display: block;
    height: 100%;
    border-radius: 3px;
    background: var(--sop-moss);
    transition: width 0.5s ease;
  }
}
.gsteps {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--sop-line);
  border-radius: 10px;
  background: var(--sop-card);
  overflow: hidden;
}
.gstep {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--sop-line);
  font-size: 11.5px;
  color: var(--sop-muted);
  &:last-child {
    border-bottom: 0;
  }
  .n {
    font-family: var(--sop-mono);
    font-size: 9px;
    color: var(--sop-line-2);
  }
  b {
    font-weight: 500;
    color: var(--sop-muted);
  }
  .st {
    margin-left: auto;
    font-family: var(--sop-mono);
    font-size: 9.5px;
    color: var(--sop-muted);
  }
  &.is-run {
    background: var(--sop-moss-tint);
    b {
      color: var(--sop-moss);
    }
    .n {
      color: var(--sop-moss);
    }
  }
  &.is-done {
    b {
      color: var(--sop-ink-2);
    }
    .st {
      color: var(--sop-moss);
    }
  }
}
.gqueries {
  margin-top: 12px;
  padding: 10px 12px;
  border: 1px dashed var(--sop-line);
  border-radius: 9px;
  background: var(--sop-surface-soft);
  .k {
    font-family: var(--sop-mono);
    font-size: 8.5px;
    letter-spacing: 0.1em;
    color: var(--sop-muted);
  }
}
.qchips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
}
.qchip {
  font-family: var(--sop-mono);
  font-size: 10px;
  padding: 4px 9px;
  border-radius: 999px;
  border: 1px solid var(--sop-line);
  background: var(--sop-card);
  color: var(--sop-ink-2);
}
.gen-foot {
  margin-top: 14px;
  display: flex;
  align-items: center;
  gap: 10px;
  .hint {
    font-size: 10px;
    color: var(--sop-muted);
  }
}

/* ---------- 结果页 ---------- */
.back {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  color: var(--sop-muted);
  margin-bottom: 10px;
  border: 0;
  background: transparent;
  cursor: pointer;
  &:hover {
    color: var(--sop-moss);
  }
}
.res-head {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  h2 {
    margin: 6px 0 0;
    font-family: var(--sop-serif);
    font-size: 24px;
    font-weight: 600;
    letter-spacing: 0.02em;
    color: var(--sop-ink);
  }
}
.res-tags {
  display: flex;
  align-items: center;
  gap: 6px;
}
.res-desc {
  margin: 6px 0 0;
  font-size: 11.5px;
  color: var(--sop-muted);
  line-height: 1.75;
  max-width: 640px;
}
.res-acts {
  margin-left: auto;
  display: flex;
  gap: 6px;
  flex: none;
  padding-top: 2px;
  flex-wrap: wrap;
}
.res-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 11px;
}
.sec {
  margin-top: 18px;
}
.sec-head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 0 0 8px;
  font-family: var(--sop-mono);
  font-size: 9.5px;
  letter-spacing: 0.16em;
  color: var(--sop-muted);
  b {
    color: var(--sop-ink-2);
    font-weight: 500;
    letter-spacing: 0.1em;
  }
  &::after {
    content: '';
    flex: 1;
    height: 1px;
    background: var(--sop-line);
  }
}
.reading {
  padding: 14px 16px;
  border: 1px solid var(--sop-line);
  border-radius: 10px;
  background: var(--sop-card);
  p {
    margin: 0;
    font-family: var(--sop-serif);
    font-size: 12.5px;
    line-height: 2;
    color: var(--sop-ink-2);
  }
  .refs {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 10px;
    padding-top: 9px;
    border-top: 1px dashed var(--sop-line);
  }
}
.ref {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 8px;
  border: 1px solid var(--sop-line);
  border-radius: 999px;
  font-size: 10px;
  color: var(--sop-ink-2);
  background: var(--sop-surface-soft);
}
.ritem {
  display: flex;
  gap: 11px;
  padding: 12px 4px;
  border-bottom: 1px solid var(--sop-line);
  &:first-of-type {
    border-top: 1px solid var(--sop-line);
  }
  &.is-picked {
    background: linear-gradient(90deg, rgba(238, 245, 239, 0.85), transparent 62%);
  }
}
.ritem-no {
  width: 22px;
  flex: none;
  font-family: var(--sop-mono);
  font-size: 10px;
  color: var(--sop-line-2);
  padding-top: 2px;
}
.ritem-main {
  min-width: 0;
  flex: 1;
}
.ritem-head {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  b {
    font-size: 12.5px;
    font-weight: 500;
    color: var(--sop-ink);
  }
  .cat {
    font-family: var(--sop-mono);
    font-size: 9.5px;
    color: var(--sop-muted);
  }
}
.pick {
  margin-left: auto;
  flex: none;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 22px;
  padding: 0 8px;
  border: 1px solid var(--sop-line);
  border-radius: 999px;
  font-size: 10px;
  color: var(--sop-muted);
  background: var(--sop-card);
  cursor: pointer;
  white-space: nowrap;
  transition: 0.15s;
  i {
    width: 11px;
    height: 11px;
    border: 1px solid var(--sop-line-2);
    border-radius: 3px;
    display: grid;
    place-items: center;
    font-size: 8px;
    line-height: 1;
    color: #fff;
    font-style: normal;
  }
  &:hover {
    border-color: color-mix(in srgb, var(--sop-moss) 40%, transparent);
    color: var(--sop-moss);
  }
  &.is-on {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    background: var(--sop-moss-tint);
    color: var(--sop-moss);
    i {
      background: var(--sop-moss);
      border-color: var(--sop-moss);
    }
  }
  &.is-added {
    border-style: dashed;
    color: var(--sop-moss);
    background: var(--sop-moss-tint);
    opacity: 0.85;
    cursor: default;
  }
}
.lvl {
  height: 18px;
  padding: 0 6px;
  border-radius: 4px;
  font-size: 9.5px;
  line-height: 18px;
  border: 1px solid var(--sop-line);
  color: var(--sop-ink-2);
  white-space: nowrap;
  &--low {
    background: var(--sop-moss-tint);
    border-color: color-mix(in srgb, var(--sop-moss) 20%, transparent);
    color: var(--sop-moss);
  }
  &--mid {
    background: var(--sop-amber-bg, #f7edda);
    border-color: color-mix(in srgb, var(--sop-amber, #a56a1c) 20%, transparent);
    color: var(--sop-amber, #a56a1c);
  }
  &--high {
    background: var(--sop-red-bg, #f8e8e2);
    border-color: color-mix(in srgb, var(--sop-red, #b0452f) 20%, transparent);
    color: var(--sop-red, #b0452f);
  }
}
.why {
  margin: 5px 0 0;
  font-size: 11px;
  line-height: 1.8;
  color: var(--sop-ink-2);
}
.fit {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  margin-top: 6px;
  font-size: 10.5px;
  line-height: 1.75;
  color: var(--sop-muted);
}
.fit-k {
  flex: none;
  font-family: var(--sop-mono);
  font-size: 8.5px;
  letter-spacing: 0.08em;
  color: var(--sop-muted);
  padding-top: 2px;
}
.step {
  margin-top: 6px;
  padding: 7px 9px;
  border-radius: 7px;
  background: var(--sop-moss-tint);
  border: 1px solid color-mix(in srgb, var(--sop-moss) 14%, transparent);
  font-size: 10.5px;
  line-height: 1.7;
  color: var(--sop-ink-2);
  b {
    color: var(--sop-moss);
    font-weight: 500;
    margin-right: 4px;
  }
}
.src-line {
  margin-top: 6px;
  font-family: var(--sop-mono);
  font-size: 9px;
  color: var(--sop-muted);
  letter-spacing: 0.02em;
  word-break: break-all;
  a {
    color: var(--sop-blue, #2b5d8a);
    border-bottom: 1px dashed color-mix(in srgb, var(--sop-blue, #2b5d8a) 40%, transparent);
    &:hover {
      color: var(--sop-moss);
    }
  }
}
.tips {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 6px;
  li {
    display: flex;
    gap: 8px;
    font-size: 11px;
    line-height: 1.75;
    color: var(--sop-ink-2);
    padding: 8px 10px;
    border: 1px solid var(--sop-line);
    border-radius: 8px;
    background: var(--sop-card);
  }
  .n {
    font-family: var(--sop-mono);
    font-size: 9px;
    color: var(--sop-moss);
    flex: none;
    padding-top: 2px;
  }
}
.warn-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.warn-item {
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid color-mix(in srgb, var(--sop-amber, #a56a1c) 22%, transparent);
  background: var(--sop-amber-bg, #f7edda);
  font-size: 11px;
  line-height: 1.75;
  color: #7a4d12;
}
.qnote {
  margin-top: 7px;
  font-size: 10px;
  line-height: 1.7;
  color: var(--sop-muted);
}
.res-foot {
  margin-top: 20px;
  padding-top: 12px;
  border-top: 1px solid var(--sop-line);
  font-family: var(--sop-mono);
  font-size: 9px;
  line-height: 1.9;
  color: var(--sop-muted);
  letter-spacing: 0.02em;
}
.hist {
  margin: 12px 0 0;
  border: 1px solid var(--sop-line);
  border-radius: 10px;
  overflow: hidden;
  background: var(--sop-card);
}
.hist-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border-bottom: 1px solid var(--sop-line);
  background: var(--sop-surface-soft);
  font-size: 11px;
  color: var(--sop-ink-2);
  .meta {
    margin-left: auto;
    font-family: var(--sop-mono);
    font-size: 9px;
    color: var(--sop-muted);
  }
}
.hist-empty {
  padding: 14px 12px;
  font-size: 11px;
  color: var(--sop-muted);
}
.hist-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  border-bottom: 1px solid var(--sop-line);
  font-size: 11px;
  color: var(--sop-ink-2);
  &:last-child {
    border-bottom: 0;
  }
  .t {
    font-family: var(--sop-mono);
    font-size: 10px;
    color: var(--sop-muted);
    font-variant-numeric: tabular-nums;
  }
  .sp {
    flex: 1;
  }
}
.todobar {
  position: sticky;
  bottom: 12px;
  z-index: 5;
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 14px;
  padding: 10px 14px;
  border: 1px solid color-mix(in srgb, var(--sop-moss) 28%, transparent);
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.95);
  backdrop-filter: blur(8px);
  box-shadow: 0 16px 36px -24px rgba(22, 29, 24, 0.5);
  font-size: 11.5px;
  color: var(--sop-ink-2);
  b {
    color: var(--sop-moss);
    font-weight: 600;
  }
  .sp {
    flex: 1;
  }
}

/* ---------- 弹窗 ---------- */
.mask {
  position: fixed;
  inset: 0;
  z-index: 60;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: rgba(22, 29, 24, 0.32);
}
.modal {
  width: min(580px, 100%);
  max-height: 84vh;
  overflow-y: auto;
  padding: 18px 20px;
  border: 1px solid var(--sop-line);
  border-radius: 14px;
  background: var(--sop-card);
  box-shadow: 0 30px 80px -30px rgba(22, 29, 24, 0.5);
  h3 {
    margin: 0;
    font-family: var(--sop-serif);
    font-size: 16px;
    font-weight: 600;
    color: var(--sop-ink);
  }
}
.modal-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  p {
    margin: 5px 0 0;
    font-size: 10.5px;
    line-height: 1.75;
    color: var(--sop-muted);
  }
}
.ins-icon-btn {
  width: 28px;
  height: 28px;
  flex: none;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--sop-muted);
  display: grid;
  place-items: center;
  cursor: pointer;
  &:hover {
    background: var(--sop-surface-soft);
    color: var(--sop-ink);
  }
}
.modal-foot {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 16px;
}
.field {
  margin-top: 12px;
  label {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11px;
    color: var(--sop-ink-2);
    margin-bottom: 5px;
  }
  .cnt {
    font-family: var(--sop-mono);
    font-size: 9px;
    color: var(--sop-muted);
  }
  input[type='text'],
  textarea {
    width: 100%;
    border: 1px solid var(--sop-line);
    border-radius: 8px;
    padding: 8px 10px;
    font: inherit;
    font-size: 12px;
    color: var(--sop-ink);
    background: var(--sop-card);
    outline: none;
    box-sizing: border-box;
  }
  textarea {
    resize: vertical;
    min-height: 62px;
    line-height: 1.7;
  }
  input:focus,
  textarea:focus {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 6%, transparent);
  }
}
.intents {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
}
.intent-opt {
  border: 1px solid var(--sop-line);
  border-radius: 9px;
  padding: 9px 10px;
  text-align: left;
  background: var(--sop-card);
  cursor: pointer;
  transition: 0.15s;
  b {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11.5px;
    font-weight: 500;
  }
  > span {
    display: block;
    margin-top: 3px;
    font-size: 9.5px;
    line-height: 1.6;
    color: var(--sop-muted);
  }
  &.is-on {
    border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
    background: var(--sop-moss-tint);
  }
}
.scope-seg {
  display: flex;
  border: 1px solid var(--sop-line);
  border-radius: 8px;
  overflow: hidden;
  margin-top: 10px;
  width: fit-content;
  button {
    height: 28px;
    padding: 0 11px;
    font-size: 11px;
    color: var(--sop-muted);
    background: transparent;
    border: 0;
    cursor: pointer;
    & + button {
      border-left: 1px solid var(--sop-line);
    }
    &.is-on {
      background: var(--sop-moss-tint);
      color: var(--sop-moss);
      font-weight: 500;
    }
  }
}
.cand {
  border: 1px solid var(--sop-line);
  border-radius: 10px;
  padding: 10px 12px;
  margin-top: 8px;
  background: var(--sop-card);
  p {
    margin: 6px 0 0;
    font-size: 10.5px;
    line-height: 1.75;
    color: var(--sop-ink-2);
  }
  .refs {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    margin-top: 7px;
  }
}
.cand-head {
  display: flex;
  align-items: center;
  gap: 7px;
  b {
    font-size: 12.5px;
    font-weight: 500;
    color: var(--sop-ink);
  }
  .btn {
    margin-left: auto;
  }
}
.sug-loading {
  padding: 26px 0;
  text-align: center;
  font-size: 11px;
  color: var(--sop-muted);
}
.sug-note {
  margin-top: 10px;
  font-size: 10px;
  line-height: 1.7;
  color: var(--sop-muted);
}
.confirm-text {
  margin: 8px 0 0;
  font-size: 11.5px;
  line-height: 1.75;
  color: var(--sop-ink-2);
}
.todo-rows {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 12px;
}
.todo-row {
  border: 1px solid var(--sop-line);
  border-radius: 9px;
  padding: 9px 10px;
  background: var(--sop-card);
  input[type='text'] {
    width: 100%;
    box-sizing: border-box;
    border: 1px solid var(--sop-line);
    border-radius: 7px;
    padding: 6px 8px;
    font: inherit;
    font-size: 11.5px;
    color: var(--sop-ink);
    outline: none;
    background: var(--sop-card);
    &:focus {
      border-color: color-mix(in srgb, var(--sop-moss) 45%, transparent);
      box-shadow: 0 0 0 3px color-mix(in srgb, var(--sop-moss) 6%, transparent);
    }
  }
}
.todo-note {
  margin-top: 5px;
  font-size: 10px;
  line-height: 1.65;
  color: var(--sop-muted);
}
.todo-fields {
  display: flex;
  gap: 12px;
  align-items: center;
  margin-top: 7px;
  flex-wrap: wrap;
  label {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-family: var(--sop-mono);
    font-size: 9px;
    letter-spacing: 0.06em;
    color: var(--sop-muted);
  }
  input[type='date'],
  select {
    border: 1px solid var(--sop-line);
    border-radius: 6px;
    padding: 3px 6px;
    font: inherit;
    font-size: 10.5px;
    color: var(--sop-ink-2);
    background: var(--sop-card);
    outline: none;
  }
}

@container insight (max-width: 1000px) {
  .brief {
    grid-template-columns: minmax(0, 1fr);
  }
  .dcards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@container insight (max-width: 640px) {
  .dcards {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
