package internal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const privateConfigMode = 0o600

// SaveSettingsAtomic serializes settings and atomically replaces path with a
// private file. The temporary file is created in the destination directory so
// the rename cannot cross filesystems.
func SaveSettingsAtomic(path string, settings Settings) error {
	data, err := yaml.Marshal(settings)
	if err != nil {
		return fmt.Errorf("marshal preferences: %w", err)
	}
	return writePreferencesAtomic(path, data)
}

func writePreferencesAtomic(path string, data []byte) (resultErr error) {
	directory := filepath.Dir(path)
	base := filepath.Base(path)
	temporary, err := os.CreateTemp(directory, "."+base+".tmp-")
	if err != nil {
		return fmt.Errorf("create temporary preferences file: %w", err)
	}
	temporaryPath := temporary.Name()
	renamed := false

	defer func() {
		if temporary != nil {
			if closeErr := temporary.Close(); closeErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("close temporary preferences file: %w", closeErr))
			}
		}
		if !renamed {
			if removeErr := os.Remove(temporaryPath); removeErr != nil && !os.IsNotExist(removeErr) {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary preferences file: %w", removeErr))
			}
		}
	}()

	if err := temporary.Chmod(privateConfigMode); err != nil {
		return fmt.Errorf("set temporary preferences permissions: %w", err)
	}
	written, err := temporary.Write(data)
	if err != nil {
		return fmt.Errorf("write temporary preferences file: %w", err)
	}
	if written != len(data) {
		return fmt.Errorf("write temporary preferences file: %w", io.ErrShortWrite)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync temporary preferences file: %w", err)
	}
	closeErr := temporary.Close()
	temporary = nil
	if closeErr != nil {
		return fmt.Errorf("close temporary preferences file: %w", closeErr)
	}

	if err := replaceFileAtomic(temporaryPath, path); err != nil {
		return fmt.Errorf("replace preferences file: %w", err)
	}
	renamed = true

	if err := syncDirectory(directory); err != nil {
		return fmt.Errorf("sync preferences directory: %w", err)
	}
	return nil
}
