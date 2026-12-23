// 极简 Chrome DevTools Protocol 客户端：零第三方依赖，Node 24 内置 WebSocket + fetch。
import { spawn } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

export function resolveBrowserBinary() {
  const candidates = [
    process.env.BROWSER_BIN,
    process.env.CHROME_PATH,
    'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
    'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
    'C:/Program Files/Google/Chrome/Application/chrome.exe',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ].filter(Boolean)
  for (const p of candidates) {
    if (fs.existsSync(p)) return p
  }
  throw new Error('未找到可用浏览器，请设置环境变量 BROWSER_BIN')
}

async function freePort() {
  const net = await import('node:net')
  return new Promise((resolve, reject) => {
    const srv = net.createServer()
    srv.on('error', reject)
    srv.listen(0, '127.0.0.1', () => {
      const port = srv.address().port
      srv.close(() => resolve(port))
    })
  })
}

export async function launchBrowser({ width = 1440, height = 900 } = {}) {
  const binary = resolveBrowserBinary()
  const port = await freePort()
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'weknora-cdp-'))
  const args = [
    '--headless=new',
    '--disable-gpu',
    '--no-first-run',
    '--no-default-browser-check',
    '--disable-background-networking',
    '--disable-extensions',
    '--disable-sync',
    '--mute-audio',
    `--window-size=${width},${height}`,
    `--remote-debugging-port=${port}`,
    `--user-data-dir=${userDataDir}`,
    'about:blank',
  ]
  const proc = spawn(binary, args, { stdio: 'ignore' })
  const base = `http://127.0.0.1:${port}`
  let wsUrl = ''
  const deadline = Date.now() + 15000
  while (Date.now() < deadline) {
    try {
      const resp = await fetch(`${base}/json/list`)
      const list = await resp.json()
      const page = list.find((item) => item.type === 'page') || list[0]
      if (page?.webSocketDebuggerUrl) {
        wsUrl = page.webSocketDebuggerUrl
        break
      }
    } catch {
      // 浏览器尚未就绪
    }
    await sleep(200)
  }
  if (!wsUrl) {
    proc.kill()
    throw new Error('启动浏览器失败：未获取到 CDP 页面地址')
  }
  const client = new CDPClient(wsUrl, proc, userDataDir)
  await client.connect()
  await client.send('Page.enable')
  await client.send('Runtime.enable')
  await client.send('DOM.enable')
  await client.send('Emulation.setDeviceMetricsOverride', {
    width, height, deviceScaleFactor: 1, mobile: false,
  })
  return client
}

class CDPClient {
  constructor(wsUrl, proc, userDataDir) {
    this.wsUrl = wsUrl
    this.proc = proc
    this.userDataDir = userDataDir
    this.nextId = 1
    this.pending = new Map()
    this.ws = null
  }

