//go:build !pro

package converter

import "context"

func tryProDocumentFastPath(_ context.Context, _, _, _ string) (bool, string, error) {
	return false, "", nil
}
