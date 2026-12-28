-- Diagnostic records are independent of the billing ledger. No payloads or credentials.
CREATE TABLE IF NOT EXISTS user_session_turns (
 id uuid PRIMARY KEY,
 started_at timestamptz NOT NULL,
 ended_at timestamptz NOT NULL,
 user_id bigint NOT NULL,
 api_key_id bigint NOT NULL,
 group_id bigint,
 session_ref text,
 account_id bigint,
 model text NOT NULL,
 endpoint text NOT NULL,
 ip text NOT NULL,
 client text NOT NULL,
 transport text NOT NULL,
 outcome text NOT NULL,
 status integer,
 compact boolean NOT NULL,
 usage_ref text,
 dispatches jsonb NOT NULL,
 cpr boolean NOT NULL,
 gateway_id text,
 routing jsonb,
 checked_at timestamptz,
 checks smallint NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_session_turn_time ON user_session_turns (started_at DESC,id);
CREATE INDEX IF NOT EXISTS idx_session_turn_user ON user_session_turns (user_id,session_ref,started_at DESC);
CREATE INDEX IF NOT EXISTS idx_session_turn_pending ON user_session_turns (checks,started_at)
 WHERE cpr AND gateway_id IS NOT NULL AND routing IS NULL AND checks < 5;
CREATE UNIQUE INDEX IF NOT EXISTS idx_session_turn_usage ON user_session_turns (api_key_id, usage_ref)
 WHERE usage_ref IS NOT NULL;
