package assets

import (
	_ "embed"
	"os"
	"path/filepath"

	"kameleo/internal/logger"
)

//go:embed kameleo.ico
var IconICO []byte

//go:embed kameleo.png
var IconPNG []byte

// EnsureCachedIconPNG writes the embedded kameleo.png to %LOCALAPPDATA%\Kameleo\kameleo.png
// so Windows Toast Notifications always have a valid local image file path.
func EnsureCachedIconPNG() string {
	p := filepath.Join(logger.AppDataDir(), "kameleo.png")
	if st, err := os.Stat(p); err == nil && st.Size() == int64(len(IconPNG)) {
		return p
	}
	_ = os.WriteFile(p, IconPNG, 0644)
	return p
}
