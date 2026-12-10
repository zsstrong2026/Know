-- 首轮盲投：讨论轮的第一个子轮内，所有智能体基于子轮开始前的同一份上下文快照独立发言，
-- 避免后发言者读到同轮先发言者的内容而被锚定（多智能体独立观点的前提）。
ALTER TABLE meeting_rooms
    ADD COLUMN opening_round_blind BOOLEAN NOT NULL DEFAULT FALSE;
