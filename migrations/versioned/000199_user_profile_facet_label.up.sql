-- Migration: 000199_user_profile_facet_label
-- 自定义画像条目需要用户填写的名称；AI 采集条目的 label 留空，名称仍取自目录。
ALTER TABLE user_profile_facets
    ADD COLUMN IF NOT EXISTS label varchar(32) NOT NULL DEFAULT '';
