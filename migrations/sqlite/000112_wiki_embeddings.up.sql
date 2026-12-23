-- P4-A：Wiki 页面独立向量索引，口径见 versioned/000215_wiki_embeddings.up.sql。
CREATE TABLE IF NOT EXISTS wiki_page_embeddings (
    id                VARCHAR(80)  NOT NULL PRIMARY KEY,
    tenant_id         INTEGER      NOT NULL,
    knowledge_base_id VARCHAR(36)  NOT NULL,
    page_id           VARCHAR(36)  NOT NULL,
    slug              VARCHAR(255) NOT NULL DEFAULT '',
    page_version      INTEGER      NOT NULL DEFAULT 0,
    chunk_index       INTEGER      NOT NULL DEFAULT 0,
    content           TEXT         NOT NULL DEFAULT '',
    content_hash      VARCHAR(64)  NOT NULL DEFAULT '',
    model_id          VARCHAR(128) NOT NULL DEFAULT '',
    dims              INTEGER      NOT NULL DEFAULT 0,
    status            VARCHAR(16)  NOT NULL DEFAULT 'pending',
    error             TEXT         NOT NULL DEFAULT '',
    vector            BLOB,
    created_at        DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_wiki_emb_kb_model
    ON wiki_page_embeddings (knowledge_base_id, model_id, dims);
CREATE INDEX IF NOT EXISTS idx_wiki_emb_page
    ON wiki_page_embeddings (tenant_id, page_id);
CREATE INDEX IF NOT EXISTS idx_wiki_emb_status
    ON wiki_page_embeddings (knowledge_base_id, status);
