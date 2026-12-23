// 浏览器回归基线：本地模型桩 + 通过开放 API 预置可审阅、可共享的编译种子数据。
import http from 'node:http'

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

function mockInputs(input) {
  if (typeof input === 'string') return [input]
  if (Array.isArray(input)) return input.map((item) => String(item))
  return [String(input)]
}

function mockEmbedding(text) {
  const vec = new Array(8).fill(0)
  vec[0] = 0.75
  if (text.includes('产品') || text.includes('价格')) vec[1] = 0.65
  return vec
}

function mockReply(promptText) {
  if (promptText.includes('"entities"') || promptText.includes('抽取对象实例')) {
    const docRef = /文档引用：([^\n]+)/.exec(promptText)?.[1]?.trim() || ''
    const chunkID = /\[chunk ([^\]]+)\]/.exec(promptText)?.[1]?.trim() || ''
    if (!docRef || !chunkID) return '{"entities":[],"relations":[]}'
    const priceMatch = /价格(\d+)元/.exec(promptText)
    const price = priceMatch ? Number(priceMatch[1]) : 100
    return JSON.stringify({
      entities: [
        {
          type: '产品', name: '产品A', label: '产品A',
          properties: { name: '产品A', price: `${price}元/月` },
          confidence: 0.95, source_refs: [docRef], chunk_refs: [chunkID],
        },
        {
          type: '产品', name: '产品B', label: '产品B',
          properties: { name: '产品B', price: '50元/月' },
          confidence: 0.88, source_refs: [docRef], chunk_refs: [chunkID],
        },
        {
          type: '套餐', name: '基础版', label: '基础版',
          properties: { name: '基础版' },
          confidence: 0.9, source_refs: [docRef], chunk_refs: [chunkID],
        },
      ],
      relations: [
        {
          type: 'has_package', label: '包含套餐',
          source_type: '产品', source_name: '产品A',
          target_type: '套餐', target_name: '基础版',
          properties: {}, confidence: 0.9, source_refs: [docRef], chunk_refs: [chunkID],
        },
      ],
    })
  }
  if (promptText.includes('"objects"') || promptText.includes('本体 Schema')) {
    return JSON.stringify({
      objects: [
        {
          name: '产品', label: '产品', description: '可售卖产品',
          attributes: [
            { name: 'name', label: '名称', type: 'string', required: true },
            { name: 'price', label: '价格', type: 'string' },
          ],
        },
        {
          name: '套餐', label: '套餐', description: '产品套餐',
          attributes: [{ name: 'name', label: '名称', type: 'string', required: true }],
        },
      ],
      relations: [
        { name: 'has_package', label: '包含套餐', from: '产品', to: '套餐', cardinality: '1:n', description: '产品包含套餐' },
      ],
    })
  }
  return 'OK'
}

export function startMockLLM() {
  return new Promise((resolve, reject) => {
    const server = http.createServer((req, res) => {
      const chunks = []
      req.on('data', (c) => chunks.push(c))
      req.on('end', () => {
        let body = {}
        try {
          body = JSON.parse(Buffer.concat(chunks).toString('utf8') || '{}')
        } catch {
          res.writeHead(400).end('invalid json')
          return
        }
        if (req.url === '/v1/embeddings') {
          const inputs = mockInputs(body.input)
          const data = inputs.map((text, index) => ({
            object: 'embedding', index, embedding: mockEmbedding(text),
          }))
          res.writeHead(200, { 'Content-Type': 'application/json' })
          res.end(JSON.stringify({
            object: 'list', model: body.model || 'mock-embed', data,
            usage: { prompt_tokens: 8, total_tokens: 8 },
          }))
          return
        }
        if (req.url === '/v1/chat/completions') {
          const promptText = (body.messages || [])
            .map((m) => (typeof m.content === 'string' ? m.content : JSON.stringify(m.content)))
            .join('\n')
          const reply = mockReply(promptText)
          const model = body.model || 'mock-chat'
          if (body.stream) {
            res.writeHead(200, { 'Content-Type': 'text/event-stream' })
            res.write(`data: ${JSON.stringify({
              id: 'chatcmpl-compile-browser', object: 'chat.completion.chunk',
              created: Math.floor(Date.now() / 1000), model,
              choices: [{ index: 0, delta: { content: reply } }],
            })}\n\n`)
            res.write(`data: ${JSON.stringify({
              id: 'chatcmpl-compile-browser', object: 'chat.completion.chunk',
              created: Math.floor(Date.now() / 1000), model,
              choices: [{ index: 0, delta: {}, finish_reason: 'stop' }],
            })}\n\ndata: [DONE]\n\n`)
            res.end()
            return
          }
          res.writeHead(200, { 'Content-Type': 'application/json' })
          res.end(JSON.stringify({
            id: 'chatcmpl-compile-browser', object: 'chat.completion',
            created: Math.floor(Date.now() / 1000), model,
            choices: [{ index: 0, finish_reason: 'stop', message: { role: 'assistant', content: reply } }],
          }))
          return
        }
        res.writeHead(404).end('not found')
      })
    })
    server.on('error', reject)
    server.listen(0, '127.0.0.1', () => {
      resolve({ server, url: `http://127.0.0.1:${server.address().port}` })
    })
  })
}

