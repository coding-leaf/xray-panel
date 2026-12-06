package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// atomicJSONFile provides crash-safe JSON persistence (temp write + fsync + atomic rename)
// and .corrupt quarantine for agent local state files.
type atomicJSONFile[T any] struct {
	dir   string
	path  string
	label string
}

func newAtomicJSONFile[T any](dir, fileName, label string) atomicJSONFile[T] {
	if dir == "" {
		return atomicJSONFile[T]{label: label}
	}
	return atomicJSONFile[T]{
		dir:   dir,
		path:  filepath.Join(dir, fileName),
		label: label,
	}
}

// loadJSON reads and decodes the JSON file.
// Returns (zero, false, false, nil) when the file does not exist.
// When json.Unmarshal or validate fails, the file is quarantined to path+".corrupt"
// and (zero, false, true, err) is returned.
func (f *atomicJSONFile[T]) loadJSON(validate func(*T) error) (val T, found bool, quarantined bool, err error) {
	data, readErr := os.ReadFile(f.path)
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return val, false, false, nil
		}
		return val, false, false, fmt.Errorf("read %s file: %w", f.label, readErr)
	}

	if unmarshalErr := json.Unmarshal(data, &val); unmarshalErr != nil {
		f.quarantine()
		var zero T
		return zero, false, true, unmarshalErr
	}
	if validate != nil {
		if valErr := validate(&val); valErr != nil {
			f.quarantine()
			var zero T
			return zero, false, true, valErr
		}
	}
	return val, true, false, nil
}

func (f *atomicJSONFile[T]) saveJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", f.label, err)
	}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return fmt.Errorf("create %s dir: %w", f.label, err)
	}
	tmpPath := f.path + ".tmp"
	if err := writeFileAtomicSync(tmpPath, data, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write %s tmp file: %w", f.label, err)
	}
	if err := os.Rename(tmpPath, f.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename %s file: %w", f.label, err)
	}
	return nil
}

func (f *atomicJSONFile[T]) exists() bool {
	if f.path == "" {
		return false
	}
	_, err := os.Stat(f.path)
	return err == nil
}

func (f *atomicJSONFile[T]) remove() error {
	if err := os.Remove(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s file: %w", f.label, err)
	}
	return nil
}

func (f *atomicJSONFile[T]) quarantine() {
	corruptPath := f.path + ".corrupt"
	_ = os.Remove(corruptPath)
	if renameErr := os.Rename(f.path, corruptPath); renameErr != nil {
		_ = os.Remove(f.path)
	}
}
