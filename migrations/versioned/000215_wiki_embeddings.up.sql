-- P4-A：Wiki 页面独立向量索引（方案 B，见 docs/design/wiki-vector-index-adr.md）。
CREATE TABLE IF NOT EXISTS wiki_page_embeddings (
    id                varchar(80)   NOT NULL,
    tenant_id         bigint        NOT NULL,
    knowledge_base_id varchar(36)   NOT NULL,
    page_id           varchar(36)   NOT NULL,
    slug              varchar(255)  NOT NULL DEFAULT '',
    page_version      integer       NOT NULL DEFAULT 0,
    chunk_index       integer       NOT NULL DEFAULT 0,
    content           text          NOT NULL DEFAULT '',
    content_hash      varchar(64)   NOT NULL DEFAULT '',
    model_id          varchar(128)  NOT NULL DEFAULT '',
    dims              integer       NOT NULL DEFAULT 0,
    status            varchar(16)   NOT NULL DEFAULT 'pending',
    error             text          NOT NULL DEFAULT '',
    vector            bytea,
    created_at        timestamptz   NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        timestamptz   NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id)
);

CREATE INDEX IF NOT EXISTS idx_wiki_emb_kb_model
    ON wiki_page_embeddings (knowledge_base_id, model_id, dims);
CREATE INDEX IF NOT EXISTS idx_wiki_emb_page
    ON wiki_page_embeddings (tenant_id, page_id);
CREATE INDEX IF NOT EXISTS idx_wiki_emb_status
    ON wiki_page_embeddings (knowledge_base_id, status);

-- 有 pgvector 时同步写入 halfvec 列供数据库内排序；没有 pgvector 时由应用层按 blob 计算余弦相似度。
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector') THEN
        ALTER TABLE wiki_page_embeddings ADD COLUMN IF NOT EXISTS embedding halfvec;
        CREATE INDEX IF NOT EXISTS idx_wiki_emb_pgvec
            ON wiki_page_embeddings (knowledge_base_id, model_id, dims);
    END IF;
END $$;
