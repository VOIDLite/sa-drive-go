package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/jsmaskeen/sa-drive/pkg/helpers"
	"github.com/schollz/progressbar/v3"
	"github.com/spf13/cobra"
)

var uploadCmd = &cobra.Command{
	Use:   "upload [path] [destination]",
	Short: "Upload a file or directory to SA-Drive",
	Args:  cobra.RangeArgs(1, 2),
	Run: func(cmd *cobra.Command, args []string) {
		localPath, _ := filepath.Abs(args[0])
		destination := ""

		if len(args) == 2 {
			destination = args[1]
		} else {
			var err error
			destination, err = helpers.GetParentID()
			if err != nil {
				fmt.Printf("Error getting parent ID: %v\n", err)
				return
			}
		}

		info, err := os.Stat(localPath)
		if err != nil {
			fmt.Printf("Error accessing path: %v\n", err)
			return
		}

		// Validate destination if provided
		if len(args) == 2 {
			parentID, _ := helpers.GetParentID()
			if destination != parentID {
				details, err := helpers.GetFileDetails(destination)
				if err != nil || details == nil || details["type"] == "file" {
					fmt.Println("Destination folder id does not exist or is a file!")
					return
				}
			}
		}

		if info.IsDir() {
			uploadDirectory(localPath, destination)
		} else {
			uploadSingleFile(localPath, info.Size(), destination)
		}

		fmt.Println("Upload completed!")
	},
}

func uploadSingleFile(path string, size int64, destination string) {
	if size > helpers.MAGIC_SIZE {
		uploadSplitFile(path, size, destination)
	} else {
		bar := progressbar.DefaultBytes(
			size,
			helpers.ShortenFilename(filepath.Base(path), 30),
		)

		saMap, err := helpers.GetSizeMap()
		if err != nil {
			fmt.Printf("Error getting size map: %v\n", err)
			return
		}

		sas := helpers.GetFreeSA(saMap, size)
		if len(sas) == 0 {
			fmt.Println("No service account has enough space!")
			return
		}

		saNum := sas[0]
		err = performUpload(path, size, destination, saNum, bar)
		if err != nil {
			fmt.Printf("Upload failed: %v\n", err)
		}
	}
}

