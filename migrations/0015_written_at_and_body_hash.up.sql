-- 0015_written_at_and_body_hash: когда файлы папки карты последний раз записаны из базы (NULL — не записывались) и
-- отпечаток тела правки у ключа запроса: sha256 действия, адреса, поля и значения; пусто — ключ записан без отпечатка,
-- тело его повтора не сверяется.
ALTER TABLE map_folders ADD COLUMN written_at TIMESTAMPTZ;
ALTER TABLE journal_requests ADD COLUMN body_hash TEXT NOT NULL DEFAULT '';
