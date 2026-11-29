package settings

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kameleo/assets"
	"kameleo/internal/config"
	"kameleo/internal/converter"
	"kameleo/internal/formats"
	"kameleo/internal/logger"
	"kameleo/internal/notify"
	"kameleo/internal/winreg"
)

type TargetChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type BatchItem struct {
	ID           string         `json:"id"`
	SpanID       string         `json:"span_id"`
	InputPath    string         `json:"input_path"`
	Name         string         `json:"name"`
	SizeBytes    int64          `json:"size_bytes"`
	Ext          string         `json:"ext"`
	GroupKey     string         `json:"group_key"`   // "video", "audio", "image", "pdf", "document", "subtitle", "unsupported"
	GroupLabel   string         `json:"group_label"` // Vietnamese label
	Targets      []TargetChoice `json:"targets"`
	SelectedTo   string         `json:"selected_to"`
	Status       string         `json:"status"` // "pending", "running", "done", "error", "unsupported"
	OffsetMs     int64          `json:"offset_ms"`
	DurationMs   int64          `json:"duration_ms"`
	OutputPath   string         `json:"output_path,omitempty"`
	OutputName   string         `json:"output_name,omitempty"`
	ErrorMsg     string         `json:"error_msg,omitempty"`
	IsTempStaged bool           `json:"-"`
	startedAt    time.Time
}

type GroupQuickOption struct {
	GroupKey   string         `json:"group_key"`
	GroupLabel string         `json:"group_label"`
	Count      int            `json:"count"`
	Targets    []TargetChoice `json:"targets"`
}

type BatchSnapshot struct {
	TraceID        string             `json:"trace_id"`
	Edition        string             `json:"edition"`
	IsPro          bool               `json:"is_pro"`
	Running        bool               `json:"running"`
	WorkerLimit    int                `json:"worker_limit"`
	ActiveWorkers  int                `json:"active_workers"`
	Total          int                `json:"total"`
	Completed      int                `json:"completed"`
	Succeeded      int                `json:"succeeded"`
	Failed         int                `json:"failed"`
	ElapsedMs      int64              `json:"elapsed_ms"`
	PrimaryOutDir  string             `json:"primary_out_dir"`
	Items          []BatchItem        `json:"items"`
	GroupShortcuts []GroupQuickOption `json:"group_shortcuts"`
}

type BatchSession struct {
	mu          sync.Mutex
	traceID     string
	items       []BatchItem
	running     bool
	batchStart  time.Time
	lastElapsed int64
	nextID      uint64
	stagingDirs []string
	subs        map[chan BatchSnapshot]struct{}
}

func newTraceID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "trc_" + hex.EncodeToString(b)
}

var globalBatch = &BatchSession{
	traceID: newTraceID(),
	subs:    make(map[chan BatchSnapshot]struct{}),
}

func defaultWorkerPoolLimit() int {
	w := runtime.NumCPU() / 2
	if w < 2 {
		w = 2
	}
	if w > 4 {
		w = 4
	}
	return w
}

// GetBatchSession returns the singleton BatchSession managed by the System Tray process.
func GetBatchSession() *BatchSession {
	return globalBatch
}

func (b *BatchSession) IsRunning() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running
}

func mapCategoryGroup(cat formats.Category) (key, label string) {
	switch cat {
	case formats.CatVideo:
		return "video", "VIDEO"
	case formats.CatAudio:
		return "audio", "AUDIO"
	case formats.CatImage:
		return "image", "IMAGE"
	case formats.CatPDF:
		return "pdf", "PDF"
	case formats.CatDocText, formats.CatDocSheet, formats.CatDocSlide:
		return "document", "DOC"
	case formats.CatSubtitle:
		return "subtitle", "SUB"
	default:
		return "unsupported", "UNSUPPORTED"
	}
}

func buildChoicesForSpec(spec formats.ExtSpec, cfg config.AppConfig) []TargetChoice {
	var out []TargetChoice
	for _, t := range spec.Primary {
		if t.To == "pdf_merge" {
			continue
		}
		out = append(out, TargetChoice{Value: t.To, Label: t.Label})
	}
	for _, cp := range cfg.PresetsForCategory(string(spec.Category)) {
		out = append(out, TargetChoice{
			Value: "preset:" + cp.Name,
			Label: "★ " + cp.Name,
		})
	}
	for _, m := range spec.More {
		out = append(out, TargetChoice{Value: m.To, Label: m.Label})
	}
	return out
}

