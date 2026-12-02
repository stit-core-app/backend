-- 0014_journal_items: значения элементов правок журнала и ключи запросов правок. Пустой items у правки — её элементы
-- только в файле правок журнала (journals.source). Ключ запроса — у последней правки запроса и уходит вместе с ней.
ALTER TABLE journal_changes ADD COLUMN items JSONB NOT NULL DEFAULT '[]';

CREATE TABLE journal_requests (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    journal_id UUID NOT NULL,
    request_id UUID NOT NULL,
    n          INT  NOT NULL,
    CONSTRAINT journal_requests_key UNIQUE (journal_id, request_id),
    CONSTRAINT journal_requests_change FOREIGN KEY (journal_id, n)
        REFERENCES journal_changes (journal_id, n) ON DELETE CASCADE
);
