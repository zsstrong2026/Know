// 启动标准模式本地后端（复用标准 E2E 的 PG/Redis 环境变量），并托管临时工作目录。
import { spawn, spawnSync } from 'node:child_process'
import fs from 'node:fs'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

async function freePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer()
    srv.on('error', reject)
    srv.listen(0, '127.0.0.1', () => {
      const port = srv.address().port
      srv.close(() => resolve(port))
    })
  })
}

function parseDSN(dsn) {
  const u = new URL(dsn)
  return {
    host: u.hostname,
    port: u.port || '5432',
    user: decodeURIComponent(u.username),
    password: decodeURIComponent(u.password),
    database: decodeURIComponent(u.pathname.replace(/^\//, '')),
  }
}

// removeWorkDir 先解除配置/迁移目录联接，再清理临时工作目录，避免误删仓库文件。
function removeWorkDir(workDir) {
  for (const name of ['config', 'migrations']) {
    const link = path.join(workDir, name)
    try {
      fs.unlinkSync(link)
    } catch {
      try {
        fs.rmdirSync(link)
      } catch {
        // 目录联接可能不存在或已被清理
      }
    }
  }
  fs.rmSync(workDir, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 })
}

export async function startBackend({ repoRoot, dsn, redisAddr }) {
  const db = parseDSN(dsn)
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'weknora-compile-browser-'))
  for (const name of ['config', 'migrations']) {
    // 直接用目录联接指向仓库资源，避免 Node 在 Windows 上递归复制时触发原生崩溃。
    const linkType = process.platform === 'win32' ? 'junction' : 'dir'
    fs.symlinkSync(path.join(repoRoot, name), path.join(workDir, name), linkType)
  }
  const binName = process.platform === 'win32' ? 'WeKnora-browser-e2e.exe' : 'WeKnora-browser-e2e'
  const binPath = path.join(workDir, binName)
  const build = spawnSync('go', ['build', '-o', binPath, './cmd/server'], {
    cwd: repoRoot,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: { ...process.env, CGO_ENABLED: '1' },
    encoding: 'utf8',
  })
  if (build.status !== 0) {
    removeWorkDir(workDir)
    throw new Error(`后端构建失败:\n${build.stdout || ''}${build.stderr || ''}`)
  }

  const port = await freePort()
  const baseURL = `http://127.0.0.1:${port}`
  const logs = []
  const server = spawn(binPath, [], {
    cwd: workDir,
    env: {
      ...process.env,
      ENV_FILE: '',
      GIN_MODE: 'release',
      LOG_LEVEL: 'info',
      SERVER_HOST: '127.0.0.1',
      SERVER_PORT: String(port),
      DB_DRIVER: 'postgres',
      DB_HOST: db.host,
      DB_PORT: db.port,
      DB_USER: db.user,
      DB_PASSWORD: db.password,
      DB_NAME: db.database,
      RETRIEVE_DRIVER: 'postgres',
      REDIS_ADDR: redisAddr,
      STREAM_MANAGER_TYPE: 'redis',
      REDIS_PREFIX: 'compile-browser-e2e:',
      STORAGE_TYPE: 'local',
      LOCAL_STORAGE_BASE_DIR: path.join(workDir, 'data', 'files'),
      JWT_SECRET: 'compile-browser-e2e-jwt-secret-0123456789',
      SYSTEM_AES_KEY: '0123456789abcdef0123456789abcdef',
      NEO4J_ENABLE: 'false',
      WEKNORA_SANDBOX_MODE: 'disabled',
      ENABLE_GRAPH_RAG: 'false',
      DISABLE_REGISTRATION: 'false',
      SSRF_WHITELIST: '127.0.0.1,localhost',
      CONCURRENCY_POOL_SIZE: '2',
      NO_PROXY: '127.0.0.1,localhost',
      no_proxy: '127.0.0.1,localhost',
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  let exited = false
  let exitInfo = ''
  const collect = (chunk) => {
    const text = chunk.toString('utf8')
    logs.push(text)
    if (logs.length > 400) logs.shift()
  }
  server.stdout.on('data', collect)
  server.stderr.on('data', collect)
  server.on('exit', (code, signal) => {
    exited = true
    exitInfo = `code=${code} signal=${signal}`
  })

  const deadline = Date.now() + 90000
  while (Date.now() < deadline) {
    if (exited) {
      throw new Error(`后端提前退出 (${exitInfo}):\n${logs.join('').slice(-3000)}`)
    }
    try {
      const resp = await fetch(`${baseURL}/health`)
      if (resp.ok) {
        return {
          baseURL,
          workDir,
          logs,
          async stop() {
            if (!exited) {
              server.kill()
              const stopDeadline = Date.now() + 8000
              while (!exited && Date.now() < stopDeadline) await sleep(150)
              if (!exited) {
                server.kill('SIGKILL')
                await sleep(400)
              }
            }
            // Windows 下进程退出后句柄可能延迟释放，重试清理临时目录。
            for (let i = 0; i < 10; i++) {
              try {
                removeWorkDir(workDir)
                return
              } catch {
                await sleep(250)
              }
            }
          },
        }
      }
    } catch {
      // 等待后端启动
    }
    await sleep(300)
  }
  server.kill()
  throw new Error(`后端健康检查超时:\n${logs.join('').slice(-3000)}`)
}
