ALTER TABLE users
 ADD language text NOT NULL DEFAULT '' CHECK(language IN ('','de','en')),
 ADD max_mbps int NOT NULL DEFAULT 0 CHECK(max_mbps BETWEEN 0 AND 100),
 ADD mobile_mbps int NOT NULL DEFAULT 0 CHECK(mobile_mbps BETWEEN 0 AND 100),
 ADD max_height int NOT NULL DEFAULT 0 CHECK(max_height IN (0,480,720,1080,2160)),
 ADD max_transcodes int NOT NULL DEFAULT 0 CHECK(max_transcodes BETWEEN 0 AND 8),
 ADD output_codec text NOT NULL DEFAULT 'h264' CHECK(output_codec IN ('h264','hevc'));

CREATE TABLE media_issues (
 instance_id bigint NOT NULL,
 movie_id bigint NOT NULL,
 event text NOT NULL,
 path text NOT NULL,
 reason text NOT NULL,
 seen_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(instance_id,movie_id,event,path)
);
CREATE INDEX media_issues_recent ON media_issues(seen_at DESC);
