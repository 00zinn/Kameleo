package whisper

import "testing"

func TestModelSelectionPersistence(t *testing.T) {
	orig := GetSelectedModel().ID
	defer func() { _ = SetSelectedModel(orig) }()

	for _, m := range AvailableModels {
		if err := SetSelectedModel(m.ID); err != nil {
			t.Fatalf("SetSelectedModel(%s) failed: %v", m.ID, err)
		}
		got := GetSelectedModel()
		if got.ID != m.ID || got.FileName != m.FileName {
			t.Fatalf("expected model %s (%s), got %s (%s)", m.ID, m.FileName, got.ID, got.FileName)
		}
	}
}
