-- Migration: 000205_sop_conditional_routing (down)

ALTER TABLE sop_node_runs DROP COLUMN IF EXISTS route;
