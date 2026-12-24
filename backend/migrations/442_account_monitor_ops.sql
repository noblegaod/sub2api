-- One event per ops error, never one per upstream attempt. No raw payloads.
CREATE TABLE account_monitor_control (
    singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
    cursor_id bigint NOT NULL DEFAULT 0,
    synced_at timestamptz,
    revision bigint NOT NULL DEFAULT 0,
    policy jsonb NOT NULL DEFAULT '{}'
);
INSERT INTO account_monitor_control DEFAULT VALUES;
CREATE TABLE account_monitor_503 (
    error_id bigint PRIMARY KEY,
    occurred_at timestamptz NOT NULL,
    account_id bigint NOT NULL,
    user_id bigint, api_key_id bigint, model text, proxy_id bigint,
    request_id text, body_bytes bigint, key_limit int, gateway_in_flight int, duration_ms int,
    status int, attempts int, overloaded boolean NOT NULL, outcome text NOT NULL
);
CREATE INDEX account_monitor_503_time ON account_monitor_503(occurred_at DESC);
CREATE INDEX account_monitor_503_account ON account_monitor_503(account_id,occurred_at DESC);
CREATE TABLE account_monitor_daily (
    day date NOT NULL, account_id bigint NOT NULL, total bigint NOT NULL,
    overloaded bigint NOT NULL, recovered bigint NOT NULL, failed bigint NOT NULL,
    PRIMARY KEY(day,account_id)
);

-- A short-lived overlay, not a change to the operator's account settings.
CREATE TABLE account_monitor_guard (
    account_id bigint PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    plan_id bigint NOT NULL REFERENCES scheduled_test_plans(id) ON DELETE CASCADE,
    phase text NOT NULL, cap int, until_at timestamptz NOT NULL,
    changed_at timestamptz NOT NULL, last_test timestamptz, last_round bigint NOT NULL
);
CREATE TABLE account_monitor_actions (
    id bigserial PRIMARY KEY, created_at timestamptz NOT NULL DEFAULT now(),
    account_id bigint, plan_id bigint, phase text NOT NULL, reason text NOT NULL
);
CREATE INDEX account_monitor_actions_time ON account_monitor_actions(created_at);


CREATE TABLE account_monitor_jobs (
    plan_id bigint PRIMARY KEY REFERENCES scheduled_test_plans(id) ON DELETE CASCADE,
    source text NOT NULL, queued_at timestamptz NOT NULL DEFAULT now(), dispatched_at timestamptz
);
CREATE TABLE account_monitor_history (
    result_id bigint PRIMARY KEY, plan_id bigint NOT NULL, account_id bigint NOT NULL,
    observed_at timestamptz NOT NULL, state text NOT NULL, passed int NOT NULL, total int NOT NULL
);
CREATE INDEX account_monitor_history_time ON account_monitor_history(observed_at);
CREATE INDEX account_monitor_history_account ON account_monitor_history(account_id,plan_id,observed_at DESC);
ALTER TABLE account_monitor_control ADD COLUMN history_at timestamptz;

CREATE TABLE account_monitor_reports (
    day date PRIMARY KEY, status text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
