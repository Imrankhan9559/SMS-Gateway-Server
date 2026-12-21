-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS `web_credentials` (
    `user_id` varchar(32) NOT NULL,
    `api_password` varchar(64) NOT NULL,
    `webhook_token` varchar(64) NOT NULL,
    `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`user_id`),
    UNIQUE KEY `unq_web_credentials_webhook_token` (`webhook_token`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS `web_sessions` (
    `id` bigint unsigned NOT NULL AUTO_INCREMENT,
    `user_id` varchar(32) NOT NULL,
    `token_hash` char(64) NOT NULL,
    `expires_at` datetime(3) NOT NULL,
    `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`id`),
    UNIQUE KEY `unq_web_sessions_token_hash` (`token_hash`),
    KEY `idx_web_sessions_user_id` (`user_id`),
    KEY `idx_web_sessions_expires_at` (`expires_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS `incoming_messages` (
    `id` bigint unsigned NOT NULL AUTO_INCREMENT,
    `user_id` varchar(32) NOT NULL,
    `device_id` varchar(32) NOT NULL DEFAULT '',
    `ext_id` varchar(64) NOT NULL,
    `sender` varchar(64) NOT NULL DEFAULT '',
    `recipient` varchar(64) NULL,
    `message` text NOT NULL,
    `sim_number` tinyint unsigned NULL,
    `received_at` datetime(3) NOT NULL,
    `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`id`),
    UNIQUE KEY `unq_incoming_messages_user_device_ext` (`user_id`, `device_id`, `ext_id`),
    KEY `idx_incoming_messages_user_received` (`user_id`, `received_at`),
    KEY `idx_incoming_messages_user_device` (`user_id`, `device_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS `incoming_messages`;
-- +goose StatementEnd
-- +goose StatementBegin
DROP TABLE IF EXISTS `web_sessions`;
-- +goose StatementEnd
-- +goose StatementBegin
DROP TABLE IF EXISTS `web_credentials`;
-- +goose StatementEnd
