package notify

import (
	"github.com/go-toast/toast"

	"kameleo/internal/logger"
	"kameleo/internal/winreg"
)

// SendToast displays a Windows 10/11 Toast Notification using go-toast/toast
// (which executes PowerShell hidden via SysProcAttr{HideWindow: true}).
func SendToast(title, message, iconPath, actionLabel, actionURI string) {
	n := toast.Notification{
		AppID:   winreg.AppID,
		Title:   title,
		Message: message,
		Icon:    iconPath,
		Audio:   toast.Default,
	}
	if actionURI != "" {
		n.ActivationType = "protocol"
		n.ActivationArguments = actionURI
	}
	if actionLabel != "" && actionURI != "" {
		n.Actions = []toast.Action{
			{
				Type:      "protocol",
				Label:     actionLabel,
				Arguments: actionURI,
			},
		}
	}

	if err := n.Push(); err != nil {
		logger.Error("Hiển thị Toast lỗi: %v", err)
	}
}
