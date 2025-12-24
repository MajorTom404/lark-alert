package store

import (
	"database/sql"
	"log"
	"sort"
	"sync"
	"time"
)

// StatMeta 告警统计的元信息
type StatMeta struct {
	WebhookName string
	Source      string
	Title       string
}

// StatEntry 单条统计记录
type StatEntry struct {
	Key         string    `json:"key"`
	Count       int       `json:"count"`
	LastSeen    time.Time `json:"lastSeen"`
	WebhookName string    `json:"webhookName"`
	Source      string    `json:"source"`
	Title       string    `json:"title"`
}

// StatsStore 使用 SQLite 存储统计数据
type StatsStore struct {
	db *sql.DB
	mu sync.RWMutex // 数据库本身是并发安全的，但为了保证内存操作的一致性（如果未来需要缓存）保留这个
}

// NewStatsStore 创建新的统计存储
func NewStatsStore(db *sql.DB) *StatsStore {
	return &StatsStore{
		db: db,
	}
}

// Increment 计数 +1
func (s *StatsStore) Increment(key string, meta StatMeta) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	query := `
	INSERT INTO alert_stats (key, count, last_seen, webhook_name, source, title)
	VALUES (?, 1, ?, ?, ?, ?)
	ON CONFLICT(key) DO UPDATE SET
		count = count + 1,
		last_seen = excluded.last_seen,
		webhook_name = CASE WHEN excluded.webhook_name != '' THEN excluded.webhook_name ELSE webhook_name END,
		source = CASE WHEN excluded.source != '' THEN excluded.source ELSE source END,
		title = CASE WHEN excluded.title != '' THEN excluded.title ELSE title END
	RETURNING count;
	`

	var count int
	err := s.db.QueryRow(query, key, time.Now(), meta.WebhookName, meta.Source, meta.Title).Scan(&count)
	if err != nil {
		log.Printf("更新统计数据失败: %v", err)
		return 0
	}

	return count
}

// List 列出统计数据（可选按 webhook 过滤）
func (s *StatsStore) List(webhookName string, limit int) []StatEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var query string
	var args []interface{}

	if webhookName != "" {
		query = "SELECT key, count, last_seen, webhook_name, source, title FROM alert_stats WHERE webhook_name = ?"
		args = append(args, webhookName)
	} else {
		query = "SELECT key, count, last_seen, webhook_name, source, title FROM alert_stats"
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		log.Printf("查询统计数据失败: %v", err)
		return nil
	}
	defer rows.Close()

	var result []StatEntry
	for rows.Next() {
		var e StatEntry
		err := rows.Scan(&e.Key, &e.Count, &e.LastSeen, &e.WebhookName, &e.Source, &e.Title)
		if err != nil {
			log.Printf("扫描统计数据行失败: %v", err)
			continue
		}
		result = append(result, e)
	}

	// 内存中排序，或者也可以在 SQL 中完成 (ORDER BY count DESC, last_seen DESC)
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count == result[j].Count {
			return result[i].LastSeen.After(result[j].LastSeen)
		}
		return result[i].Count > result[j].Count
	})

	if limit > 0 && len(result) > limit {
		return result[:limit]
	}
	return result
}

// Delete 删除单条统计
func (s *StatsStore) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec("DELETE FROM alert_stats WHERE key = ?", key)
	if err != nil {
		log.Printf("删除统计数据失败: %v", err)
	}
}

// Clear 清空全部统计
func (s *StatsStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec("DELETE FROM alert_stats")
	if err != nil {
		log.Printf("清空统计数据失败: %v", err)
	}
}
