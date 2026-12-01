-- Таблицы возвращаются пустыми, в форме после 0007: удалённые ссылки не восстанавливаются.
CREATE TABLE password_resets (
    id           UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   TEXT         NOT NULL,
    expires_at   TIMESTAMPTZ  NOT NULL,
    used_at      TIMESTAMPTZ,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    sent_at      TIMESTAMPTZ,
    user_version INT
);
CREATE INDEX        password_resets_user_id_idx    ON password_resets (user_id);
CREATE UNIQUE INDEX password_resets_token_hash_idx ON password_resets (token_hash);

CREATE TABLE email_verifications (
    id          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT         NOT NULL,
    expires_at  TIMESTAMPTZ  NOT NULL,
    used_at     TIMESTAMPTZ,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    sent_at     TIMESTAMPTZ
);
CREATE UNIQUE INDEX email_verifications_token_hash_idx ON email_verifications (token_hash);
CREATE UNIQUE INDEX email_verifications_pending_user_idx
    ON email_verifications (user_id)
    WHERE used_at IS NULL;
