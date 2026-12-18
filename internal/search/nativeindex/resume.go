package nativeindex

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	platform "desktophub/internal/platform/windows"
)

const checkInterval = 6 * time.Hour

// Only a completed scan can seed a restart. Since is captured before walking
// so that changes during a scan or queued at shutdown are checked again.
type checkpoint struct {
	Scope       string
	Since, Full time.Time
}

func (s *scan) scope() string {
	cfg := s.cfg
	cfg.Roots = s.roots
	cfg.Backend, cfg.Rate, cfg.Paused = "", 0, false
	data, _ := json.Marshal(cfg)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (s *scan) checkpoint(since, full time.Time) error {
	data, err := json.Marshal(checkpoint{Scope: s.scope(), Since: since, Full: full})
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(s.ctx, "INSERT OR REPLACE INTO state(name,value) VALUES('fileIndex',?)", string(data))
	return err
}

func (s *scan) resume() time.Duration {
	var raw []byte
	var last checkpoint
	start := time.Now()
	err := s.DB.QueryRowContext(s.ctx, "SELECT value FROM state WHERE name='fileIndex'").Scan(&raw)
	if err != nil || json.Unmarshal(raw, &last) != nil || last.Scope != s.scope() ||
		last.Since.IsZero() || last.Full.IsZero() || last.Since.After(start) || last.Full.After(start) {
		s.reconcile()
		return checkInterval
	}
	s.mu.Lock()
	s.state.State, s.state.Reused = "检查目录变化", true
	s.mu.Unlock()
	s.publish()
	if err := s.catchUp(last.Since); err != nil {
		s.buffer = nil
		if s.ctx.Err() == nil {
			s.reconcile()
		}
		return checkInterval
	}
	s.issue(s.checkpoint(start, last.Full))
	s.finish()
	// Restarting must not postpone validation by another six hours. Allow
	// startup searches to finish first if the check is already overdue.
	return max(5*time.Minute, time.Until(last.Full.Add(checkInterval)))
}

// Directory writes reveal additions, deletes and renames. We still need the
// periodic full pass for in-place file edits that do not touch the directory.
func (s *scan) catchUp(since time.Time) error {
	changed := []string{}
	check := func(dir string) {
		if info, err := os.Stat(dir); err == nil && info.IsDir() && !info.ModTime().Before(since) {
			changed = append(changed, dir)
		}
	}
	for _, root := range s.roots {
		check(root)
	}
	rows, err := s.DB.QueryContext(s.ctx, "SELECT path FROM files WHERE folder=1")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		if s.allowed(path) {
			check(path)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, dir := range changed {
		if err := s.syncDirectory(dir); err != nil {
			return err
		}
	}
	return s.flush()
}

// Compare only direct children. Descend recursively only for newly found
// folders, not for every sibling of a changed file.
func (s *scan) syncDirectory(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type child struct {
		path           string
		folder         bool
		size, modified int64
	}
	prefix := strings.TrimRight(fold(dir), "\\")
	rows, err := s.DB.QueryContext(s.ctx, `SELECT key,path,folder,bytes,modified FROM files
		WHERE key>=? AND key<? AND instr(substr(key,length(?)+1),'\')=0`, prefix+"\\", prefix+"]", prefix+"\\")
	if err != nil {
		return err
	}
	defer rows.Close()
	old := make(map[string]child)
	for rows.Next() {
		var key string
		var item child
		if err := rows.Scan(&key, &item.path, &item.folder, &item.size, &item.modified); err != nil {
			return err
		}
		old[key] = item
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		p := filepath.Join(dir, entry.Name())
		if s.excluded(p) || !platform.SafeEntry(p, s.cfg.Hidden) {
			continue
		}
		key := fold(p)
		prev, exists := old[key]
		delete(old, key)
		info, err := entry.Info()
		if err != nil {
			s.skipped++
			continue
		}
		if exists && prev.folder && !info.IsDir() {
			if err := s.remove(key); err != nil {
				return err
			}
		}
		if info.IsDir() && (!prev.folder || prev.path != p) {
			if err := s.walk(p, false); err != nil {
				return err
			}
		} else if !exists || prev.path != p || prev.folder != info.IsDir() || prev.modified != info.ModTime().Unix() || prev.size != info.Size() {
			if err := s.add(p, info); err != nil {
				return err
			}
		}
	}
	for key := range old {
		if err := s.remove(key); err != nil {
			return err
		}
	}
	return nil
}
