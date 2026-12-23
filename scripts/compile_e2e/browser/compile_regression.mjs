// 知识编译浏览器回归基线：一条命令启动标准模式后端 + 前端产物，使用无头浏览器覆盖编译核心页面。
// 前置：设置 WEKNORA_COMPILE_E2E_DSN / WEKNORA_COMPILE_E2E_REDIS（scripts/compile_e2e/run_browser.* 会自动启动依赖容器）。
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { startBackend } from './backend.mjs'
import { launchBrowser } from './cdp.mjs'
import { seedCompileData, startMockLLM } from './fixture.mjs'
import { createStaticProxyServer } from './static_server.mjs'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const repoRoot = path.resolve(__dirname, '../../..')
const dsn = (process.env.WEKNORA_COMPILE_E2E_DSN || '').trim()
const redisAddr = (process.env.WEKNORA_COMPILE_E2E_REDIS || '').trim()
if (!dsn || !redisAddr) {
  console.error('缺少 WEKNORA_COMPILE_E2E_DSN / WEKNORA_COMPILE_E2E_REDIS，请通过 scripts/compile_e2e/run_browser.* 运行')
  process.exit(1)
}
const distDir = path.join(repoRoot, 'frontend', 'dist')
if (!fs.existsSync(path.join(distDir, 'index.html'))) {
  console.error('未找到 frontend/dist/index.html，请先在 frontend 目录执行 npm run build')
  process.exit(1)
}

const steps = []
async function step(name, fn) {
  const start = Date.now()
  process.stdout.write(`→ ${name} ... `)
  await fn()
  steps.push(name)
  console.log(`PASS (${Date.now() - start}ms)`)
}

function assert(condition, message) {
  if (!condition) throw new Error(message)
}

