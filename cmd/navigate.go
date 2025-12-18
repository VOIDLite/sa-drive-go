package cmd

import (
	"fmt"

	"github.com/jsmaskeen/sa-drive/pkg/helpers"
	"github.com/spf13/cobra"
)

var navigateCmd = &cobra.Command{
	Use:   "navigate [folder_id]",
	Short: "List files in a folder",
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		folderID := ""
		if len(args) > 0 {
			folderID = args[0]
		} else {
			var err error
			folderID, err = helpers.GetParentID()
			if err != nil {
				fmt.Println("Error getting parent ID:", err)
				return
			}
		}

		files, err := helpers.FindChildren(folderID)
		if err != nil {
			fmt.Println("Error listing files:", err)
			return
		}

		if len(files) == 0 {
			fmt.Println("Folder is empty.")
			return
		}

		fmt.Printf("%-30s %-10s %-15s %s\n", "Name", "Type", "Size", "ID")
		fmt.Println("-------------------------------------------------------------------")
		for _, f := range files {
			name := f["file_name"].(string)
			ftype := f["type"].(string)
			size := f["file_size"].(int64)
			id := f["_id"].(string)

			sizeStr := "-"
			if ftype != "folder" {
				sizeStr = helpers.HumanBytes(size)
			}

			// Shorten name
			if len(name) > 28 {
				name = name[:25] + "..."
			}

			fmt.Printf("%-30s %-10s %-15s %s\n", name, ftype, sizeStr, id)
		}
	},
}

func init() {
	rootCmd.AddCommand(navigateCmd)
}
