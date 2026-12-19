-- Migration: 000203_sop_periodic_builtin_template (down)

DELETE FROM sop_templates WHERE id = 'b0000000-0000-4000-8000-000000000003';
