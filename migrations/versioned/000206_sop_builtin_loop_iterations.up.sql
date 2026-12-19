-- Migration: 000206_sop_builtin_loop_iterations
-- Description: 内置模板节点的 loop_max_iterations 统一调整为 20
--
-- 平台智能体执行器会把节点的 loop_max_iterations 作为单轮 ReAct 迭代上限；
-- 默认 3 轮会导致模型在读完输入/检索后耗尽轮次，来不及写产物与提交结果。
-- 这里对全部内置模板的每个节点统一写入 20（与新的默认值保持一致）。

UPDATE sop_templates
SET definition = jsonb_set(
      definition,
      '{nodes}',
      COALESCE((
        SELECT jsonb_agg(jsonb_set(n, '{loop_max_iterations}', '20'::jsonb, true) ORDER BY ord)
        FROM jsonb_array_elements(definition->'nodes') WITH ORDINALITY AS t(n, ord)
      ), '[]'::jsonb),
      false
    ),
    updated_at = NOW()
WHERE is_builtin = TRUE;
