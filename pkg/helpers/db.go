package helpers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
)

var db *sql.DB

func GetConnection() (*sql.DB, error) {
	if db != nil {
		return db, nil
	}

	dbPath, err := GetDatabasePath()
	if err != nil {
		return nil, err
	}

	// Add busy_timeout to avoid locked database errors during concurrent access
	dsn := fmt.Sprintf("%s?_busy_timeout=5000", dbPath)
	db, err = sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}

	// Create tables if not exist
	createFileMap := `
	CREATE TABLE IF NOT EXISTS file_map (
		_id TEXT PRIMARY KEY,
		file_name TEXT,
		parent_id TEXT,
		file_size INTEGER,
		type TEXT,
		service_acc_num TEXT,
		shared INTEGER
	);`

	createSaSizeMap := `
	CREATE TABLE IF NOT EXISTS sa_size_map (
		_id TEXT PRIMARY KEY,
		size INTEGER,
		email TEXT
	);`

	_, err = db.Exec(createFileMap)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(createSaSizeMap)
	if err != nil {
		return nil, err
	}

	return db, nil
}

func InsertFile(fileID, fileName, parentID string, fileSize int64, fileType, serviceAccNum string, shared bool) error {
	conn, err := GetConnection()
	if err != nil {
		return err
	}

	sharedInt := 0
	if shared {
		sharedInt = 1
	}

	_, err = conn.Exec(`INSERT INTO file_map (_id, file_name, parent_id, file_size, type, service_acc_num, shared) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		fileID, fileName, parentID, fileSize, fileType, serviceAccNum, sharedInt)
	if err != nil {
		return err
	}

	return AddSize(serviceAccNum, fileSize, false)
}

func GetFileDetails(fileID string) (map[string]interface{}, error) {
	conn, err := GetConnection()
	if err != nil {
		return nil, err
	}

	row := conn.QueryRow("SELECT * FROM file_map WHERE _id = ?", fileID)

	var _id, fileName, parentID, fileType, serviceAccNum string
	var fileSize int64
	var shared int

	err = row.Scan(&_id, &fileName, &parentID, &fileSize, &fileType, &serviceAccNum, &shared)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	return map[string]interface{}{
		"_id":             _id,
		"file_name":       fileName,
		"parent_id":       parentID,
		"file_size":       fileSize,
		"type":            fileType,
		"service_acc_num": serviceAccNum,
		"shared":          shared == 1,
	}, nil
}

func InsertSizeMap(saNum string, size int64) error {
	accountsPath, err := GetAccountsPath()
	if err != nil {
		return err
	}

	filePath := filepath.Join(accountsPath, fmt.Sprintf("%s.json", saNum))
	content, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}

	var creds struct {
		ClientEmail string `json:"client_email"`
	}
	if err := json.Unmarshal(content, &creds); err != nil {
		return err
	}

	conn, err := GetConnection()
	if err != nil {
		return err
	}

	_, err = conn.Exec("INSERT INTO sa_size_map (_id, size, email) VALUES (?, ?, ?)", saNum, size, creds.ClientEmail)
	return err
}

func GetSASizeTaken(saNum string) (map[string]interface{}, error) {
	conn, err := GetConnection()
	if err != nil {
		return nil, err
	}

	row := conn.QueryRow("SELECT * FROM sa_size_map WHERE _id = ?", saNum)

	var _id, email string
	var size int64

	err = row.Scan(&_id, &size, &email)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	return map[string]interface{}{
		"_id":   _id,
		"size":  size,
		"email": email,
	}, nil
}

func AddSize(saNum string, size int64, syncing bool) error {
	if syncing {
		conn, err := GetConnection()
		if err != nil {
			return err
		}
		_, err = conn.Exec("UPDATE sa_size_map SET size = ? WHERE _id = ?", size, saNum)
		return err
	}

	record, err := GetSASizeTaken(saNum)
	if err != nil {
		return err
	}

	if record == nil {
		return InsertSizeMap(saNum, size)
	}

	newSize := record["size"].(int64) + size
	conn, err := GetConnection()
	if err != nil {
		return err
	}
	_, err = conn.Exec("UPDATE sa_size_map SET size = ? WHERE _id = ?", newSize, saNum)
	return err
}

func GetSizeMap() ([]map[string]interface{}, error) {
	conn, err := GetConnection()
	if err != nil {
		return nil, err
	}

	rows, err := conn.Query("SELECT * FROM sa_size_map")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []map[string]interface{}
	for rows.Next() {
		var _id, email string
		var size int64
		if err := rows.Scan(&_id, &size, &email); err != nil {
			return nil, err
		}
		results = append(results, map[string]interface{}{
			"_id":   _id,
			"size":  size,
			"email": email,
		})
	}
	return results, nil
}

func FindChildren(parentID string) ([]map[string]interface{}, error) {
	conn, err := GetConnection()
	if err != nil {
		return nil, err
	}

	rows, err := conn.Query("SELECT * FROM file_map WHERE parent_id = ?", parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []map[string]interface{}
	for rows.Next() {
		var _id, fileName, parentID, fileType, serviceAccNum string
		var fileSize int64
		var shared int

		if err := rows.Scan(&_id, &fileName, &parentID, &fileSize, &fileType, &serviceAccNum, &shared); err != nil {
			return nil, err
		}

		results = append(results, map[string]interface{}{
			"_id":             _id,
			"file_name":       fileName,
			"parent_id":       parentID,
			"file_size":       fileSize,
			"type":            fileType,
			"service_acc_num": serviceAccNum,
			"shared":          shared == 1,
		})
	}
	return results, nil
}

func DeleteFile(fileID string) error {
	details, err := GetFileDetails(fileID)
	if err != nil || details == nil {
		return err
	}

	conn, err := GetConnection()
	if err != nil {
		return err
	}

	_, err = conn.Exec("DELETE FROM file_map WHERE _id = ?", fileID)
	if err != nil {
		return err
	}

	return RemoveSize(details["service_acc_num"].(string), details["file_size"].(int64))
}

func RemoveSize(saNum string, size int64) error {
	record, err := GetSASizeTaken(saNum)
	if err != nil {
		return err
	}
	if record == nil {
		return InsertSizeMap(saNum, 0)
	}

	newSize := record["size"].(int64) - size
	conn, err := GetConnection()
	if err != nil {
		return err
	}
	_, err = conn.Exec("UPDATE sa_size_map SET size = ? WHERE _id = ?", newSize, saNum)
	return err
}

func SearchForFileContains(value string) ([]map[string]interface{}, error) {
    conn, err := GetConnection()
    if err != nil {
        return nil, err
    }

    pattern := "%" + value + "%"
    rows, err := conn.Query("SELECT * FROM file_map WHERE file_name LIKE ?", pattern)
    if err != nil {
        return nil, err
    }
    defer rows.Close()

    var results []map[string]interface{}
    for rows.Next() {
        var _id, fileName, parentID, fileType, serviceAccNum string
        var fileSize int64
        var shared int

        if err := rows.Scan(&_id, &fileName, &parentID, &fileSize, &fileType, &serviceAccNum, &shared); err != nil {
            return nil, err
        }

        results = append(results, map[string]interface{}{
            "_id":             _id,
            "file_name":       fileName,
            "parent_id":       parentID,
            "file_size":       fileSize,
            "type":            fileType,
            "service_acc_num": serviceAccNum,
            "shared":          shared == 1,
        })
    }
    return results, nil
}

func RenameFile(fileID string, newName string) error {
	conn, err := GetConnection()
	if err != nil {
		return err
	}
	_, err = conn.Exec("UPDATE file_map SET file_name = ? WHERE _id = ?", newName, fileID)
	return err
}

func ShareFile(fileID string, shared bool) error {
	conn, err := GetConnection()
	if err != nil {
		return err
	}
	sharedInt := 0
	if shared {
		sharedInt = 1
	}
	_, err = conn.Exec("UPDATE file_map SET shared = ? WHERE _id = ?", sharedInt, fileID)
	return err
}
