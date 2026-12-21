-- Helium database schema, migration 000018: server icon and dashboard
-- banners.
--
-- Administrators can replace the Helium logo with their own server icon
-- (one file with purpose 'server_icon', referenced by the internal setting
-- server.icon_file_id) and show one or more banners on the dashboard (files
-- with purpose 'banner'). Several banners are shown as a slider in the
-- order of their position.

BEGIN;

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media', 'sound', 'recording',
                       'server_icon', 'banner'));

CREATE TABLE dashboard_banners (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    file_id    uuid        NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    -- Optional caption shown on the banner.
    title      text        NULL CHECK (char_length(title) BETWEEN 1 AND 80),
    body       text        NULL CHECK (char_length(body) BETWEEN 1 AND 200),
    -- Optional link: an http(s) URL or a path inside the app ("/events").
    link_url   text        NULL CHECK (char_length(link_url) BETWEEN 1 AND 2048),
    position   integer     NOT NULL DEFAULT 0,
    created_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX dashboard_banners_position_idx ON dashboard_banners (position, id);

COMMIT;
