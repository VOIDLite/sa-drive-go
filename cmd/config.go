package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jsmaskeen/sa-drive/pkg/helpers"
	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage configuration",
}

var setDirCmd = &cobra.Command{
	Use:   "set-dir [path]",
	Short: "Set the configuration directory",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		path, err := filepath.Abs(args[0])
		if err != nil {
			fmt.Printf("Error resolving path: %v\n", err)
			return
		}

		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			fmt.Printf("Error: %s is not a valid directory\n", path)
			return
		}

		// Check for accounts folder and config.json
		accountsPath := filepath.Join(path, "accounts")
		configJsonPath := filepath.Join(path, "config.json")

		if _, err := os.Stat(accountsPath); os.IsNotExist(err) {
			fmt.Printf("Error: 'accounts' folder missing in %s\n", path)
			return
		}
		if _, err := os.Stat(configJsonPath); os.IsNotExist(err) {
			fmt.Printf("Error: 'config.json' missing in %s\n", path)
			return
		}

		// Initialize/Reset database
		pointerPath, err := helpers.GetConfigPointerPath()
		if err != nil {
			fmt.Printf("Error getting config pointer path: %v\n", err)
			return
		}

		err = os.WriteFile(pointerPath, []byte(path), 0644)
		if err != nil {
			fmt.Printf("Error writing config pointer: %v\n", err)
			return
		}

		fmt.Printf("Config directory set to: %s\n", path)

		// Initialize DB and sizes
		// We need to read all service accounts and populate sa_size_map if empty

		// First verify DB connection
		_, err = helpers.GetConnection()
		if err != nil {
			fmt.Printf("Error initializing database: %v\n", err)
			return
		}

		// Iterate over accounts
		files, err := os.ReadDir(accountsPath)
		if err != nil {
			fmt.Printf("Error reading accounts directory: %v\n", err)
			return
		}

		count := 0
		for _, f := range files {
			if filepath.Ext(f.Name()) == ".json" {
				// Assumes filename is just the number e.g. "0.json"
				name := f.Name()
				saNum := name[:len(name)-len(filepath.Ext(name))]

				// Check if exists in DB
				record, err := helpers.GetSASizeTaken(saNum)
				if err != nil {
					fmt.Printf("Error checking SA %s: %v\n", saNum, err)
					continue
				}

				if record == nil {
					err := helpers.InsertSizeMap(saNum, 0)
					if err != nil {
						fmt.Printf("Error inserting SA %s: %v\n", saNum, err)
					}
				}
				count++
			}
		}
		fmt.Printf("Initialized %d service accounts.\n", count)

		// Create rclone.conf (optional, as per original code)
		createRcloneConf(path, accountsPath)
	},
}

func createRcloneConf(configDir, accountsPath string) {
	// Simple implementation of set_rclone_conf from python
	configJsonPath := filepath.Join(configDir, "config.json")
	content, err := os.ReadFile(configJsonPath)
	if err != nil {
		return
	}
	var conf helpers.Config
	json.Unmarshal(content, &conf)

	if conf.PathToGcloneExe == "" {
		return
	}

	gclonePath := conf.PathToGcloneExe
	rcloneConfPath := filepath.Join(filepath.Dir(gclonePath), "rclone.conf")

	saFile := filepath.Join(accountsPath, "0.json")

	rcloneContent := fmt.Sprintf(`[sadrive]
type = drive
scope = drive
service_account_file = %s
service_account_file_path = %s
root_folder_id = %s
`, saFile, accountsPath, conf.ParentID)

	os.WriteFile(rcloneConfPath, []byte(rcloneContent), 0644)
}

func init() {
	configCmd.AddCommand(setDirCmd)
	rootCmd.AddCommand(configCmd)
}
