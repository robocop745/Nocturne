-- Store terminal diagnostics and their retry identity in the same row.
ALTER TABLE webhook_inbox ADD COLUMN failure_reason text,
 ADD COLUMN failure_path text, ADD COLUMN failed_at timestamptz;
CREATE INDEX failed_deliveries ON webhook_inbox(failed_at DESC,id DESC) WHERE failed;

-- Recover legacy failures even if the separate issue write was interrupted.
WITH latest AS (
 SELECT DISTINCT ON (instance_id,movie_id,event) instance_id,movie_id,event,reason,path,seen_at
 FROM media_issues WHERE event IN ('Download','Rename','MovieFileDelete') AND reason <> 'queue'
 ORDER BY instance_id,movie_id,event,seen_at DESC
)
UPDATE webhook_inbox w SET failure_reason=i.reason,failure_path=i.path,failed_at=i.seen_at
 FROM latest i WHERE (i.instance_id,i.movie_id,i.event)=(w.instance_id,w.movie_id,w.event) AND w.failed;
UPDATE webhook_inbox SET failed_at=received_at,failure_reason='upstream' WHERE failed AND failed_at IS NULL;
DELETE FROM media_issues i USING webhook_inbox w
 WHERE w.failed AND (i.instance_id,i.movie_id,i.event,i.path,i.seen_at)=
 (w.instance_id,w.movie_id,w.event,w.failure_path,w.failed_at);
