-- 内置模板节点的 loop_max_iterations 统一调整为 20。
-- 口径见 versioned/000206_sop_builtin_loop_iterations.up.sql。

UPDATE sop_templates
SET definition = json_set(
      definition,
      '$.nodes',
      json((
        SELECT json_group_array(json(json_set(je.value, '$.loop_max_iterations', 20)))
        FROM json_each(definition, '$.nodes') AS je
      ))
    ),
    updated_at = CURRENT_TIMESTAMP
WHERE is_builtin = 1;
