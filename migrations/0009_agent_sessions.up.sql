-- 0009_agent_sessions: метка входа агента у сессии домена auth.
-- Сессии ведёт authnkit/session (источник в cmd/migrate накатывается раньше): метка живёт, пока жива сессия, —
-- строку удаляет вместе с сессией очистка кита.
CREATE TABLE agent_sessions (
    session_id  UUID         PRIMARY KEY REFERENCES authn_sessions (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
