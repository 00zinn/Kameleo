//go:build pro

package tray

import (
	"fmt"

	"github.com/energye/systray"

	"kameleo/internal/logger"
	"kameleo/internal/notify"
	"kameleo/internal/whisper"
)

func attachProTrayMenu(iconPngPath string) {
	mAI := systray.AddMenuItem("Mô hình AI Phụ đề (Whisper)", "Chọn độ chính xác mô hình nhận diện giọng nói offline")
	curModel := whisper.GetSelectedModel()
	modelItems := make([]*systray.MenuItem, len(whisper.AvailableModels))
	for i, spec := range whisper.AvailableModels {
		idx := i
		ms := spec
		item := mAI.AddSubMenuItemCheckbox(ms.Label, ms.FileName, ms.ID == curModel.ID)
		modelItems[idx] = item
		item.Click(func() {
			if err := whisper.SetSelectedModel(ms.ID); err != nil {
				logger.Error("Lưu cấu hình WhisperModel lỗi: %v", err)
				return
			}
			for j, it := range modelItems {
				if j == idx {
					it.Check()
				} else {
					it.Uncheck()
				}
			}
			if whisper.IsModelDownloaded(ms) {
				notify.SendToast("Kameleo Pro — AI Phụ đề", fmt.Sprintf("Đã chuyển sang mô hình %s (Sẵn sàng offline).", ms.FileName), iconPngPath, "", "")
			} else {
				notify.SendToast("Kameleo Pro — AI Phụ đề", fmt.Sprintf("Đã chọn %s (~%d MB — sẽ tự tải ở lần tạo phụ đề tới).", ms.FileName, ms.SizeMB), iconPngPath, "", "")
			}
			trimMemoryWorkingSet()
		})
	}
}
