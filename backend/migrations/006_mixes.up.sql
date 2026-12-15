CREATE TABLE mixes (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 64),
 query text NOT NULL CHECK (octet_length(query) BETWEEN 1 AND 4096),
 UNIQUE(user_id,name)
);
