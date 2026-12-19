-- Migration: 000206_sop_builtin_loop_iterations (down)
-- 内置模板节点的 loop_max_iterations 回退为旧默认值 3。

UPDATE sop_templates
SET definition = jsonb_set(
      definition,
      '{nodes}',
      COALESCE((
        SELECT jsonb_agg(jsonb_set(n, '{loop_max_iterations}', '3'::jsonb, true) ORDER BY ord)
        FROM jsonb_array_elements(definition->'nodes') WITH ORDINALITY AS t(n, ord)
      ), '[]'::jsonb),
      false
    ),
    updated_at = NOW()
WHERE is_builtin = TRUE;