func performUpload(path string, size int64, parentID string, saNum string, bar *progressbar.ProgressBar) error {
	drive, err := helpers.NewSADrive(saNum)
	if err != nil {
		return err
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	file, err := drive.UploadFile(filepath.Base(path), parentID, f, func(n int64) {
		bar.Add64(n)
	})
	if err != nil {
		return err
	}

	return helpers.InsertFile(file.Id, file.Name, parentID, file.Size, "file", saNum, false)
}

// Struct to hold split part info
type PartInfo struct {
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
}

type Manifest struct {
	OriginalFilename string     `json:"original_filename"`
	Parts            []PartInfo `json:"parts"`
}

func uploadSplitFile(path string, totalSize int64, parentID string) {
	saMap, err := helpers.GetSizeMap()
	if err != nil {
		fmt.Printf("Error getting size map: %v\n", err)
		return
	}

	// Strategy: Use partially filled SAs first, then empty ones
	var partialSAs []struct {
		ID   string
		Free int64
	}
	var emptySAs []struct {
		ID   string
		Free int64
	}

	for _, sa := range saMap {
		id := sa["_id"].(string)
		size := sa["size"].(int64)
		free := helpers.MAGIC_SIZE - size

		if size > 0 && free > 0 {
			partialSAs = append(partialSAs, struct{ ID string; Free int64 }{id, free})
		} else if size == 0 {
			emptySAs = append(emptySAs, struct{ ID string; Free int64 }{id, free})
		}
	}

	// Sort partialSAs by free space (ascending)
	sort.Slice(partialSAs, func(i, j int) bool {
		return partialSAs[i].Free < partialSAs[j].Free
	})

	var jobs []struct {
		PartPath   string // We won't use path, but offset/limit
		Offset     int64
		Size       int64
		SANum      string
		DestFolder string
		PartName   string
	}

	remaining := totalSize
	offset := int64(0)

	// Assign chunks
	// Note: We need to create the .sapart folder first
	drive0, err := helpers.NewSADrive("0")
	if err != nil {
		fmt.Println("Error init drive 0:", err)
		return
	}

	folderName := filepath.Base(path) + ".sapart"
	sapartID, err := drive0.CreateFolder(folderName, parentID)
	if err != nil {
		fmt.Println("Error creating sapart folder:", err)
		return
	}

	// Helper to add job
	addJob := func(saID string, chunkSize int64) {
		partName := fmt.Sprintf("%s.sapart%d", filepath.Base(path), len(jobs)+1)
		jobs = append(jobs, struct {
			PartPath   string
			Offset     int64
			Size       int64
			SANum      string
			DestFolder string
			PartName   string
		}{
			PartPath:   path,
			Offset:     offset,
			Size:       chunkSize,
			SANum:      saID,
			DestFolder: sapartID,
			PartName:   partName,
		})
		offset += chunkSize
		remaining -= chunkSize
	}

	for _, sa := range partialSAs {
		if remaining <= 0 {
			break
		}
		chunk := sa.Free
		if chunk > remaining {
			chunk = remaining
		}
		addJob(sa.ID, chunk)
	}

	for _, sa := range emptySAs {
		if remaining <= 0 {
			break
		}
		chunk := sa.Free
		if chunk > remaining {
			chunk = remaining
		}
		addJob(sa.ID, chunk)
	}

	if remaining > 0 {
		fmt.Println("Not enough space on all service accounts!")
		return
	}

	// Create Manifest
	manifest := Manifest{
		OriginalFilename: filepath.Base(path),
	}
	for _, j := range jobs {
		manifest.Parts = append(manifest.Parts, PartInfo{Filename: j.PartName, Size: j.Size})
	}

	// Upload jobs concurrently
	var wg sync.WaitGroup
	sem := make(chan struct{}, helpers.MAX_THREADS)

	// Global progress bar
	bar := progressbar.DefaultBytes(totalSize, "Uploading split file")

	for _, job := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j struct {
			PartPath   string
			Offset     int64
			Size       int64
			SANum      string
			DestFolder string
			PartName   string
		}) {
			defer wg.Done()
			defer func() { <-sem }()

			d, err := helpers.NewSADrive(j.SANum)
			if err != nil {
				fmt.Printf("Error creating drive for SA %s: %v\n", j.SANum, err)
				return
			}

			f, err := os.Open(j.PartPath)
			if err != nil {
				fmt.Printf("Error opening file: %v\n", err)
				return
			}
			defer f.Close()

			sectionReader := io.NewSectionReader(f, j.Offset, j.Size)

			file, err := d.UploadFile(j.PartName, j.DestFolder, sectionReader, func(n int64) {
				bar.Add64(n)
			})
			if err != nil {
				fmt.Printf("Error uploading part %s: %v\n", j.PartName, err)
				return
			}

			helpers.InsertFile(file.Id, file.Name, j.DestFolder, file.Size, "file", j.SANum, false)

		}(job)
	}
	wg.Wait()

	// Upload Manifest
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")
	// Use pipe to avoid temp file
	pr, pw := io.Pipe()
	go func() {
		pw.Write(manifestBytes)
		pw.Close()
	}()

	// Upload manifest to last used SA or 0? Use 0 or -1 logic from python? Python uses -1 (random?) or default.
	// We will use "0" for manifest usually safe.
	manifestName := filepath.Base(path) + ".sapart.manifest.json"
	mf, err := drive0.UploadFile(manifestName, sapartID, pr, nil)
	if err == nil {
		helpers.InsertFile(mf.Id, mf.Name, sapartID, mf.Size, "file", "0", false)
	}
}