func activeEditionSpecLookup(ext string) (formats.ExtSpec, bool) {
	ext = strings.ToLower(strings.TrimSpace(ext))
	for _, s := range formats.AllSpecs() {
		if s.Ext == ext {
			return s, true
		}
	}
	return formats.ExtSpec{}, false
}

// AddFiles appends files into the active batch list (deduplicating already-queued pending paths).
func (b *BatchSession) AddFiles(paths []string, isTempStaged bool) int {
	b.mu.Lock()
	if len(b.items) == 0 && b.traceID == "" {
		b.traceID = newTraceID()
	}
	cfg := config.Load()
	existing := make(map[string]bool, len(b.items))
	for _, it := range b.items {
		if it.Status == "pending" || it.Status == "running" {
			existing[strings.ToLower(filepath.Clean(it.InputPath))] = true
		}
	}

	added := 0
	for _, rawP := range paths {
		p := strings.TrimSpace(rawP)
		if p == "" {
			continue
		}
		absP, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		st, err := os.Stat(absP)
		if err != nil || st.IsDir() {
			continue
		}
		cleanKey := strings.ToLower(filepath.Clean(absP))
		if existing[cleanKey] {
			continue
		}
		existing[cleanKey] = true

		ext := strings.ToLower(filepath.Ext(absP))
		seq := atomic.AddUint64(&b.nextID, 1)
		id := fmt.Sprintf("item_%d", seq)
		spanID := fmt.Sprintf("sp_%03d", seq)

		spec, ok := activeEditionSpecLookup(ext)
		if !ok {
			b.items = append(b.items, BatchItem{
				ID:           id,
				SpanID:       spanID,
				InputPath:    absP,
				Name:         filepath.Base(absP),
				SizeBytes:    st.Size(),
				Ext:          ext,
				GroupKey:     "unsupported",
				GroupLabel:   "UNSUPPORTED",
				Targets:      nil,
				Status:       "unsupported",
				ErrorMsg:     fmt.Sprintf("Đuôi %s chưa hỗ trợ trên phiên bản hiện tại", ext),
				IsTempStaged: isTempStaged,
			})
			added++
			continue
		}

		gKey, gLabel := mapCategoryGroup(spec.Category)
		choices := buildChoicesForSpec(spec, cfg)
		defaultTo := ""
		if len(choices) > 0 {
			defaultTo = choices[0].Value
		}

		b.items = append(b.items, BatchItem{
			ID:           id,
			SpanID:       spanID,
			InputPath:    absP,
			Name:         filepath.Base(absP),
			SizeBytes:    st.Size(),
			Ext:          ext,
			GroupKey:     gKey,
			GroupLabel:   gLabel,
			Targets:      choices,
			SelectedTo:   defaultTo,
			Status:       "pending",
			IsTempStaged: isTempStaged,
		})
		added++
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()

	if added > 0 {
		b.broadcast(snap)
	}
	return added
}

func (b *BatchSession) RegisterStagingDir(dir string) {
	b.mu.Lock()
	b.stagingDirs = append(b.stagingDirs, dir)
	b.mu.Unlock()
}

func (b *BatchSession) CleanupStaging() {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		return
	}
	dirs := append([]string(nil), b.stagingDirs...)
	b.stagingDirs = nil
	b.items = nil
	b.lastElapsed = 0
	b.mu.Unlock()

	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
}

