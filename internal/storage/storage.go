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
	"sync/atomic"
)

//go:embed *.sql
var migrations embed.FS

type DB struct {
	*sql.DB
	pulses atomic.Uint32
}

func Open(root string) (*DB, error) {
	// SQLite resets connection-local settings on reconnect. Apply them to
	// every handle, including the one used while a scan owns its connection.
	const options = "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=trusted_schema(OFF)"
	db, e := sql.Open("sqlite", filepath.Join(root, "hub.db")+options)
	if e != nil {
		return nil, e
	}
	// A full index scan reserves one connection between short transactions.
	// Keep the other available for searches, scheduling and activity logging.
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	if e = migrate(db); e != nil {
		db.Close()
		return nil, e
	}
	return &DB{DB: db}, nil
}
func migrate(db *sql.DB) error {
	if _, e := db.Exec("PRAGMA journal_mode=WAL"); e != nil {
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
		return
	}
	// High-frequency pulse samples have a separate retention window. Keep
	// old settings, session changes, and unrelated activity untouched.
	if event == "保活输入" && d.pulses.Add(1)%128 == 1 {
		if _, err := d.Exec("DELETE FROM activity WHERE event='保活输入' AND id <= (SELECT id FROM activity WHERE event='保活输入' ORDER BY id DESC LIMIT 1 OFFSET 4096)"); err != nil {
			slog.Warn("清理过期保活输入记录失败", "err", err)
		}
	}
}

type Entry struct{ Stamp, Event, Detail string }

func (d *DB) History() []Entry {
	entries, _ := d.history("SELECT stamp,event,detail FROM activity ORDER BY id DESC LIMIT 100")
	return entries
}

func (d *DB) PowerHistory() ([]Entry, error) {
	return d.history("SELECT stamp,event,detail FROM activity WHERE event IN ('保活','保活输入','保活会话','保活配置','会话通知不可用','程序启动') ORDER BY id DESC LIMIT 100")
}

func (d *DB) history(query string) ([]Entry, error) {
	list := []Entry{}
	rows, e := d.Query(query)
	if e != nil {
		return list, e
	}
	defer rows.Close()
	for rows.Next() {
		var a Entry
		if err := rows.Scan(&a.Stamp, &a.Event, &a.Detail); err != nil {
			return list, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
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
