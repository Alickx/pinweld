package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"snipaste/internal/history"
)

func TestShortcutPairSwapAndRollback(t *testing.T) {
	for _, next := range [][2]string{{"F3", "F4"}, {"F5", "Invalid"}, {"F5", "F5"}} {
		t.Run(next[0]+"-"+next[1], func(t *testing.T) {
			bound := map[string]int{"F4": 0, "F3": 1}
			register := func(key string, action int) error {
				if _, ok := bound[key]; ok || key == "Invalid" {
					return errors.New("invalid or occupied key")
				}
				bound[key] = action
				return nil
			}
			undo, err := switchShortcuts([2]string{"F4", "F3"}, next, register, func(key string) { delete(bound, key) })
			if next == [2]string{"F3", "F4"} {
				if err != nil || !reflect.DeepEqual(bound, map[string]int{"F3": 0, "F4": 1}) {
					t.Fatalf("swap = %v, %v", bound, err)
				}
				if err := undo(); err != nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("invalid pair succeeded")
			}
			if !reflect.DeepEqual(bound, map[string]int{"F4": 0, "F3": 1}) {
				t.Errorf("rollback left %v", bound)
			}
		})
	}
}

func TestPrefsBackwardCompatibleAndAtomic(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("SNIPASTE_DATA_DIR", dir)
	path := filepath.Join(dir, "prefs.json")
	if err := os.WriteFile(path, []byte(`{"captureShortcut":"F4","pinShortcut":"F3","controlPick":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPrefs()
	if p.CaptureShortcut != "F4" || p.ControlPick || p.HistoryLimit != history.DefaultLimit {
		t.Fatalf("legacy prefs = %+v", p)
	}
	p.HistoryLimit = 0
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(); got != p {
		t.Errorf("saved prefs = %+v, want %+v", got, p)
	}
	if err := os.WriteFile(path, []byte(`{"captureShortcut":"F9","historyLimit":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(); got != defaultPrefs() {
		t.Errorf("malformed JSON partially applied: %+v", got)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 {
		t.Errorf("atomic saves left temporary files: %v", files)
	}
}
