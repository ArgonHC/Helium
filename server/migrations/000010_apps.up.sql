-- Helium database schema, migration 000010: apps.
--
-- Apps are optional features bundled with the server binary. Installing an
-- app adds a row to "apps" (with its settings) and grants its permissions
-- to roles in "app_grants"; uninstalling deletes the row and every table
-- row the app owns. The tables of all bundled apps exist whether or not the
-- app is installed.
--
-- Raid Voices: raid roles (raid leader, tank, healer ...) per voice channel
-- and member. role_key refers to a role in the app's settings.

BEGIN;

CREATE TABLE apps (
    id           text        PRIMARY KEY CHECK (id ~ '^[a-z][a-z0-9-]{1,31}$'),
    enabled      boolean     NOT NULL DEFAULT true,
    settings     jsonb       NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(settings) = 'object'),
    installed_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    installed_at timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE app_grants (
    app_id     text NOT NULL REFERENCES apps (id) ON DELETE CASCADE,
    permission text NOT NULL CHECK (permission ~ '^[a-z][a-z_]{1,31}$'),
    role_id    uuid NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    PRIMARY KEY (app_id, permission, role_id)
);

CREATE TABLE raid_role_assignments (
    channel_id  uuid        NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role_key    text        NOT NULL CHECK (role_key ~ '^[a-z0-9][a-z0-9-]{0,23}$'),
    assigned_by uuid        NULL REFERENCES users (id) ON DELETE SET NULL,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, user_id)
);

COMMIT;
