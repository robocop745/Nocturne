package whisparr

import (
	"context"
	"errors"
	"fmt"
	"log"
	"nocturne/internal/scanner"
	"time"
)

// A single importer serializes scans and deliveries. Persist before HTTP 202,
// including while a scan owns the worker. Store no tokens or request bodies.
func (w *Worker) Accept(ctx context.Context, instance, movie, file int64, event string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if movie <= 0 || w.recovering || len(w.queue) >= 256 {
		return false
	}
	task := job{instance: instance, id: movie, file: file, event: event}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := w.DB.QueryRowContext(ctx, `INSERT INTO webhook_inbox(instance_id,movie_id,file_id,event)
 VALUES ($1,$2,$3,$4) RETURNING id`, instance, movie, file, event).Scan(&task.delivery); err != nil {
		return false
	}
	return w.schedule(task)
}

// Recover before admitting new deliveries, preserving the original order.
// A lost acknowledgement can replay an upsert or file-ID-guarded delete.
func (w *Worker) Recover(ctx context.Context) {
	w.mu.Lock()
	w.recovering = true
	w.mu.Unlock()
	for ctx.Err() == nil {
		child, cancel := context.WithTimeout(ctx, 5*time.Second)
		jobs, err := w.pending(child)
		cancel()
		if err == nil {
			w.mu.Lock()
			for _, j := range jobs {
				w.schedule(j)
			}
			w.recovering = false
			w.mu.Unlock()
			return
		}
		log.Print("webhook inbox recovery failed")
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
func (w *Worker) pending(ctx context.Context) ([]job, error) {
	rows, err := w.DB.QueryContext(ctx, "SELECT id,instance_id,movie_id,file_id,event,attempts FROM webhook_inbox WHERE NOT failed ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.delivery, &j.instance, &j.id, &j.file, &j.event, &j.attempts); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

// Move a failed delivery to the tail atomically. Use a fresh sequence
// number so a restart observes the same ordering as the live queue.
func (w *Worker) Retry(ctx context.Context, instance, movie, delivery int64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.recovering || len(w.queue) >= 256 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	task := job{instance: instance, id: movie}
	err := w.DB.QueryRowContext(ctx, `UPDATE webhook_inbox SET id=DEFAULT,attempts=0,failed=false,failed_at=NULL,failure_reason=NULL,failure_path=NULL
    WHERE id=$1 AND instance_id=$2 AND movie_id=$3 AND failed
    RETURNING id,event,file_id`, delivery, instance, movie).Scan(&task.delivery, &task.event, &task.file)
	return err == nil && w.schedule(task)
}

var errFilePending = errors.New("movie file not confirmed")

func failureDetails(err error) (reason, path string) {
	var failure scanner.Failure
	var status responseError
	switch {
	case errors.Is(err, errFilePending):
		return "file_pending", ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", ""
	case errors.As(err, &failure):
		return failure.Reason, displayPath(failure.Path)
	case errors.As(err, &status):
		return fmt.Sprintf("http_%d", status), ""
	default:
		return "upstream", ""
	}
}

func retryDelivery(err error) bool {
	var code responseError
	if errors.As(err, &code) {
		return code >= 500 || code == 429 || code == 408
	}
	var f scanner.Failure
	if errors.As(err, &f) {
		return f.Reason == "read" || f.Reason == "missing"
	}
	return err != nil
}

// Keep the head of the queue until its outcome is durable. A later delete or
// replacement must never overtake a retry for the same movie.
func (w *Worker) acknowledge(j *job, failure error) bool {
	j.attempts++
	retry := j.attempts < 4 && (retryDelivery(failure) ||
		(j.event == "Download" && errors.Is(failure, responseError(404))))
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var err error
		if failure == nil {
			_, err = w.DB.ExecContext(ctx, "DELETE FROM webhook_inbox WHERE id=$1", j.delivery)
		} else {
			reason, path := failureDetails(failure)
			// Terminal diagnostics live with the delivery, even if the
			// process crashes immediately after committing the outcome.
			_, err = w.DB.ExecContext(ctx, `UPDATE webhook_inbox SET attempts=$2,failed=$3,
              failure_reason=$4,failure_path=$5,failed_at=CASE WHEN $3 THEN now() END WHERE id=$1`,
				j.delivery, j.attempts, !retry, reason, path)
		}
		cancel()
		if err == nil {
			break
		}
		log.Printf("webhook acknowledgement pending id=%d", j.delivery)
		time.Sleep(3 * time.Second)
	}
	if retry {
		time.Sleep(time.Second << (j.attempts - 1))
	}
	return retry
}
