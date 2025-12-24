package store

import (
	"database/sql"
	"fmt"
	"log"

	_ "modernc.org/sqlite"
)

// InitDB 初始化 SQLite 数据库
func InitDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open db error: %v", err)
	}

	// 创建统计表
	statsTable := `
	CREATE TABLE IF NOT EXISTS alert_stats (
		key TEXT PRIMARY KEY,
		count INTEGER DEFAULT 0,
		last_seen DATETIME,
		webhook_name TEXT,
		source TEXT,
		title TEXT
	);`

	if _, err := db.Exec(statsTable); err != nil {
		return nil, fmt.Errorf("create alert_stats table error: %v", err)
	}

	// 创建静默表
	silenceTable := `
	CREATE TABLE IF NOT EXISTS alert_silences (
		id TEXT PRIMARY KEY,
		webhook_name TEXT,
		fingerprint TEXT,
		start_at DATETIME,
		end_at DATETIME,
		created_at DATETIME,
		created_by TEXT,
		comment TEXT
	);`

	if _, err := db.Exec(silenceTable); err != nil {
		return nil, fmt.Errorf("create alert_silences table error: %v", err)
	}

	log.Printf("数据库初始化成功: %s", path)
	return db, nil
}
