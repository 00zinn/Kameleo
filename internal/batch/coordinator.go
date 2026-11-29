package batch

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"kameleo/internal/config"
	"kameleo/internal/converter"
	"kameleo/internal/formats"
	"kameleo/internal/logger"
	"kameleo/internal/notify"
	"kameleo/internal/winreg"
)

type JobRequest struct {
	Input  string `json:"input"`
	To     string `json:"to"`
	Preset string `json:"preset,omitempty"`
}

type jobOutcome struct {
	input   string
	outPath string
	err     error
	merged  bool
	count   int
}

func pipeNameForUser() string {
	user := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, os.Getenv("USERNAME"))
	if user == "" {
		user = "default"
	}
	return `\\.\pipe\KameleoBatchCoordinator_` + user
}

func mutexNameForUser() string {
	user := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, os.Getenv("USERNAME"))
	if user == "" {
		user = "default"
	}
	return `Local\KameleoBatchLeader_` + user
}

// SubmitOrCoordinate coalesces multiple simultaneous Explorer right-click invocations into a single
// transient worker pool, shows 1 summary Toast Notification when finished, and exits to free 100% RAM.
func SubmitOrCoordinate(exePath, iconPngPath, inputPath, rawTo, presetName string) error {
	absIn, err := filepath.Abs(inputPath)
	if err != nil {
		absIn = inputPath
	}
	req := JobRequest{
		Input:  absIn,
		To:     formats.NormalizeTarget(rawTo),
		Preset: strings.TrimSpace(presetName),
	}

	pipeName := pipeNameForUser()

	// Fast path: hand off to an already-running transient coordinator
	if sendToCoordinator(pipeName, req, 200*time.Millisecond) {
		return nil
	}

	// Election via Windows Named Mutex
	mPtr, _ := syscall.UTF16PtrFromString(mutexNameForUser())
	hMutex, err := windows.CreateMutex(nil, true, mPtr)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			if hMutex != 0 {
				_ = windows.CloseHandle(hMutex)
			}
			// Another process just became leader; wait briefly for its pipe listener and forward our job
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if sendToCoordinator(pipeName, req, 250*time.Millisecond) {
					return nil
				}
				time.Sleep(40 * time.Millisecond)
			}
		}
		// Fallback standalone execution if mutex/pipe unavailable
		runStandaloneFallback(iconPngPath, req)
		return nil
	}
	defer func() {
		_ = windows.ReleaseMutex(hMutex)
		_ = windows.CloseHandle(hMutex)
	}()

	listener, err := winio.ListenPipe(pipeName, &winio.PipeConfig{
		InputBufferSize:  65536,
		OutputBufferSize: 4096,
	})
	if err != nil {
		runStandaloneFallback(iconPngPath, req)
		return nil
	}

	winreg.EnsureUserIntegration(exePath, iconPngPath)
	runCoordinatorLoop(listener, iconPngPath, req)
	return nil
}

