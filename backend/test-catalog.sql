-- Run with psql -v ON_ERROR_STOP=1 against a disposable migrated database.
-- The transaction rolls back but consumes sequences and takes write locks.
BEGIN;
SET LOCAL statement_timeout='120s';
INSERT INTO users(username,password_hash) VALUES ('phase8-fixture','!') RETURNING id AS uid \gset
INSERT INTO scenes(title,path,manual)
SELECT 'fixture','/media/perftest/'||n,true FROM generate_series(1,10000) n;
INSERT INTO tags(name,source,external_id)
SELECT 'phase8-'||n,'stashdb','phase8-'||n FROM generate_series(1,900) n;
INSERT INTO scene_tags(scene_id,tag_id)
SELECT s.id,t.id FROM scenes s CROSS JOIN generate_series(1,30) n
 JOIN tags t ON true WHERE s.path LIKE '/media/perftest/%'
 AND t.external_id='phase8-'||((s.id+n)%900+1);
ANALYZE scene_tags;
ANALYZE scenes;
ANALYZE tags;
SET LOCAL statement_timeout='15s';
\timing on
SELECT count(*) AS facets,sum(hits) AS assignments FROM (
 SELECT t.id,count(*) AS hits FROM tags t JOIN effective_tags x ON x.tag_id=t.id
 WHERE (t.owner_id IS NULL OR t.owner_id=:uid) AND x.scene_id IN (SELECT scene_id FROM visible_ids(:uid)) GROUP BY t.id
) f;
INSERT INTO user_tag_rules(user_id,tag_id,policy) SELECT :uid,id,'deny' FROM tags WHERE external_id='phase8-1';
SELECT count(*) AS visible_after_deny FROM visible_ids(:uid);
SELECT count(*) AS mismatches FROM scenes s WHERE visible_scene(:uid,s.id) IS DISTINCT FROM (s.id IN (SELECT scene_id FROM visible_ids(:uid))) \gset
SELECT 1 / CASE WHEN :mismatches=0 THEN 1 ELSE 0 END AS consistent;
ROLLBACK;
