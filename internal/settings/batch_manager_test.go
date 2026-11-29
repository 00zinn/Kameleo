package settings

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kameleo/internal/formats"
)

func TestBatchSessionMixedFilesGroupApplyAndRun(t *testing.T) {
	formats.SetActiveEdition(formats.EditionPro)
	defer formats.SetActiveEdition(formats.EditionLite)

	bs := &BatchSession{
		subs: make(map[chan BatchSnapshot]struct{}),
	}

	tmp := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 80, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 80; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 160, B: 220, A: 255})
		}
	}

	img1 := filepath.Join(tmp, "a.png")
	f1, err := os.Create(img1)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f1, img)
	_ = f1.Close()

	srt1 := filepath.Join(tmp, "sub.srt")
	_ = os.WriteFile(srt1, []byte("1\r\n00:00:01,000 --> 00:00:02,500\r\nXin chào Batch UI!\r\n"), 0644)

	unknown1 := filepath.Join(tmp, "readme.unknownext")
	_ = os.WriteFile(unknown1, []byte("x"), 0644)

	added := bs.AddFiles([]string{img1, srt1, unknown1}, false)
	if added != 3 {
		t.Fatalf("expected 3 items added, got %d", added)
	}

	// Apply group target for all images -> bmp, and subtitle -> vtt
	bs.ApplyGroupTarget("image", "bmp")
	bs.ApplyGroupTarget("subtitle", "vtt")

	snap := bs.Snapshot()
	if snap.Total != 2 {
		t.Fatalf("expected 2 runnable items (excluding unsupported), got %d", snap.Total)
	}
	if len(snap.GroupShortcuts) != 2 {
		t.Fatalf("expected 2 group shortcuts (image + subtitle), got %d", len(snap.GroupShortcuts))
	}

	sub := bs.Subscribe()
	defer bs.Unsubscribe(sub)

	if !bs.StartRun() {
		t.Fatalf("StartRun returned false")
	}

	deadline := time.After(25 * time.Second)
	for {
		select {
		case s := <-sub:
			if !s.Running && s.Completed == 2 {
				if s.Succeeded != 2 || s.Failed != 0 {
					t.Fatalf("expected 2 succeeded and 0 failed, got %+v", s)
				}
				if s.TraceID == "" || s.ElapsedMs < 1 || s.WorkerLimit < 2 {
					t.Fatalf("expected valid TraceID/ElapsedMs/WorkerLimit telemetry, got %+v", s)
				}
				for _, it := range s.Items {
					if it.Status == "done" && (it.SpanID == "" || it.DurationMs < 1) {
						t.Fatalf("expected valid SpanID & DurationMs on completed item: %+v", it)
					}
				}
				return
			}
		case <-deadline:
			t.Fatalf("batch run timed out; last snapshot: %+v", bs.Snapshot())
		}
	}
}