func sendToCoordinator(pipeName string, req JobRequest, timeout time.Duration) bool {
	conn, err := winio.DialPipe(pipeName, &timeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	payload, err := json.Marshal(req)
	if err != nil {
		return false
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return false
	}
	reply, err := bufio.NewReader(conn).ReadString('\n')
	return err == nil && strings.TrimSpace(reply) == "OK"
}

func runCoordinatorLoop(listener net.Listener, iconPngPath string, initialReq JobRequest) {
	incoming := make(chan JobRequest, 256)
	incoming <- initialReq

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(3 * time.Second))
				line, err := bufio.NewReader(c).ReadBytes('\n')
				if err != nil {
					return
				}
				var r JobRequest
				if json.Unmarshal(line, &r) == nil && r.Input != "" {
					incoming <- r
					_, _ = c.Write([]byte("OK\n"))
				}
			}(conn)
		}
	}()

	// Concurrency limits: 2..4 parallel media/image workers, 1 sequential Office COM worker
	mediaWorkers := runtime.NumCPU() / 2
	if mediaWorkers < 2 {
		mediaWorkers = 2
	}
	if mediaWorkers > 4 {
		mediaWorkers = 4
	}
	mediaSem := make(chan struct{}, mediaWorkers)
	officeSem := make(chan struct{}, 1)
	whisperSem := make(chan struct{}, 1)

	var (
		wg          sync.WaitGroup
		outcomesMu  sync.Mutex
		outcomes    []jobOutcome
		mergeMu     sync.Mutex
		mergeInputs []string
		mergeTimer  *time.Timer
	)

	recordOutcome := func(o jobOutcome) {
		outcomesMu.Lock()
		outcomes = append(outcomes, o)
		outcomesMu.Unlock()
		if o.err != nil {
			logger.Error("Chuyển đổi lỗi (%s): %v", o.input, o.err)
		} else {
			logger.Info("Hoàn tất: %s -> %s", o.input, o.outPath)
		}
	}

	flushMerge := func() {
		mergeMu.Lock()
		batchPaths := append([]string(nil), mergeInputs...)
		mergeInputs = nil
		mergeMu.Unlock()
		if len(batchPaths) == 0 {
			return
		}
		wg.Add(1)
		go func(paths []string) {
			defer wg.Done()
			mediaSem <- struct{}{}
			defer func() { <-mediaSem }()

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()

			out, err := converter.ConvertMergeImagesToPDF(ctx, paths)
			if err == nil && config.Load().Defaults.DeleteOriginal {
				for _, srcP := range paths {
					if converter.ShouldAutoDeleteOriginal(srcP, out, "pdf") {
						_ = converter.MoveToRecycleBin(srcP)
					}
				}
			}
			recordOutcome(jobOutcome{
				input:   paths[0],
				outPath: out,
				err:     err,
				merged:  true,
				count:   len(paths),
			})
		}(batchPaths)
	}

	dispatchSingle := func(r JobRequest) {
		if r.To == "pdf_merge" {
			mergeMu.Lock()
			mergeInputs = append(mergeInputs, r.Input)
			if mergeTimer != nil {
				mergeTimer.Stop()
			}
			mergeTimer = time.AfterFunc(380*time.Millisecond, flushMerge)
			mergeMu.Unlock()
			return
		}

		wg.Add(1)
		go func(job JobRequest) {
			defer wg.Done()
			spec, ok := formats.LookupExt(job.Input)
			isWhisperJob := ok && (spec.Category == formats.CatVideo || spec.Category == formats.CatAudio) && (job.To == "srt" || job.To == "txt")

			jobTimeout := 30 * time.Minute
			if isWhisperJob {
				whisperSem <- struct{}{}
				defer func() { <-whisperSem }()
				jobTimeout = 2 * time.Hour
			} else if ok && (formats.IsDocumentCategory(spec.Category) || (spec.Category == formats.CatPDF && job.To == "docx")) {
				officeSem <- struct{}{}
				defer func() { <-officeSem }()
			} else {
				mediaSem <- struct{}{}
				defer func() { <-mediaSem }()
			}

			ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
			defer cancel()

			var out string
			var err error
			effectiveTarget := job.To
			if job.Preset != "" {
				out, err = converter.ConvertWithPreset(ctx, job.Input, job.Preset)
				effectiveTarget = "preset"
			} else {
				out, err = converter.ConvertSingle(ctx, job.Input, job.To)
			}
			if err == nil && config.Load().Defaults.DeleteOriginal && converter.ShouldAutoDeleteOriginal(job.Input, out, effectiveTarget) {
				if st, statErr := os.Stat(out); statErr == nil && (st.IsDir() || st.Size() > 0) {
					_ = converter.MoveToRecycleBin(job.Input)
				}
			}
			recordOutcome(jobOutcome{
				input:   job.Input,
				outPath: out,
				err:     err,
				count:   1,
			})
		}(r)
	}

	// Collect incoming Explorer batch requests; once quiet for 450ms AND all workers finish, exit cleanly
	idleWait := 450 * time.Millisecond
	timer := time.NewTimer(idleWait)
	defer timer.Stop()

	for {
		select {
		case req := <-incoming:
			dispatchSingle(req)
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(idleWait)

		case <-timer.C:
			// Ensure any pending pdf_merge slice is flushed
			mergeMu.Lock()
			hasPendingMerge := len(mergeInputs) > 0
			if mergeTimer != nil {
				mergeTimer.Stop()
			}
			mergeMu.Unlock()
			if hasPendingMerge {
				flushMerge()
			}

			// Wait for active conversions; if more jobs arrived meanwhile, keep looping
			doneCh := make(chan struct{})
			go func() {
				wg.Wait()
				close(doneCh)
			}()

			select {
			case req := <-incoming:
				dispatchSingle(req)
				timer.Reset(idleWait)
				continue
			case <-doneCh:
				// Drain one final check
				select {
				case req := <-incoming:
					dispatchSingle(req)
					timer.Reset(idleWait)
					continue
				default:
				}
				_ = listener.Close()
				sendBatchSummaryToast(iconPngPath, outcomes)
				return
			}
		}
	}
}

