package store

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"
)

// SilenceEntry represents a suppressed alert rule
type SilenceEntry struct {
	ID          string    `json:"id"`
	WebhookName string    `json:"webhookName,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	StartAt     time.Time `json:"startAt"`
	EndAt       time.Time `json:"endAt"`
	CreatedAt   time.Time `json:"createdAt"`
	CreatedBy   string    `json:"createdBy,omitempty"`
	Comment     string    `json:"comment,omitempty"`
}

// SilenceStore manages alert silences using SQLite
type SilenceStore struct {
	db *sql.DB
	mu sync.RWMutex
}

// NewSilenceStore creates a new SilenceStore
func NewSilenceStore(db *sql.DB) *SilenceStore {
	return &SilenceStore{
		db: db,
	}
}

// Add creates a new silence
func (s *SilenceStore) Add(entry SilenceEntry) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entry.ID == "" {
		entry.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now()
	}
	if entry.StartAt.IsZero() {
		entry.StartAt = time.Now()
	}

	query := `
	INSERT INTO alert_silences (id, webhook_name, fingerprint, start_at, end_at, created_at, created_by, comment)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := s.db.Exec(query, entry.ID, entry.WebhookName, entry.Fingerprint, entry.StartAt, entry.EndAt, entry.CreatedAt, entry.CreatedBy, entry.Comment)
	if err != nil {
		log.Printf("添加静默规则失败: %v", err)
		return ""
	}

	return entry.ID
}

// List returns all active silences
func (s *SilenceStore) List() []SilenceEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	query := `SELECT id, webhook_name, fingerprint, start_at, end_at, created_at, created_by, comment 
	          FROM alert_silences WHERE end_at > ?`

	rows, err := s.db.Query(query, now)
	if err != nil {
		log.Printf("查询静默规则失败: %v", err)
		return nil
	}
	defer rows.Close()

	var result []SilenceEntry
	for rows.Next() {
		var e SilenceEntry
		err := rows.Scan(&e.ID, &e.WebhookName, &e.Fingerprint, &e.StartAt, &e.EndAt, &e.CreatedAt, &e.CreatedBy, &e.Comment)
		if err != nil {
			log.Printf("扫描静默规则行失败: %v", err)
			continue
		}
		result = append(result, e)
	}
	return result
}

// Delete removes a silence by ID
func (s *SilenceStore) Delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec("DELETE FROM alert_silences WHERE id = ?", id)
	if err != nil {
		log.Printf("删除静默规则失败: %v", err)
	}
}

// IsSilenced checks if an alert should be suppressed
func (s *SilenceStore) IsSilenced(webhookName string, fingerprint string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()

	// 这里我们查询当前所有生效的静默规则并在内存中匹配，
	// 这样可以复用之前的匹配逻辑，同时也支持 SQL 级别的基本过滤
	query := `SELECT webhook_name, fingerprint FROM alert_silences WHERE start_at <= ? AND end_at >= ?`
	rows, err := s.db.Query(query, now, now)
	if err != nil {
		log.Printf("检查静默规则失败: %v", err)
		return false
	}
	defer rows.Close()

	for rows.Next() {
		var wn, fp sql.NullString
		if err := rows.Scan(&wn, &fp); err != nil {
			continue
		}

		// 匹配逻辑保持一致
		matchFingerprint := !fp.Valid || fp.String == "" || fp.String == fingerprint
		matchWebhook := !wn.Valid || wn.String == "" || wn.String == webhookName

		if matchFingerprint && matchWebhook {
			return true
		}
	}
	return false
}

// Prune removes expired silences
func (s *SilenceStore) Prune() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.Exec("DELETE FROM alert_silences WHERE end_at <= ?", time.Now())
	if err != nil {
		log.Printf("清理过期静默规则失败: %v", err)
		return 0
	}
	count, _ := res.RowsAffected()
	return int(count)
}
