package whisparr

import "testing"

func TestWebhookQueueDuringScan(t *testing.T) {
	w := Worker{state: Status{Running: true, Scan: ScanStatus{Running: true}}}
	for id := int64(1); id <= 256; id++ {
		if !w.Start(1, id, id, "Download") {
			t.Fatalf("rejected webhook %d before capacity", id)
		}
	}
	if w.Start(1, 257, 257, "Rename") || w.Scan([]int64{1}) {
		t.Fatal("accepted additional work while full")
	}
	if st := w.Status(); st.Queued != 256 || !st.Scan.Running {
		t.Fatal(st)
	}
	for i, task := range w.queue {
		if task.id != int64(i+1) || task.event != "Download" {
			t.Fatalf("queued event %d changed", i)
		}
	}
}
