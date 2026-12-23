// 静态托管 frontend/dist，并把 /api 请求反向代理到标准模式后端。
import fs from 'node:fs'
import http from 'node:http'
import path from 'node:path'

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.ico': 'image/x-icon',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
  '.ttf': 'font/ttf',
  '.wasm': 'application/wasm',
  '.txt': 'text/plain; charset=utf-8',
  '.map': 'application/json; charset=utf-8',
}

function proxy(req, res, backend) {
  const target = new URL(req.url, backend)
  const headers = { ...req.headers, host: target.host }
  const proxyReq = http.request({
    protocol: target.protocol,
    hostname: target.hostname,
    port: target.port,
    method: req.method,
    path: target.pathname + target.search,
    headers,
  }, (proxyRes) => {
    res.writeHead(proxyRes.statusCode || 502, proxyRes.headers)
    proxyRes.pipe(res)
  })
  proxyReq.on('error', (err) => {
    res.writeHead(502, { 'Content-Type': 'application/json; charset=utf-8' })
    res.end(JSON.stringify({ error: `backend proxy error: ${err.message}` }))
  })
  req.pipe(proxyReq)
}

export function createStaticProxyServer({ distDir, backendUrl }) {
  return new Promise((resolve, reject) => {
    const server = http.createServer((req, res) => {
      const rawUrl = req.url || '/'
      if (rawUrl.startsWith('/api/')) {
        proxy(req, res, backendUrl)
        return
      }
      const urlPath = decodeURIComponent(rawUrl.split('?')[0])
      let filePath = path.join(distDir, path.normalize(urlPath).replace(/^([/\\])+/, ''))
      if (!filePath.startsWith(distDir)) {
        res.writeHead(403)
        res.end('Forbidden')
        return
      }
      if (!fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
        // SPA history 路由回退到 index.html；带扩展名的静态资源缺失直接 404。
        if (path.extname(urlPath) && urlPath !== '/index.html') {
          res.writeHead(404)
          res.end('Not Found')
          return
        }
        filePath = path.join(distDir, 'index.html')
      }
      const ext = path.extname(filePath).toLowerCase()
      res.writeHead(200, { 'Content-Type': MIME[ext] || 'application/octet-stream' })
      fs.createReadStream(filePath).pipe(res)
    })
    server.on('error', reject)
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address()
      resolve({ server, port, url: `http://127.0.0.1:${port}` })
    })
  })
}
