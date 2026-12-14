ALTER TABLE users ADD COLUMN enabled boolean NOT NULL DEFAULT true,
 ADD COLUMN totp_counter bigint NOT NULL DEFAULT -1;
ALTER TABLE sessions ADD COLUMN session_id bigserial UNIQUE,
 ADD COLUMN agent text NOT NULL DEFAULT '',
 ADD COLUMN last_seen timestamptz NOT NULL DEFAULT now(),
 ADD COLUMN pending_secret bytea,
 ADD COLUMN pending_until timestamptz;
CREATE TABLE recovery_codes (
 user_id bigint REFERENCES users ON DELETE CASCADE,
 digest bytea CHECK(octet_length(digest)=32),
 PRIMARY KEY(user_id,digest)
);