func uploadDirectory(path string, parentID string) {
	// 1. Walk directory and build list of files and folders
	type FileEntry struct {
		Path     string
		Size     int64
		ParentID string
	}

	var filesToUpload []FileEntry

	// We need to mirror structure first.
	// Since we need ParentIDs for files, we must create folders sequentially (or at least parent before child)

	// Map local path to remote folder ID
	folderMap := make(map[string]string)
	folderMap[path] = parentID // Root of upload

	// We'll traverse, create folders, and collect files
	// To do this properly, we need to respect the tree.
	// We can use WalkDir.

	// Use SA 0 for folder creation
	drive0, err := helpers.NewSADrive("0")
	if err != nil {
		fmt.Println("Error init drive 0:", err)
		return
	}

	// First pass: Create folders and collect files
	err = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if p == path {
			return nil
		}

		dir := filepath.Dir(p)
		parentRemoteID, ok := folderMap[dir]
		if !ok && dir == path {
			parentRemoteID = parentID
		}

		if d.IsDir() {
			// Create folder
			// Check if already exists (optional optimization, but we just create new ones usually)
			newID, err := drive0.CreateFolder(d.Name(), parentRemoteID)
			if err != nil {
				return err
			}
			folderMap[p] = newID
			helpers.InsertFile(newID, d.Name(), parentRemoteID, 0, "folder", "0", false)
		} else {
			info, _ := d.Info()
			filesToUpload = append(filesToUpload, FileEntry{
				Path:     p,
				Size:     info.Size(),
				ParentID: parentRemoteID,
			})
		}
		return nil
	})

	if err != nil {
		fmt.Println("Error walking directory:", err)
		return
	}

	// 2. Schedule uploads
	// Sort files by size? Python does sort by size? Yes.
	// Actually python code sorts parent_id_map by size.

	// We need to update SA map constantly.
	saMap, err := helpers.GetSizeMap()
	if err != nil {
		return
	}

	// Since we are concurrent, we need to be careful with saMap updates.
	// In Python code, it pre-calculates the assignment.

	type UploadJob struct {
		File  FileEntry
		SANum string
	}

	var jobs []UploadJob
	var largeFiles []FileEntry

	// Helper to find best SA
	findSA := func(size int64) string {
		var bestSA string
		var minFreeDiff int64 = -1
		var bestIdx int = -1

		for i, sa := range saMap {
			sizeUsed := sa["size"].(int64)
			free := helpers.MAGIC_SIZE - sizeUsed
			if free >= size {
				if minFreeDiff == -1 || (free - size) < minFreeDiff {
					minFreeDiff = free - size
					bestSA = sa["_id"].(string)
					bestIdx = i
				}
			}
		}

		if bestSA != "" {
			// Update local map to reflect usage
			saMap[bestIdx]["size"] = saMap[bestIdx]["size"].(int64) + size
		}
		return bestSA
	}

	for _, f := range filesToUpload {
		sa := findSA(f.Size)
		if sa == "" {
			largeFiles = append(largeFiles, f)
		} else {
			jobs = append(jobs, UploadJob{File: f, SANum: sa})
		}
	}

	// Execute uploads
	var wg sync.WaitGroup
	sem := make(chan struct{}, helpers.MAX_THREADS)

	// Total size for bar
	var totalSize int64 = 0
	for _, f := range filesToUpload {
		totalSize += f.Size
	}
	bar := progressbar.DefaultBytes(totalSize, "Uploading directory")

	for _, job := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j UploadJob) {
			defer wg.Done()
			defer func() { <-sem }()

			err := performUpload(j.File.Path, j.File.Size, j.File.ParentID, j.SANum, bar)
			if err != nil {
				fmt.Printf("Error uploading %s: %v\n", j.File.Path, err)
			}
		}(job)
	}

	for _, f := range largeFiles {
		// Split upload cannot easily share the single progress bar if it spawns sub-bars or if we use performUpload logic which adds to bar.
		// uploadSplitFile creates its own bar. We should probably suppress it or integrate.
		// For simplicity, we just run it. It might mess up the bar output but functionality works.
		uploadSplitFile(f.Path, f.Size, f.ParentID)
	}

	wg.Wait()
}

func init() {
	rootCmd.AddCommand(uploadCmd)
}