async function api(baseURL, method, pathName, token, body, expected = 200) {
  const resp = await fetch(baseURL + pathName, {
    method,
    headers: {
      ...(body ? { 'Content-Type': 'application/json' } : {}),
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  const text = await resp.text()
  const statuses = Array.isArray(expected) ? expected : [expected]
  if (!statuses.includes(resp.status)) {
    throw new Error(`${method} ${pathName} -> ${resp.status} (期望 ${statuses.join('/')}): ${text}`)
  }
  return text ? JSON.parse(text) : null
}

async function waitFor(fn, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs
  let last
  while (Date.now() < deadline) {
    last = await fn()
    if (last) return last
    await sleep(400)
  }
  throw new Error(`等待超时: ${label}`)
}

export async function seedCompileData(baseURL, mockLLM) {
  const email = 'compile-browser@example.com'
  const password = 'CompileBrowserPassword!2026'
  // 允许重复运行：账号已存在时继续走登录流程。
  await api(baseURL, 'POST', '/api/v1/auth/register', '', {
    username: 'compile-browser-admin', email, password,
  }, [200, 201, 400, 409])
  const login = await api(baseURL, 'POST', '/api/v1/auth/login', '', { email, password })
  const token = login.token
  if (!token) throw new Error('登录返回缺少 token')

  const createModel = async (payload) => {
    const resp = await api(baseURL, 'POST', '/api/v1/models', token, payload, [200, 201])
    const id = resp?.data?.id || resp?.id
    if (!id) throw new Error('创建模型返回缺少 id')
    return id
  }
  const embedModelID = await createModel({
    name: 'browser-embed', display_name: 'Browser Embedding',
    type: 'Embedding', source: 'remote',
    parameters: {
      provider: 'openai', base_url: `${mockLLM.url}/v1`, api_key: 'sk-browser-e2e',
      interfaces: ['embeddings'], embedding_parameters: { dimension: 8 },
    },
  })
  const chatModelID = await createModel({
    name: 'browser-chat', display_name: 'Browser Chat',
    type: 'KnowledgeQA', source: 'remote',
    parameters: {
      provider: 'openai', base_url: `${mockLLM.url}/v1`, api_key: 'sk-browser-e2e',
      interfaces: ['chat'],
    },
  })

  const kbName = '浏览器回归知识库'
  const kbResp = await api(baseURL, 'POST', '/api/v1/knowledge-bases', token, {
    name: kbName, description: '浏览器回归种子数据',
    embedding_model_id: embedModelID, summary_model_id: chatModelID,
    chunking_config: { chunk_size: 300, chunk_overlap: 30, separators: ['\n\n', '\n'] },
    indexing_strategy: {
      vector_enabled: false, keyword_enabled: true, wiki_enabled: false, graph_enabled: false,
    },
  }, [200, 201])
  const kbID = kbResp?.data?.id
  if (!kbID) throw new Error('创建知识库返回缺少 id')

  const docContents = [
    '# 产品定价说明\n\n产品A提供基础版套餐，价格100元/月。基础版适用于中小企业客户。',
    '# 产品补充说明\n\n产品A同时面向企业客户，价格120元/月。产品B为轻量替代方案。',
  ]
  for (const content of docContents) {
    const manual = await api(baseURL, 'POST', `/api/v1/knowledge-bases/${kbID}/knowledge/manual`, token, {
      title: content.slice(2, 10), content, status: 'publish',
      process_config: { summary_enabled: false },
    })
    const knowledgeID = manual?.data?.id
    if (!knowledgeID) throw new Error('创建手工知识返回缺少 id')
    await waitFor(async () => {
      const resp = await api(baseURL, 'GET', `/api/v1/knowledge/${knowledgeID}`, token)
      const status = resp?.data?.parse_status
      if (status === 'failed') throw new Error(`文档索引失败: ${resp?.data?.error_message || ''}`)
      return status === 'completed'
    }, 60000, `文档索引 ${knowledgeID}`)
  }

  const spaceName = '浏览器回归种子空间'
  const space = await api(baseURL, 'POST', '/api/v1/compile/spaces', token, {
    name: spaceName, description: '浏览器回归基线预置空间', visibility: 'workspace',
  }, [200, 201])
  const spaceID = space.id
  if (!spaceID) throw new Error('创建编译空间返回缺少 id')
  await api(baseURL, 'POST', `/api/v1/compile/spaces/${spaceID}/sources`, token, {
    kb_id: kbID, scope_type: 'kb', mode: 'once',
  }, [200, 201])

  const run = await api(baseURL, 'POST', `/api/v1/compile/spaces/${spaceID}/runs`, token, {
    type: 'plan', template: 'ontology', prompt: '梳理产品与套餐定价关系',
  }, [200, 201, 202])
  await waitFor(async () => {
    const resp = await api(baseURL, 'GET', `/api/v1/compile/runs/${run.id}`, token)
    if (resp.status === 'failed' || resp.status === 'cancelled') {
      throw new Error(`Plan 任务失败: ${resp.error || ''}`)
    }
    return resp.status === 'succeeded'
  }, 90000, 'Plan 任务完成')

  const listAssets = async () => {
    const resp = await api(baseURL, 'GET', `/api/v1/compile/spaces/${spaceID}/assets`, token)
    return resp.assets || []
  }
  const schemaAsset = await waitFor(async () => {
    const assets = await listAssets()
    return assets.find((a) => a.kind === 'ontology_schema')
  }, 20000, '生成 Schema 资产')
  await api(baseURL, 'POST', `/api/v1/compile/assets/${schemaAsset.id}/publish`, token, {
    change_summary: '浏览器回归发布 Schema',
  })

  const ontologyAsset = await waitFor(async () => {
    const assets = await listAssets()
    return assets.find((a) => a.kind === 'ontology')
  }, 20000, '生成实例资产')
  await waitFor(async () => {
    const resp = await api(baseURL, 'GET', `/api/v1/compile/assets/${ontologyAsset.id}/entities?page_size=1`, token)
    return (resp.total || 0) >= 3
  }, 90000, '实例构建完成')

  for (const kind of ['entity', 'relation']) {
    await api(baseURL, 'POST', `/api/v1/compile/assets/${ontologyAsset.id}/review`, token, {
      kind, decision: 'approved', all: true,
    })
  }
  await api(baseURL, 'POST', `/api/v1/compile/assets/${ontologyAsset.id}/publish`, token, {
    change_summary: '浏览器回归发布实例',
  })

  const orgName = '浏览器回归组织'
  const org = await api(baseURL, 'POST', '/api/v1/organizations', token, { name: orgName }, [200, 201])
  const orgID = org?.data?.id || org?.id
  if (!orgID) throw new Error('创建组织返回缺少 id')

  return {
    email, password, token,
    kbID, kbName, spaceID, spaceName, schemaAssetID: schemaAsset.id,
    ontologyAssetID: ontologyAsset.id, orgID, orgName,
  }
}