func runStandaloneFallback(iconPngPath string, req JobRequest) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var out string
	var err error
	effectiveTarget := req.To
	if req.Preset != "" {
		out, err = converter.ConvertWithPreset(ctx, req.Input, req.Preset)
		effectiveTarget = "preset"
	} else {
		out, err = converter.ConvertSingle(ctx, req.Input, req.To)
	}
	if err == nil && config.Load().Defaults.DeleteOriginal && converter.ShouldAutoDeleteOriginal(req.Input, out, effectiveTarget) {
		if st, statErr := os.Stat(out); statErr == nil && (st.IsDir() || st.Size() > 0) {
			_ = converter.MoveToRecycleBin(req.Input)
		}
	}
	sendBatchSummaryToast(iconPngPath, []jobOutcome{{
		input:   req.Input,
		outPath: out,
		err:     err,
		count:   1,
	}})
}

func sendBatchSummaryToast(iconPngPath string, outcomes []jobOutcome) {
	if len(outcomes) == 0 {
		return
	}

	var succeeded []jobOutcome
	var failed []jobOutcome
	for _, o := range outcomes {
		if o.err == nil {
			succeeded = append(succeeded, o)
		} else {
			failed = append(failed, o)
		}
	}

	// Single item outcome (1 file or 1 merged PDF)
	if len(outcomes) == 1 {
		o := outcomes[0]
		if o.err == nil {
			uri := winreg.BuildSelectURI(o.outPath)
			if o.merged {
				notify.SendToast(
					"Kameleo — Đã gộp PDF thành công",
					fmt.Sprintf("Đã gộp %d ảnh thành %s", o.count, filepath.Base(o.outPath)),
					iconPngPath,
					"Mở thư mục",
					uri,
				)
			} else {
				notify.SendToast(
					"Kameleo — Chuyển đổi hoàn tất",
					fmt.Sprintf("Đã xuất: %s", filepath.Base(o.outPath)),
					iconPngPath,
					"Mở thư mục",
					uri,
				)
			}
			return
		}
		dirURI := winreg.BuildFolderURI(filepath.Dir(o.input))
		notify.SendToast(
			"Kameleo — Chuyển đổi thất bại",
			truncateMsg(o.err.Error(), 180),
			iconPngPath,
			"Mở thư mục",
			dirURI,
		)
		return
	}

	// Multi-file batch summary
	if len(failed) == 0 {
		var actionURI string
		if len(succeeded) == 1 {
			actionURI = winreg.BuildSelectURI(succeeded[0].outPath)
		} else {
			actionURI = winreg.BuildFolderURI(filepath.Dir(succeeded[0].outPath))
		}
		notify.SendToast(
			"Kameleo — Hoàn tất hàng loạt",
			fmt.Sprintf("Đã chuyển đổi thành công %d/%d tệp.", len(succeeded), len(outcomes)),
			iconPngPath,
			"Mở thư mục",
			actionURI,
		)
		return
	}

	if len(succeeded) > 0 {
		actionURI := winreg.BuildFolderURI(filepath.Dir(succeeded[0].outPath))
		notify.SendToast(
			"Kameleo — Hoàn tất một phần",
			fmt.Sprintf("Thành công %d/%d tệp (%d lỗi: %s)", len(succeeded), len(outcomes), len(failed), truncateMsg(failed[0].err.Error(), 110)),
			iconPngPath,
			"Mở thư mục",
			actionURI,
		)
		return
	}

	dirURI := winreg.BuildFolderURI(filepath.Dir(failed[0].input))
	notify.SendToast(
		fmt.Sprintf("Kameleo — Lỗi chuyển đổi (%d tệp)", len(failed)),
		truncateMsg(failed[0].err.Error(), 180),
		iconPngPath,
		"Mở thư mục",
		dirURI,
	)
}

func truncateMsg(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes-1]) + "…"
}
