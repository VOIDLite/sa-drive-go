package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/jsmaskeen/sa-drive/pkg/helpers"
	"github.com/schollz/progressbar/v3"
	"github.com/spf13/cobra"
)

var downloadCmd = &cobra.Command{
	Use:   "download [file_id] [destination]",
	Short: "Download a file or folder from SA-Drive",
	Args:  cobra.RangeArgs(2, 2),
	Run: func(cmd *cobra.Command, args []string) {
		fileID := args[0]
		destination := args[1]

		path, _ := filepath.Abs(destination)

		info, err := os.Stat(path)
		if err == nil && info.IsDir() {
			// destination is a directory, append filename later
		} else if err != nil && !os.IsNotExist(err) {
			fmt.Printf("Error accessing destination: %v\n", err)
			return
		}

		downloadItem(fileID, path)
	},
}

func downloadItem(fileID string, destPath string) {
	details, err := helpers.GetFileDetails(fileID)
	if err != nil {
		fmt.Printf("Error getting file details: %v\n", err)
		return
	}
	if details == nil {
		fmt.Println("File ID not found in database.")
		return
	}

	name := details["file_name"].(string)
	fileType := details["type"].(string)
	saNum := details["service_acc_num"].(string)

	// If destPath is existing dir, join with name
	info, err := os.Stat(destPath)
	if err == nil && info.IsDir() {
		destPath = filepath.Join(destPath, name)
	}

	if fileType == "folder" {
		downloadFolder(fileID, destPath)
	} else {
		downloadFile(fileID, destPath, saNum, details["file_size"].(int64))
	}
}

func downloadFile(fileID string, destPath string, saNum string, size int64) {
	driveSrv, err := helpers.NewSADrive(saNum)
	if err != nil {
		fmt.Printf("Error init drive: %v\n", err)
		return
	}

	fmt.Printf("Downloading %s to %s...\n", fileID, destPath)

	resp, err := driveSrv.Service.Files.Get(fileID).Download()
	if err != nil {
		fmt.Printf("Error downloading: %v\n", err)
		return
	}
	defer resp.Body.Close()

	out, err := os.Create(destPath)
	if err != nil {
		fmt.Printf("Error creating output file: %v\n", err)
		return
	}
	defer out.Close()

	bar := progressbar.DefaultBytes(size, "Downloading")
	_, err = io.Copy(io.MultiWriter(out, bar), resp.Body)
	if err != nil {
		fmt.Printf("Error writing file: %v\n", err)
	}
}

func downloadFolder(folderID string, destPath string) {
	os.MkdirAll(destPath, 0755)

	children, err := helpers.FindChildren(folderID)
	if err != nil {
		fmt.Println("Error finding children:", err)
		return
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, helpers.MAX_THREADS)

	for _, child := range children {
		wg.Add(1)
		sem <- struct{}{}
		go func(c map[string]interface{}) {
			defer wg.Done()
			defer func() { <-sem }()

			cID := c["_id"].(string)
			cName := c["file_name"].(string)
			cType := c["type"].(string)
			cSize := c["file_size"].(int64)
			cSA := c["service_acc_num"].(string)

			childPath := filepath.Join(destPath, cName)

			if cType == "folder" {
				downloadFolder(cID, childPath)
			} else {
				downloadFile(cID, childPath, cSA, cSize)
			}
		}(child)
	}
	wg.Wait()
}

func init() {
	rootCmd.AddCommand(downloadCmd)
}
