//go:build !pro

package converter

import (
	"context"
	"fmt"
)

func ConvertSpeechToText(_ context.Context, _, _, _ string) (string, error) {
	return "", fmt.Errorf("tính năng AI tạo phụ đề/văn bản giọng nói chỉ có trên phiên bản Kameleo Pro")
}
