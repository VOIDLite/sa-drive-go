package helpers

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/oauth2/google"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

type SADrive struct {
	Service *drive.Service
	SANum   string
}

func NewSADrive(saNum string) (*SADrive, error) {
	accountsPath, err := GetAccountsPath()
	if err != nil {
		return nil, err
	}

	jsonPath := filepath.Join(accountsPath, fmt.Sprintf("%s.json", saNum))
	b, err := os.ReadFile(jsonPath)
	if err != nil {
		return nil, fmt.Errorf("unable to read client secret file: %v", err)
	}

	config, err := google.JWTConfigFromJSON(b, drive.DriveScope)
	if err != nil {
		return nil, fmt.Errorf("unable to parse client secret file to config: %v", err)
	}

	client := config.Client(context.Background())

	srv, err := drive.NewService(context.Background(), option.WithHTTPClient(client))
	if err != nil {
		return nil, fmt.Errorf("unable to retrieve Drive client: %v", err)
	}

	return &SADrive{
		Service: srv,
		SANum:   saNum,
	}, nil
}

func (s *SADrive) ListFiles(parentID string) ([]*drive.File, error) {
	q := fmt.Sprintf("'%s' in parents and trashed=false", parentID)
	var files []*drive.File
	pageToken := ""
	for {
		call := s.Service.Files.List().Q(q).Fields("nextPageToken, files(id, name, parents, size, mimeType)").PageToken(pageToken)
		r, err := call.Do()
		if err != nil {
			return nil, err
		}
		files = append(files, r.Files...)
		pageToken = r.NextPageToken
		if pageToken == "" {
			break
		}
	}
	return files, nil
}

func (s *SADrive) CreateFolder(name string, parentID string) (string, error) {
	f := &drive.File{
		Name:     name,
		Parents:  []string{parentID},
		MimeType: "application/vnd.google-apps.folder",
	}
	file, err := s.Service.Files.Create(f).Fields("id").Do()
	if err != nil {
		return "", err
	}
	return file.Id, nil
}

type ProgressReader struct {
	io.Reader
	Callback func(int64)
}

func (r *ProgressReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.Callback(int64(n))
	}
	return n, err
}

func (s *SADrive) UploadFile(filename string, parentID string, content io.Reader, progressCallback func(int64)) (*drive.File, error) {
	f := &drive.File{
		Name:    filename,
		Parents: []string{parentID},
	}

	var r io.Reader = content
	if progressCallback != nil {
		r = &ProgressReader{
			Reader:   content,
			Callback: progressCallback,
		}
	}

	// Resumable upload is handled automatically by the library if the reader supports it or if we provide Media.
	file, err := s.Service.Files.Create(f).Media(r).Fields("id, name, parents, size").Do()
	if err != nil {
		return nil, err
	}
	return file, nil
}

func (s *SADrive) Rename(fileID string, newName string) (*drive.File, error) {
	f := &drive.File{
		Name: newName,
	}
	file, err := s.Service.Files.Update(fileID, f).Fields("id, name").Do()
	if err != nil {
		return nil, err
	}
	return file, nil
}

func (s *SADrive) Share(fileID string) (string, error) {
	perm := &drive.Permission{
		Type: "anyone",
		Role: "reader",
	}
	_, err := s.Service.Permissions.Create(fileID, perm).Do()
	if err != nil {
		return "", err
	}

	// Get webViewLink or webContentLink
	f, err := s.Service.Files.Get(fileID).Fields("webViewLink").Do()
	if err != nil {
		return "", err
	}
	return f.WebViewLink, nil
}

func (s *SADrive) DeleteFile(fileID string) error {
	return s.Service.Files.Delete(fileID).Do()
}

func (s *SADrive) Unshare(fileID string) error {
	// Need to find the permission ID for "anyone"
	perms, err := s.Service.Permissions.List(fileID).Do()
	if err != nil {
		return err
	}

	for _, p := range perms.Permissions {
		if p.Type == "anyone" {
			return s.Service.Permissions.Delete(fileID, p.Id).Do()
		}
	}
	return nil
}

func (s *SADrive) GetUsedSpace() (int64, error) {
	about, err := s.Service.About.Get().Fields("storageQuota").Do()
	if err != nil {
		return 0, err
	}
	return about.StorageQuota.Usage, nil
}
