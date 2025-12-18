package helpers

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const (
	MAGIC_SIZE  = 15784004812
	BUFFER      = 250 * 1024 * 1024
	MAX_THREADS = 10
)

func GetHomeDir() (string, error) {
	return os.UserHomeDir()
}

func GetConfigPointerPath() (string, error) {
	home, err := GetHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".sadrive_config_dir"), nil
}

func GetConfigDir() (string, error) {
	pointerPath, err := GetConfigPointerPath()
	if err != nil {
		return "", err
	}

	content, err := os.ReadFile(pointerPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("no config directory set. Run `sadrive config set-dir <path>` first")
		}
		return "", err
	}

	configDir := string(content)
	// Remove newlines if any
	configDir = filepath.Clean(configDir)

	info, err := os.Stat(configDir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("stored config dir %s does not exist. Run `sadrive config set-dir <path>`", configDir)
	}

	return configDir, nil
}

func GetAccountsPath() (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "accounts"), nil
}

func GetDatabasePath() (string, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "database.db"), nil
}

type Config struct {
	ParentID       string `json:"parent_id"`
	PathToGcloneExe string `json:"path_to_gclone.exe"`
}

func GetConfig() (*Config, error) {
	configDir, err := GetConfigDir()
	if err != nil {
		return nil, err
	}

	configFile := filepath.Join(configDir, "config.json")
	content, err := os.ReadFile(configFile)
	if err != nil {
		return nil, err
	}

	var config Config
	if err := json.Unmarshal(content, &config); err != nil {
		return nil, err
	}

	return &config, nil
}

func GetParentID() (string, error) {
	config, err := GetConfig()
	if err != nil {
		return "", err
	}
	return config.ParentID, nil
}

func HumanBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.3f %ciB", float64(size)/float64(div), "KMGTPE"[exp])
}

func ShortenFilename(name string, maxLen int) string {
	if len(name) <= maxLen {
		return name
	}
	if maxLen < 5 {
		return name[:maxLen]
	}

	headLen := maxLen - maxLen/2
	tailStart := len(name) - (maxLen / 2)

	return name[:headLen] + "..." + name[tailStart:]
}

type SAInfo struct {
	ID   string
	Size int64
}

// GetFreeSA returns a list of SA IDs sorted by size (ascending), filtering those that can fit the file.
func GetFreeSA(saMap []map[string]interface{}, fileSize int64) []string {
	var candidates []SAInfo

	for _, sa := range saMap {
		id := sa["_id"].(string)
		size := sa["size"].(int64)

		if MAGIC_SIZE - size >= fileSize {
			candidates = append(candidates, SAInfo{ID: id, Size: size})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Size < candidates[j].Size
	})

	result := make([]string, len(candidates))
	for i, c := range candidates {
		result[i] = c.ID
	}
	return result
}