func (b *BatchSession) UpdateItemTarget(id, target string) {
	b.mu.Lock()
	for i := range b.items {
		if b.items[i].ID == id && b.items[i].Status != "running" && b.items[i].Status != "unsupported" {
			b.items[i].SelectedTo = target
			if b.items[i].Status == "done" || b.items[i].Status == "error" {
				b.items[i].Status = "pending"
				b.items[i].ErrorMsg = ""
				b.items[i].OffsetMs = 0
				b.items[i].DurationMs = 0
			}
			break
		}
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()
	b.broadcast(snap)
}

func (b *BatchSession) ApplyGroupTarget(groupKey, target string) {
	b.mu.Lock()
	for i := range b.items {
		it := &b.items[i]
		if it.GroupKey != groupKey || it.Status == "running" || it.Status == "unsupported" {
			continue
		}
		for _, c := range it.Targets {
			if c.Value == target {
				it.SelectedTo = target
				if it.Status == "done" || it.Status == "error" {
					it.Status = "pending"
					it.ErrorMsg = ""
					it.OffsetMs = 0
					it.DurationMs = 0
				}
				break
			}
		}
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()
	b.broadcast(snap)
}

func (b *BatchSession) RemoveItem(id string) {
	b.mu.Lock()
	out := make([]BatchItem, 0, len(b.items))
	for _, it := range b.items {
		if it.ID == id && it.Status != "running" {
			if it.IsTempStaged {
				_ = os.Remove(it.InputPath)
			}
			continue
		}
		out = append(out, it)
	}
	b.items = out
	if len(b.items) == 0 {
		b.lastElapsed = 0
		b.traceID = newTraceID()
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()
	b.broadcast(snap)
}

func (b *BatchSession) ClearNonRunning() {
	b.mu.Lock()
	var keep []BatchItem
	for _, it := range b.items {
		if it.Status == "running" {
			keep = append(keep, it)
		} else if it.IsTempStaged {
			_ = os.Remove(it.InputPath)
		}
	}
	b.items = keep
	if len(b.items) == 0 {
		b.lastElapsed = 0
		b.traceID = newTraceID()
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()
	b.broadcast(snap)
}

func (b *BatchSession) Snapshot() BatchSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.snapshotLocked()
}

func (b *BatchSession) snapshotLocked() BatchSnapshot {
	now := time.Now()
	elapsed := b.lastElapsed
	if b.running && !b.batchStart.IsZero() {
		elapsed = now.Sub(b.batchStart).Milliseconds()
		if elapsed < 1 {
			elapsed = 1
		}
	}

	itemsCopy := make([]BatchItem, len(b.items))
	activeWorkers := 0
	for i, it := range b.items {
		c := it
		c.Targets = append([]TargetChoice(nil), it.Targets...)
		if c.Status == "running" {
			activeWorkers++
			if !c.startedAt.IsZero() {
				d := now.Sub(c.startedAt).Milliseconds()
				if d < 1 {
					d = 1
				}
				c.DurationMs = d
			}
		}
		itemsCopy[i] = c
	}

	completed, succeeded, failed, runnableTotal := 0, 0, 0, 0
	primaryOutDir := ""

	groupMap := make(map[string]*GroupQuickOption)
	groupOrder := []string{"video", "image", "audio", "pdf", "document", "subtitle"}
	seenChoicePerGroup := make(map[string]map[string]bool)

	for _, it := range itemsCopy {
		if it.Status == "unsupported" {
			continue
		}
		runnableTotal++
		switch it.Status {
		case "done":
			completed++
			succeeded++
			if primaryOutDir == "" && it.OutputPath != "" {
				if st, err := os.Stat(it.OutputPath); err == nil && st.IsDir() {
					primaryOutDir = it.OutputPath
				} else {
					primaryOutDir = filepath.Dir(it.OutputPath)
				}
			}
		case "error":
			completed++
			failed++
		}

		g, exists := groupMap[it.GroupKey]
		if !exists {
			g = &GroupQuickOption{
				GroupKey:   it.GroupKey,
				GroupLabel: it.GroupLabel,
			}
			groupMap[it.GroupKey] = g
			seenChoicePerGroup[it.GroupKey] = make(map[string]bool)
		}
		g.Count++
		for _, tc := range it.Targets {
			if !seenChoicePerGroup[it.GroupKey][tc.Value] {
				seenChoicePerGroup[it.GroupKey][tc.Value] = true
				g.Targets = append(g.Targets, tc)
			}
		}
	}

	var shortcuts []GroupQuickOption
	for _, k := range groupOrder {
		if g, ok := groupMap[k]; ok && g.Count > 0 && len(g.Targets) > 0 {
			shortcuts = append(shortcuts, *g)
		}
	}

	if primaryOutDir == "" && len(itemsCopy) > 0 {
		primaryOutDir = filepath.Dir(itemsCopy[0].InputPath)
	}
	if b.traceID == "" {
		b.traceID = newTraceID()
	}

	return BatchSnapshot{
		TraceID:        b.traceID,
		Edition:        formats.ActiveEdition(),
		IsPro:          formats.IsPro(),
		Running:        b.running,
		WorkerLimit:    defaultWorkerPoolLimit(),
		ActiveWorkers:  activeWorkers,
		Total:          runnableTotal,
		Completed:      completed,
		Succeeded:      succeeded,
		Failed:         failed,
		ElapsedMs:      elapsed,
		PrimaryOutDir:  primaryOutDir,
		Items:          itemsCopy,
		GroupShortcuts: shortcuts,
	}
}

func (b *BatchSession) Subscribe() chan BatchSnapshot {
	ch := make(chan BatchSnapshot, 16)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	ch <- b.snapshotLocked()
	b.mu.Unlock()
	return ch
}

func (b *BatchSession) Unsubscribe(ch chan BatchSnapshot) {
	b.mu.Lock()
	delete(b.subs, ch)
	b.mu.Unlock()
}

func (b *BatchSession) broadcast(snap BatchSnapshot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- snap:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- snap:
			default:
			}
		}
	}
}

