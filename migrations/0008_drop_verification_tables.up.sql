-- infra-handoff: таблицы password_resets и email_verifications удаляются — перед выкаткой проверить на установке, что они пусты; пустая outbox_verification кита остаётся
-- Подтверждения адреса и сброса пароля по почте в сервисе нет: ссылки в таблицах пропадают вместе с ними.
DROP TABLE password_resets;
DROP TABLE email_verifications;
