-- 内置模板节点的 loop_max_iterations 回退为旧默认值 3。

UPDATE sop_templates
SET definition = json_set(
      definition,
      '$.nodes',
      json((
        SELECT json_group_array(json(json_set(je.value, '$.loop_max_iterations', 3)))
        FROM json_each(definition, '$.nodes') AS je
      ))
    ),
    updated_at = CURRENT_TIMESTAMP
WHERE is_builtin = 1;