// StartRun dispatches all pending/error items into Kameleo's bounded Worker Pool and streams live Waterfall Span telemetry.
func (b *BatchSession) StartRun() bool {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		return false
	}
	var queueIdx []int
	for i := range b.items {
		if b.items[i].Status == "pending" || b.items[i].Status == "error" {
			b.items[i].Status = "pending"
			b.items[i].ErrorMsg = ""
			b.items[i].OffsetMs = 0
			b.items[i].DurationMs = 0
			queueIdx = append(queueIdx, i)
		}
	}
	if len(queueIdx) == 0 {
		b.mu.Unlock()
		return false
	}
	b.running = true
	b.traceID = newTraceID()
	b.batchStart = time.Now()
	b.lastElapsed = 0
	b.broadcastLocked()
	b.mu.Unlock()

	go b.executeQueue(queueIdx)
	return true
}

func (b *BatchSession) broadcastLocked() {
	snap := b.snapshotLocked()
	for ch := range b.subs {
		select {
		case ch <- snap:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- snap:
			default:
			}
		}
	}
}

func (b *BatchSession) executeQueue(indices []int) {
	mediaWorkers := defaultWorkerPoolLimit()
	mediaSem := make(chan struct{}, mediaWorkers)
	officeSem := make(chan struct{}, 1)
	whisperSem := make(chan struct{}, 1)

	// Live telemetry ticker (120ms) while batch is running so Waterfall spans animate smoothly in real time
	stopTick := make(chan struct{})
	go func() {
		ticker := time.NewTicker(120 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopTick:
				return
			case <-ticker.C:
				b.mu.Lock()
				if !b.running {
					b.mu.Unlock()
					return
				}
				snap := b.snapshotLocked()
				b.mu.Unlock()
				b.broadcast(snap)
			}
		}
	}()

	cfg := config.Load()
	downloadsFallback := ""
	if home, err := os.UserHomeDir(); err == nil {
		downloadsFallback = filepath.Join(home, "Downloads", "Kameleo_Converted")
	}

	var wg sync.WaitGroup
	for _, idx := range indices {
		b.mu.Lock()
		if idx >= len(b.items) {
			b.mu.Unlock()
			continue
		}
		itemID := b.items[idx].ID
		inPath := b.items[idx].InputPath
		selTo := b.items[idx].SelectedTo
		isTemp := b.items[idx].IsTempStaged
		b.mu.Unlock()

		wg.Add(1)
		go func(id, inputPath, selectedTo string, tempStaged bool) {
			defer wg.Done()

			spec, ok := formats.LookupExt(inputPath)
			isWhisper := ok && (spec.Category == formats.CatVideo || spec.Category == formats.CatAudio) && (selectedTo == "srt" || selectedTo == "txt")
			isOffice := ok && (formats.IsDocumentCategory(spec.Category) || (spec.Category == formats.CatPDF && selectedTo == "docx"))

			timeout := 30 * time.Minute
			if isWhisper {
				whisperSem <- struct{}{}
				defer func() { <-whisperSem }()
				timeout = 2 * time.Hour
			} else if isOffice {
				officeSem <- struct{}{}
				defer func() { <-officeSem }()
			} else {
				mediaSem <- struct{}{}
				defer func() { <-mediaSem }()
			}

			startTs := b.setItemRunning(id)

			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()

			actualIn := inputPath
			if tempStaged && cfg.Defaults.OutputDirMode == "same" && downloadsFallback != "" {
				if err := os.MkdirAll(downloadsFallback, 0755); err == nil {
					stagedCopy := converter.ReserveOutputPathInDir(downloadsFallback, inputPath, "_src", strings.TrimPrefix(filepath.Ext(inputPath), "."))
					if data, rErr := os.ReadFile(inputPath); rErr == nil {
						if os.WriteFile(stagedCopy, data, 0644) == nil {
							actualIn = stagedCopy
							defer func() {
								_ = os.Remove(stagedCopy)
								converter.ReleaseOutputPath(stagedCopy)
							}()
						} else {
							converter.ReleaseOutputPath(stagedCopy)
						}
					} else {
						converter.ReleaseOutputPath(stagedCopy)
					}
				}
			}

			var outPath string
			var convErr error
			effectiveTarget := selectedTo
			if strings.HasPrefix(selectedTo, "preset:") {
				presetName := strings.TrimPrefix(selectedTo, "preset:")
				outPath, convErr = converter.ConvertWithPreset(ctx, actualIn, presetName)
				effectiveTarget = "preset"
			} else {
				outPath, convErr = converter.ConvertSingle(ctx, actualIn, selectedTo)
			}

			if convErr == nil && !tempStaged && config.Load().Defaults.DeleteOriginal && converter.ShouldAutoDeleteOriginal(inputPath, outPath, effectiveTarget) {
				if st, statErr := os.Stat(outPath); statErr == nil && (st.IsDir() || st.Size() > 0) {
					_ = converter.MoveToRecycleBin(inputPath)
				}
			}

			dur := time.Since(startTs).Milliseconds()
			if dur < 1 {
				dur = 1
			}
			b.setItemFinished(id, outPath, dur, convErr)
		}(itemID, inPath, selTo, isTemp)
	}

	wg.Wait()
	close(stopTick)

	b.mu.Lock()
	b.running = false
	b.lastElapsed = time.Since(b.batchStart).Milliseconds()
	if b.lastElapsed < 1 {
		b.lastElapsed = 1
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()
	b.broadcast(snap)

	iconPng := assets.EnsureCachedIconPNG()
	actionURI := ""
	if snap.PrimaryOutDir != "" {
		actionURI = winreg.BuildFolderURI(snap.PrimaryOutDir)
	}
	if snap.Failed == 0 && snap.Succeeded > 0 {
		notify.SendToast(
			"Kameleo — Hoàn tất chuyển đổi hàng loạt",
			fmt.Sprintf("Đã chuyển đổi thành công %d/%d tệp (%dms).", snap.Succeeded, snap.Total, snap.ElapsedMs),
			iconPng,
			"Mở thư mục",
			actionURI,
		)
	} else if snap.Failed > 0 {
		notify.SendToast(
			"Kameleo — Kết quả chuyển đổi hàng loạt",
			fmt.Sprintf("Thành công %d/%d tệp (%d tệp lỗi).", snap.Succeeded, snap.Total, snap.Failed),
			iconPng,
			"Mở thư mục",
			actionURI,
		)
	}
	logger.Info("Batch UI hoàn tất (%s): %d thành công, %d lỗi, %dms", snap.TraceID, snap.Succeeded, snap.Failed, snap.ElapsedMs)
}

func (b *BatchSession) setItemRunning(id string) time.Time {
	now := time.Now()
	b.mu.Lock()
	offset := now.Sub(b.batchStart).Milliseconds()
	if offset < 0 {
		offset = 0
	}
	for i := range b.items {
		if b.items[i].ID == id {
			b.items[i].Status = "running"
			b.items[i].ErrorMsg = ""
			b.items[i].startedAt = now
			b.items[i].OffsetMs = offset
			b.items[i].DurationMs = 1
			break
		}
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()
	b.broadcast(snap)
	return now
}

func (b *BatchSession) setItemFinished(id, outPath string, durMs int64, err error) {
	b.mu.Lock()
	for i := range b.items {
		if b.items[i].ID == id {
			b.items[i].DurationMs = durMs
			if err != nil {
				b.items[i].Status = "error"
				b.items[i].ErrorMsg = err.Error()
			} else {
				b.items[i].Status = "done"
				b.items[i].OutputPath = outPath
				b.items[i].OutputName = filepath.Base(outPath)
			}
			break
		}
	}
	snap := b.snapshotLocked()
	b.mu.Unlock()
	b.broadcast(snap)
}
