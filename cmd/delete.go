package cmd

import (
	"fmt"

	"github.com/jsmaskeen/sa-drive/pkg/helpers"
	"github.com/spf13/cobra"
)

var deleteCmd = &cobra.Command{
	Use:   "delete [file_id]",
	Short: "Delete a file or folder from SA-Drive",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		fileID := args[0]

		details, err := helpers.GetFileDetails(fileID)
		if err != nil {
			fmt.Println("Error:", err)
			return
		}
		if details == nil {
			fmt.Println("File not found in database")
			return
		}

		err = deleteRecursive(fileID)
		if err != nil {
			fmt.Println("Error deleting:", err)
		} else {
			fmt.Println("Deleted successfully.")
		}
	},
}

func deleteRecursive(fileID string) error {
	details, err := helpers.GetFileDetails(fileID)
	if err != nil || details == nil {
		return nil
	}

	fileType := details["type"].(string)
	saNum := details["service_acc_num"].(string)

	if fileType == "folder" {
		children, err := helpers.FindChildren(fileID)
		if err != nil {
			return err
		}
		for _, child := range children {
			err = deleteRecursive(child["_id"].(string))
			if err != nil {
				fmt.Printf("Error deleting child %s: %v\n", child["_id"], err)
			}
		}
		// Delete the folder itself from Drive (it is on SA 0 usually, or stored in SA Num)
		// Folders created by us usually on SA 0?
		// "create_folder" uses `SADrive("0")` in python often, but also takes SA num.
		// DB says SA num is "0".
		d, err := helpers.NewSADrive(saNum)
		if err == nil {
			d.DeleteFile(fileID)
		}
	} else {
		d, err := helpers.NewSADrive(saNum)
		if err != nil {
			return err
		}
		err = d.DeleteFile(fileID)
		if err != nil {
			fmt.Printf("Warning: Failed to delete from Drive: %v\n", err)
		}
	}

	return helpers.DeleteFile(fileID)
}

func init() {
	rootCmd.AddCommand(deleteCmd)
}
