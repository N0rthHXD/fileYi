package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const configFileName = "config.json"

func LoadData(dir string) (PersistedData, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return PersistedData{}, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, configFileName))
	if errors.Is(err, os.ErrNotExist) {
		return PersistedData{Version: 1}, nil
	}
	if err != nil {
		return PersistedData{}, err
	}
	var data PersistedData
	if err := json.Unmarshal(raw, &data); err != nil {
		return PersistedData{}, fmt.Errorf("配置文件格式错误: %w", err)
	}
	data.Version = 1
	return data, nil
}

func SaveData(dir string, data PersistedData) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, 0o600)
	if err := os.Rename(tmpName, filepath.Join(dir, configFileName)); err != nil {
		return err
	}
	return nil
}
