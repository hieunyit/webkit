-- +goose Up
CREATE TABLE core.notifications (
    id             uuid PRIMARY KEY,
    user_id        uuid NOT NULL,
    type           text NOT NULL,
    title          jsonb NOT NULL DEFAULT '{}',
    body           jsonb NOT NULL DEFAULT '{}',
    link           text NOT NULL DEFAULT '',
    data           jsonb NOT NULL DEFAULT '{}',
    is_read        bool NOT NULL DEFAULT false,
    read_at        timestamptz,
    digest_sent_at timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notifications_user_list ON core.notifications (user_id, created_at DESC, id DESC);
CREATE INDEX notifications_user_unread ON core.notifications (user_id, created_at DESC) WHERE is_read = false;
CREATE INDEX notifications_created ON core.notifications (created_at);

CREATE TABLE core.notification_preferences (
    user_id           uuid NOT NULL,
    notification_type text NOT NULL,
    in_app            bool NOT NULL DEFAULT true,
    email             bool NOT NULL DEFAULT false,
    digest            bool NOT NULL DEFAULT false,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, notification_type)
);

CREATE TABLE core.email_templates (
    code       text NOT NULL,
    locale     text NOT NULL,
    subject    text NOT NULL,
    body_text  text NOT NULL,
    body_html  text NOT NULL DEFAULT '',
    version    bigint NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (code, locale)
);

-- +goose Down
DROP TABLE IF EXISTS core.email_templates;
DROP TABLE IF EXISTS core.notification_preferences;
DROP TABLE IF EXISTS core.notifications;