async function runScenario(browser, webURL, seed, backend) {
  const uploadMaterial = path.join(backend.workDir, '补充材料.md')
  const schemaImport = path.join(backend.workDir, 'schema-import.json')
  fs.writeFileSync(uploadMaterial, '# 补充材料\n\n上传文件解析基线。\n', 'utf8')
  fs.writeFileSync(schemaImport, JSON.stringify({
    objects: [{ name: '设备', label: '设备', description: '导入对象', attributes: [{ name: 'name', label: '名称', type: 'string', required: true }] }],
    relations: [],
  }), 'utf8')

  await step('登录并进入编译空间列表', async () => {
    await browser.navigate(`${webURL}/login`)
    await browser.waitFor(`document.querySelector('input[placeholder="输入邮箱地址"]')`, { message: '登录页未渲染' })
    await browser.fill('input[placeholder="输入邮箱地址"]', seed.email)
    await browser.fill('input[placeholder="输入密码"]', seed.password)
    await browser.click('button[type="submit"]')
    await browser.waitFor(`Boolean(localStorage.getItem('weknora_token')) && !location.pathname.startsWith('/login')`, {
      timeout: 20000, message: 'UI 登录未成功',
    })
    await browser.navigate(`${webURL}/platform/compile`)
    // 首次登录的新用户会弹出新手引导，先跳过避免遮挡页面。
    const hasSkip = await browser.evaluate(`Array.from(document.querySelectorAll('button')).some(b => b.innerText.includes('跳过引导'))`)
    if (hasSkip) await browser.clickByText('button', '跳过引导').catch(() => {})
    await browser.waitFor(`document.querySelector('.compile-spaces-page')`, { message: '编译空间列表未渲染' })
    await browser.waitFor(`Array.from(document.querySelectorAll('.space-name')).some(el => el.textContent.includes(${JSON.stringify(seed.spaceName)}))`, {
      message: '种子空间未出现在列表',
    })
  })

  await step('空间列表：计数/模板/新建/筛选/编辑', async () => {
    const seedCard = await browser.evaluate(`(() => {
      const card = Array.from(document.querySelectorAll('.space-card')).find(c => c.innerText.includes(${JSON.stringify(seed.spaceName)}))
      return card ? card.innerText : ''
    })()`)
    assert(seedCard.includes('引用知识'), '空间卡片缺少引用知识计数')
    assert(seedCard.includes('资产'), '空间卡片缺少资产计数')
    const templateCount = await browser.evaluate(`document.querySelectorAll('.template-card').length`)
    assert(templateCount > 0, '未渲染行业模板卡片')

    const newName = 'UI新建空间A'
    await browser.clickByText('.header-actions button', '新建空间')
    await browser.waitFor(`document.querySelector('.create-panel')`, { message: '新建空间弹窗未打开' })
    await browser.fill('.create-panel input[placeholder="空间名称（必填）"]', newName)
    await browser.clickByText('.create-panel button', '创建空间')
    await browser.waitFor(`Array.from(document.querySelectorAll('.space-name')).some(el => el.textContent.trim() === ${JSON.stringify(newName)})`, {
      message: '新建空间未出现在列表',
    })

    await browser.fill('.filter-row input[placeholder="搜索空间名称 / 描述"]', newName)
    await browser.waitFor(`document.querySelectorAll('.space-card').length === 1`, { message: '空间筛选结果不符合预期' })
    await browser.fill('.filter-row input[placeholder="搜索空间名称 / 描述"]', '')

    await browser.evaluate(`(() => {
      const card = Array.from(document.querySelectorAll('.space-card')).find(c => c.innerText.includes(${JSON.stringify(newName)}))
      const btn = Array.from(card.querySelectorAll('button')).find(b => b.textContent.includes('编辑'))
      btn.click()
    })()`)
    await browser.waitFor(`document.querySelector('.edit-panel')`, { message: '编辑弹窗未打开' })
    const editedName = 'UI新建空间B'
    await browser.fill('.edit-panel input[placeholder="空间名称（必填）"]', editedName)
    await browser.clickByText('.edit-panel button', '保存')
    await browser.waitFor(`Array.from(document.querySelectorAll('.space-name')).some(el => el.textContent.trim() === ${JSON.stringify(editedName)})`, {
      message: '编辑后的空间名称未刷新',
    })
  })

  await step('行业模板创建空间 + Schema 导入/保存', async () => {
    await browser.click('.template-card button')
    await browser.waitFor(`/^\\/platform\\/compile\\/[^/]+$/.test(location.pathname)`, { message: '模板创建后未跳转到空间详情' })
    await browser.waitFor(`document.querySelector('.schema-editor')`, { message: '模板初始 Schema 未直接打开' })
    const title = await browser.text('.schema-editor')
    assert(title.includes('本体 Schema 审阅'), 'Schema 编辑器标题缺失')
    await browser.setFileInput('.schema-editor input[type="file"]', schemaImport)
    await browser.waitFor(`document.querySelector('.schema-editor .object-card input')?.value === '设备'`, {
      message: 'Schema 文件导入未生效',
    })
    await browser.clickByText('.schema-editor button', '保存草稿')
    await browser.waitFor(`document.body.innerText.includes('Schema 草稿已保存')`, { message: 'Schema 草稿保存提示未出现' })
    await browser.waitFor(`Array.from(document.querySelectorAll('.schema-editor button')).some(b => b.innerText.includes('导出 YAML'))`, {
      message: 'Schema 编辑器缺少导出 YAML 入口',
    })
  })

  await step('空间详情：Composer 多文件解析与来源展示', async () => {
    await browser.navigate(`${webURL}/platform/compile/${seed.spaceID}`)
    await browser.waitFor(`document.querySelector('.compile-space-page')`, { message: '种子空间详情未渲染' })
    await browser.waitFor(`document.body.innerText.includes(${JSON.stringify(seed.kbName)})`, { message: '引用知识库名称未展示' })
    await browser.waitFor(`document.querySelectorAll('.asset-card').length >= 2`, { message: '种子空间资产未加载' })
    await browser.setFileInput('.composer input[type="file"]', uploadMaterial)
    await browser.waitFor(`document.querySelector('.uploaded-item')?.innerText.includes('补充材料.md')`, {
      message: 'Composer 上传文件结果未展示',
    })
    const promptValue = await browser.evaluate(`document.querySelector('.composer textarea')?.value || ''`)
    assert(promptValue.includes('补充材料（补充材料.md）'), '上传文本未并入编译目标')
  })

  await step('实例审阅：证据/冲突/合并/拆分', async () => {
    await browser.evaluate(`(() => {
      const card = Array.from(document.querySelectorAll('.asset-card')).find(c => c.innerText.includes('本体实例'))
      Array.from(card.querySelectorAll('button')).find(b => b.textContent.includes('打开')).click()
    })()`)
    await browser.waitFor(`document.querySelector('.review-panel')`, { message: '实例审阅面板未加载' })
    await browser.waitFor(`document.body.innerText.includes('产品A')`, { message: '实例列表缺少产品A' })
    await browser.waitFor(`Array.from(document.querySelectorAll('.badge.conflict')).length >= 1`, {
      message: '跨文档价格差异未生成冲突标记',
    })
    await browser.evaluate(`(() => {
      const row = Array.from(document.querySelectorAll('.review-panel tbody tr')).find(r => r.innerText.includes('产品A'))
      Array.from(row.querySelectorAll('button')).find(b => b.textContent.includes('查看证据')).click()
    })()`)
    await browser.waitFor(`document.querySelector('.ev-panel')`, { message: '证据抽屉未打开' })
    await browser.waitFor(`/冲突对比（[1-9]/.test(document.querySelector('.ev-panel').innerText)`, { message: '证据抽屉未展示冲突对比' })
    const evidenceText = await browser.text('.ev-panel')
    assert(evidenceText.includes('来源引用'), '证据抽屉缺少来源引用')
    assert(evidenceText.includes('证据切片'), '证据抽屉缺少切片证据')
    assert(evidenceText.includes('产品A提供基础版套餐'), '证据抽屉未展示切片原文')
    await browser.clickByText('.ev-actions button', '关闭')
    await browser.waitFor(`!document.querySelector('.ev-panel')`, { message: '证据抽屉未关闭' })

    // 勾选两条同类型「产品」实体后合并。
    await browser.evaluate(`(() => {
      const rows = Array.from(document.querySelectorAll('.review-panel tbody tr')).filter(r => {
        const meta = r.querySelector('.meta')
        return meta && meta.textContent.trim() === '产品'
      })
      rows.slice(0, 2).forEach(r => r.querySelector('input[type="checkbox"]').click())
    })()`)
    await browser.waitFor(`Array.from(document.querySelectorAll('.review-panel button')).some(b => b.innerText.includes('合并所选（2）') && !b.disabled)`, {
      message: '未完成两条实体勾选',
    })
    await browser.clickByText('.review-panel button', '合并所选（2）')
    await browser.waitFor(`!Array.from(document.querySelectorAll('.review-panel tbody tr .name')).some(el => el.textContent.trim() === '产品B')`, {
      timeout: 20000, message: '实体合并后产品B仍存在',
    })
    await browser.evaluate(`(() => {
      const row = Array.from(document.querySelectorAll('.review-panel tbody tr')).find(r => r.innerText.includes('产品A'))
      Array.from(row.querySelectorAll('button')).find(b => b.textContent.includes('拆分')).click()
    })()`)
    await browser.waitFor(`Array.from(document.querySelectorAll('.review-panel tbody tr .name')).some(el => el.textContent.trim() === '拆分实体')`, {
      message: '实体拆分结果未出现',
    })
  })

  await step('图谱视图、质量报告、组织共享与 Skill 面板', async () => {
    await browser.clickByText('.panel-actions button', '图谱视图')
    await browser.waitFor(`document.querySelector('.graph-view .graph-svg')`, { message: '图谱视图未渲染' })
    await browser.waitFor(`document.querySelectorAll('.graph-svg .graph-node').length >= 1`, { message: '图谱节点为空' })

    await browser.evaluate(`(() => {
      const card = Array.from(document.querySelectorAll('.asset-card')).find(c => c.innerText.includes('本体实例'))
      Array.from(card.querySelectorAll('button')).find(b => b.textContent.includes('质量报告')).click()
    })()`)
    await browser.waitFor(`document.querySelector('.drawer-panel')?.innerText.includes('质量报告')`, { message: '质量报告抽屉未打开' })
    await browser.waitFor(`document.querySelector('.drawer-panel')?.innerText.includes('实例总数')`, { message: '质量报告指标未加载' })
    await browser.clickByText('.drawer-panel .drawer-actions button', '关闭')
    await browser.waitFor(`!document.querySelector('.drawer-panel')`, { message: '质量报告抽屉未关闭' })

    await browser.clickByText('.top-right button', '组织共享')
    await browser.waitFor(`document.querySelector('.drawer-panel')?.innerText.includes('组织共享')`, { message: '组织共享抽屉未打开' })
    await browser.waitFor(`Array.from(document.querySelectorAll('.share-form select option')).some(o => o.textContent.includes(${JSON.stringify(seed.orgName)}))`, {
      message: '共享抽屉未加载可共享组织',
    })
    const orgValue = await browser.evaluate(`Array.from(document.querySelectorAll('.share-form select option')).find(o => o.textContent.includes(${JSON.stringify(seed.orgName)})).value`)
    await browser.select('.share-form select', orgValue)
    await browser.clickByText('.share-form button', '共享到组织')
    await browser.waitFor(`document.querySelector('.share-item')?.innerText.includes(${JSON.stringify(seed.orgName)})`, {
      message: '共享到组织后列表未刷新',
    })
    await browser.clickByText('.share-item button', '取消共享')
    await browser.waitFor(`!document.querySelector('.share-item')`, { message: '取消共享后列表未清空' })
    await browser.clickByText('.drawer-panel .drawer-actions button', '关闭')
    await browser.waitFor(`!document.querySelector('.drawer-panel')`, { message: '组织共享抽屉未关闭' })

    await browser.waitFor(`document.querySelector('.skill-panel')`, { message: 'Skill 面板未渲染' })
    const assetOption = await browser.evaluate(`(() => {
      const opt = Array.from(document.querySelectorAll('.skill-panel .skill-form select option')).find(o => o.value)
      return opt ? opt.value : ''
    })()`)
    assert(assetOption, 'Skill 面板缺少可生成的已发布实例资产')
    await browser.select('.skill-panel .skill-form select', assetOption)
    await browser.clickByText('.skill-panel button', '生成指令包')
    await browser.waitFor(`document.querySelector('.skill-item')`, { message: 'Skill 指令包未生成' })
    await browser.clickByText('.skill-item button', '刷新状态')
    await browser.waitFor(`Array.from(document.querySelectorAll('.skill-item button')).some(b => b.innerText.includes('安装到沙箱'))`, {
      message: 'Skill 安装入口缺失',
    })
    await browser.clickByText('.skill-item button', '安装到沙箱')
    await browser.waitFor(`document.querySelector('.install-box')`, { message: 'Skill 安装面板未展开' })
  })

  await step('跨模块入口与引用抽屉', async () => {
    await browser.navigate(`${webURL}/platform/sop/items`)
    await browser.waitFor(`Array.from(document.querySelectorAll('button')).some(b => b.innerText.includes('引用编译知识'))`, {
      message: 'SOP 页面缺少引用编译知识入口',
    })
    await browser.clickByText('button', '引用编译知识')
    await browser.waitFor(`document.querySelector('.ref-panel')`, { message: '引用编译知识抽屉未打开' })
    await browser.waitFor(`document.querySelector('.ref-card')?.innerText.includes(${JSON.stringify(seed.spaceName)})`, {
      message: '引用抽屉未列出已发布编译资产',
    })
    await browser.clickByText('.ref-card button', '查看摘要')
    await browser.waitFor(`document.querySelector('.preview-json')`, { message: '引用抽屉摘要未加载' })
    const preview = await browser.text('.preview-json')
    assert(preview.includes('version') || preview.includes('entities'), '摘要内容不符合查询返回结构')
    await browser.clickByText('.ref-card button', '打开编译空间')
    await browser.waitFor(`location.pathname.includes(${JSON.stringify('/platform/compile/' + seed.spaceID)})`, {
      message: '引用抽屉未跳转到编译空间',
    })
    await browser.waitFor(`document.querySelector('.compile-space-page')`, { message: '跳转后编译空间未渲染' })

    await browser.navigate(`${webURL}/platform/knowledge-bases/${seed.kbID}`)
    await browser.waitFor(`Array.from(document.querySelectorAll('button')).some(b => b.innerText.includes('知识编译'))`, {
      message: '知识库详情缺少知识编译入口',
    })
    await browser.clickByText('button', '知识编译')
    await browser.waitFor(`document.querySelector('.compile-spaces-page')`, { message: '知识库入口未跳转到编译空间列表' })
  })
}