  async connect() {
    this.ws = new WebSocket(this.wsUrl)
    await new Promise((resolve, reject) => {
      this.ws.addEventListener('open', resolve, { once: true })
      this.ws.addEventListener('error', () => reject(new Error('CDP WebSocket 连接失败')), { once: true })
    })
    this.ws.addEventListener('message', (event) => {
      let msg
      try {
        msg = JSON.parse(event.data)
      } catch {
        return
      }
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id)
        this.pending.delete(msg.id)
        if (msg.error) reject(new Error(`${msg.error.message || 'CDP error'}`))
        else resolve(msg.result)
        return
      }
      // 自动接受 confirm / prompt 对话框，保证合并、拆分、删除等交互可连续执行。
      if (msg.method === 'Page.javascriptDialogOpening') {
        this.send('Page.handleJavaScriptDialog', { accept: true, promptText: '拆分实体' }).catch(() => {})
      }
    })
  }

  send(method, params = {}) {
    const id = this.nextId++
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject })
      this.ws.send(JSON.stringify({ id, method, params }))
    })
  }

  async evaluate(expression) {
    const result = await this.send('Runtime.evaluate', {
      expression, returnByValue: true, awaitPromise: true,
    })
    if (result.exceptionDetails) {
      const text = result.exceptionDetails.exception?.description || result.exceptionDetails.text
      throw new Error(`页面脚本执行失败: ${text}`)
    }
    return result.result?.value
  }

  async navigate(url) {
    await this.send('Page.navigate', { url })
    await this.waitFor(`document.readyState === 'complete'`, { timeout: 20000, message: `页面加载超时: ${url}` })
    await sleep(250)
  }

  async waitFor(expression, { timeout = 15000, message = '', interval = 200 } = {}) {
    const deadline = Date.now() + timeout
    let lastErr = null
    while (Date.now() < deadline) {
      try {
        const ok = await this.evaluate(`Boolean((() => { try { return (${expression}) } catch (e) { return false } })())`)
        if (ok) return
      } catch (e) {
        lastErr = e
      }
      await sleep(interval)
    }
    const snapshot = await this.evaluate(
      `JSON.stringify({ url: location.href, title: document.title, text: (document.body?.innerText || '').slice(0, 1200) })`,
    ).catch(() => '')
    throw new Error(`${message || `等待条件超时: ${expression}`}\n当前页面: ${snapshot}${lastErr ? `\n最后错误: ${lastErr.message}` : ''}`)
  }

  async click(selector) {
    const ok = await this.evaluate(`(() => {
      const el = document.querySelector(${JSON.stringify(selector)})
      if (!el) return false
      el.scrollIntoView({ block: 'center' })
      el.click()
      return true
    })()`)
    if (!ok) throw new Error(`未找到点击目标: ${selector}`)
    await sleep(150)
  }

  async clickByText(selector, text, { scope = 'document' } = {}) {
    const ok = await this.evaluate(`(() => {
      const root = ${scope === 'document' ? 'document' : `document.querySelector(${JSON.stringify(scope)})`}
      if (!root) return false
      const el = Array.from(root.querySelectorAll(${JSON.stringify(selector)}))
        .find((node) => (node.innerText || node.textContent || '').trim().includes(${JSON.stringify(text)}))
      if (!el) return false
      el.scrollIntoView({ block: 'center' })
      el.click()
      return true
    })()`)
    if (!ok) throw new Error(`未找到包含文本「${text}」的 ${selector}${scope === 'document' ? '' : `（范围 ${scope}）`}`)
    await sleep(150)
  }

  async fill(selector, value) {
    const ok = await this.evaluate(`(() => {
      const el = document.querySelector(${JSON.stringify(selector)})
      if (!el) return false
      const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype
      const setter = Object.getOwnPropertyDescriptor(proto, 'value').set
      setter.call(el, ${JSON.stringify(value)})
      el.dispatchEvent(new Event('input', { bubbles: true }))
      el.dispatchEvent(new Event('change', { bubbles: true }))
      return true
    })()`)
    if (!ok) throw new Error(`未找到输入框: ${selector}`)
    await sleep(80)
  }

  async select(selector, value) {
    const ok = await this.evaluate(`(() => {
      const el = document.querySelector(${JSON.stringify(selector)})
      if (!el) return false
      el.value = ${JSON.stringify(value)}
      el.dispatchEvent(new Event('change', { bubbles: true }))
      return true
    })()`)
    if (!ok) throw new Error(`未找到下拉框: ${selector}`)
    await sleep(120)
  }

  async setFileInput(selector, filePath) {
    const doc = await this.send('DOM.getDocument', { depth: 0 })
    const node = await this.send('DOM.querySelector', {
      nodeId: doc.root.nodeId, selector,
    })
    if (!node.nodeId) throw new Error(`未找到文件输入框: ${selector}`)
    await this.send('DOM.setFileInputFiles', { nodeId: node.nodeId, files: [filePath] })
    await sleep(150)
  }

  async text(selector) {
    return this.evaluate(`document.querySelector(${JSON.stringify(selector)})?.innerText || ''`)
  }

  async bodyText() {
    return this.evaluate(`document.body?.innerText || ''`)
  }

  async screenshot(outPath) {
    const { data } = await this.send('Page.captureScreenshot', { format: 'png' })
    fs.mkdirSync(path.dirname(outPath), { recursive: true })
    fs.writeFileSync(outPath, Buffer.from(data, 'base64'))
  }

  async close() {
    try {
      await Promise.race([this.send('Browser.close'), sleep(1500)])
    } catch {
      // 忽略关闭失败
    }
    try {
      this.ws?.close()
    } catch {
      // 忽略
    }
    this.proc.kill()
    await sleep(300)
    try {
      fs.rmSync(this.userDataDir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 })
    } catch {
      // 临时目录清理失败不影响测试结论
    }
  }
}
