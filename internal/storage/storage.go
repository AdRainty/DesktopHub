package storage

import (
	"database/sql"
	"embed"
	"fmt"
	"log/slog"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"sync"
)

//go:embed *.sql
var migrations embed.FS

type DB struct{ *sql.DB }

func Open(root string) (*DB, error) {
	db, e := sql.Open("sqlite", filepath.Join(root, "hub.db"))
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if e = migrate(db); e != nil {
		db.Close()
		return nil, e
	}
	return &DB{db}, nil
}
func migrate(db *sql.DB) error {
	if _, e := db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA trusted_schema=OFF;"); e != nil {
		return e
	}
	var n int
	if e := db.QueryRow("PRAGMA user_version").Scan(&n); e != nil {
		return e
	}
	files, _ := migrations.ReadDir(".")
	if n > len(files) {
		return fmt.Errorf("数据库版本过新 %d", n)
	}
	for i, f := range files {
		if i < n {
			continue
		}
		b, e := migrations.ReadFile(f.Name())
		if e != nil {
			return e
		}
		tx, e := db.Begin()
		if e != nil {
			return e
		}
		if _, e = tx.Exec(string(b) + fmt.Sprintf("\nPRAGMA user_version=%d;", i+1)); e != nil {
			tx.Rollback()
			return e
		}
		if e = tx.Commit(); e != nil {
			return e
		}
	}
	return nil
}
func (d *DB) Record(event, detail string) {
	slog.Info(event, "detail", detail)
	if _, e := d.Exec("INSERT INTO activity(event,detail) VALUES(?,?)", event, detail); e != nil {
		slog.Error("记录失败", "err", e)
	}
}

type Entry struct{ Stamp, Event, Detail string }

func (d *DB) History() []Entry {
	list := []Entry{}
	rows, e := d.Query("SELECT stamp,event,detail FROM activity ORDER BY id DESC LIMIT 100")
	if e != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var a Entry
		if rows.Scan(&a.Stamp, &a.Event, &a.Detail) == nil {
			list = append(list, a)
		}
	}
	return list
}

type Log struct {
	Path string
	mu   sync.Mutex
}

func (l *Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f, e := os.Stat(l.Path); e == nil && f.Size() >= 2<<20 {
		if err := os.Rename(l.Path, l.Path+".1"); err != nil {
			return 0, err
		}
	}
	f, e := os.OpenFile(l.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	return f.Write(p)
}