let mockLLM
let backend
let webServer
let browser
let failureShot = ''
try {
  mockLLM = await startMockLLM()
  backend = await startBackend({ repoRoot, dsn, redisAddr })
  console.log(`标准模式后端已就绪: ${backend.baseURL} (模型桩 ${mockLLM.url})`)
  const seed = await seedCompileData(backend.baseURL, mockLLM)
  console.log(`种子数据已就绪: 空间 ${seed.spaceID}, 资产 ${seed.schemaAssetID}/${seed.ontologyAssetID}`)
  webServer = await createStaticProxyServer({ distDir, backendUrl: backend.baseURL })
  browser = await launchBrowser()
  try {
    await runScenario(browser, webServer.url, seed, backend)
  } catch (err) {
    failureShot = path.join(repoRoot, '.tmp', 'compile-browser-failure.png')
    await browser.screenshot(failureShot).catch(() => {})
    throw err
  }
  console.log(`\n浏览器回归基线通过，共 ${steps.length} 组场景。`)
} catch (err) {
  console.error(`\n浏览器回归失败: ${err.message}`)
  if (failureShot) console.error(`失败截图: ${failureShot}`)
  if (backend?.logs?.length) console.error(`后端日志尾部:\n${backend.logs.join('').slice(-2500)}`)
  process.exitCode = 1
} finally {
  await browser?.close()
  webServer?.server?.close()
  await backend?.stop()
  mockLLM?.server?.close()
}
