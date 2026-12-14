CREATE TABLE users (
 id bigserial PRIMARY KEY,
 username text NOT NULL CHECK (length(btrim(username)) BETWEEN 1 AND 64),
 password_hash text NOT NULL,
 role text NOT NULL DEFAULT 'user' CHECK (role IN ('admin','user')),
 totp_secret bytea,
 whitelist_enabled boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_name ON users(lower(username));
CREATE TABLE sessions (
 digest bytea PRIMARY KEY CHECK (octet_length(digest)=32),
 user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
 expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE INDEX sessions_expiry ON sessions(expires_at);
CREATE TABLE whisparr_instances (
 id bigserial PRIMARY KEY, url text UNIQUE NOT NULL,
 api_key_encrypted bytea NOT NULL CHECK (octet_length(api_key_encrypted)>29)
);
CREATE TABLE studios (
 id bigserial PRIMARY KEY, name text NOT NULL, stash_id uuid UNIQUE
);
CREATE TABLE performers (
 id bigserial PRIMARY KEY, name text NOT NULL, stash_id uuid UNIQUE
);
CREATE INDEX performers_name ON performers(lower(name));
CREATE INDEX studios_name ON studios(lower(name));
CREATE TABLE scenes (
 id bigserial PRIMARY KEY,
 instance_id bigint NOT NULL REFERENCES whisparr_instances ON DELETE CASCADE,
 whisparr_id bigint NOT NULL, stash_id uuid, title text NOT NULL, path text NOT NULL,
 duration_seconds numeric(12,3) CHECK(duration_seconds>=0),
 width int CHECK(width>0), height int CHECK(height>0),
 video_codec text, audio_codec text, release_date date,
 studio_id bigint REFERENCES studios ON DELETE SET NULL,
 has_pictures boolean NOT NULL DEFAULT false,
 UNIQUE(instance_id,whisparr_id), UNIQUE(instance_id,path)
);
CREATE INDEX scenes_studio ON scenes(studio_id);
CREATE INDEX scenes_stash ON scenes(stash_id);
CREATE INDEX scenes_release ON scenes(release_date DESC,id);
CREATE INDEX scenes_gallery ON scenes(id) WHERE has_pictures;
CREATE TABLE tags (
 id bigserial PRIMARY KEY, name text NOT NULL,
 source text NOT NULL CHECK (source IN ('stashdb','whisparr','custom')),
 instance_id bigint REFERENCES whisparr_instances ON DELETE CASCADE,
 owner_id bigint REFERENCES users ON DELETE CASCADE,
 external_id text,
 CHECK ((source='custom')=(owner_id IS NOT NULL)),
 CHECK ((source='whisparr')=(instance_id IS NOT NULL)),
 CHECK ((source='custom')=(external_id IS NULL))
);
CREATE UNIQUE INDEX tags_external ON tags(source,instance_id,external_id) NULLS NOT DISTINCT WHERE external_id IS NOT NULL;
CREATE UNIQUE INDEX tags_personal ON tags(owner_id,lower(name)) WHERE owner_id IS NOT NULL;
CREATE TABLE scene_performers (
 scene_id bigint REFERENCES scenes ON DELETE CASCADE,
 performer_id bigint REFERENCES performers ON DELETE CASCADE,
 PRIMARY KEY(scene_id,performer_id)
);
CREATE INDEX performer_scenes ON scene_performers(performer_id,scene_id);
CREATE TABLE scene_tags (
 scene_id bigint REFERENCES scenes ON DELETE CASCADE,
 tag_id bigint REFERENCES tags ON DELETE CASCADE,
 PRIMARY KEY(scene_id,tag_id)
);
CREATE INDEX tag_scenes ON scene_tags(tag_id,scene_id);
CREATE TABLE user_tag_rules (
 user_id bigint REFERENCES users ON DELETE CASCADE,
 tag_id bigint REFERENCES tags ON DELETE CASCADE,
 policy text NOT NULL CHECK(policy IN ('allow','deny')),
 PRIMARY KEY(user_id,tag_id)
);
CREATE INDEX rules_tag ON user_tag_rules(tag_id);
CREATE TABLE picture_sets (
 id bigserial PRIMARY KEY, scene_id bigint NOT NULL REFERENCES scenes ON DELETE CASCADE,
 directory text NOT NULL, UNIQUE(scene_id,directory)
);
CREATE TABLE pictures (
 id bigserial PRIMARY KEY, set_id bigint NOT NULL REFERENCES picture_sets ON DELETE CASCADE,
 path text NOT NULL, width int NOT NULL CHECK(width>0), height int NOT NULL CHECK(height>0),
 thumbnail_webp_path text, UNIQUE(set_id,path)
);
CREATE TABLE user_scene_interactions (
 user_id bigint REFERENCES users ON DELETE CASCADE,
 scene_id bigint REFERENCES scenes ON DELETE CASCADE,
 progress_seconds numeric(12,3) NOT NULL DEFAULT 0 CHECK(progress_seconds>=0),
 watch_count int NOT NULL DEFAULT 0 CHECK(watch_count>=0),
 favorite boolean NOT NULL DEFAULT false, rating smallint CHECK(rating BETWEEN 1 AND 5),
 updated_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(user_id,scene_id)
);
CREATE INDEX interactions_scene ON user_scene_interactions(scene_id);
CREATE INDEX resume_watching ON user_scene_interactions(user_id,updated_at DESC) WHERE progress_seconds>0;
