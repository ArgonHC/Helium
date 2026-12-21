-- Helium database schema, migration 000018: the Pen & Paper app.
--
-- Dice rolls are chat messages that carry the roll result as app data, so
-- clients draw a dice card and nobody can change the result afterwards.
-- Characters are D&D 5e character sheets of members. A table belongs to a
-- text channel and holds its figures (player characters and NPCs with
-- initiative, hit points and a place on the map), the combat state and the
-- battle map (an image with purpose 'pnp_map'). Secret rolls are seen only
-- by the member who rolled and by the game masters.

BEGIN;

ALTER TABLE messages
    ADD COLUMN app_id   text  NULL CHECK (char_length(app_id) BETWEEN 1 AND 32),
    ADD COLUMN app_data jsonb NULL,
    ADD CONSTRAINT messages_app_data_pair CHECK ((app_id IS NULL) = (app_data IS NULL));

ALTER TABLE files DROP CONSTRAINT files_purpose_check;
ALTER TABLE files ADD CONSTRAINT files_purpose_check
    CHECK (purpose IN ('attachment', 'avatar', 'link_preview', 'system', 'emoji', 'wow_media', 'sound', 'recording',
                       'server_icon', 'banner', 'pnp_map'));

CREATE TABLE pnp_characters (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    owner_id   uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    sheet      jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX pnp_characters_owner_idx ON pnp_characters (owner_id, id);

CREATE TABLE pnp_tables (
    channel_id uuid        PRIMARY KEY REFERENCES channels (id) ON DELETE CASCADE,
    state      jsonb       NOT NULL,
    -- The battle map image (also referenced in state).
    map_file_id uuid       NULL REFERENCES files (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE pnp_secret_rolls (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    channel_id uuid        NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    roll       jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX pnp_secret_rolls_channel_idx ON pnp_secret_rolls (channel_id, id DESC);

COMMIT;
