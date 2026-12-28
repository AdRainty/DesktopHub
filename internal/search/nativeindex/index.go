package nativeindex

import (
	"context"
	"database/sql"
	"desktophub/internal/config"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/search"
	"desktophub/internal/startup"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Status struct {
	State, Issue            string
	Count, Scanned, Skipped int
	Roots                   []string
	Reused                  bool
}
type Index struct {
	DB     *sql.DB
	Data   string
	Notify func()
	mu     sync.RWMutex
	state  Status
	ctl    sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func (i *Index) Status() Status { i.mu.RLock(); defer i.mu.RUnlock(); return i.state }
func (i *Index) stop() {
	if i.cancel != nil {
		i.cancel()
		<-i.done
		i.cancel = nil
	}
}
func (i *Index) Close() { i.ctl.Lock(); defer i.ctl.Unlock(); i.stop() }
func (i *Index) publish() {
	if i.Notify != nil {
		i.Notify()
	}
}
func (i *Index) issue(e error) {
	if e != nil && !errors.Is(e, context.Canceled) {
		i.mu.Lock()
		i.state.Issue = e.Error()
		i.mu.Unlock()
	}
}
func (i *Index) Start(ctx context.Context, c config.Index, clear bool) error {
	i.ctl.Lock()
	defer i.ctl.Unlock()
	i.stop()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if clear {
		if _, e := i.DB.Exec("DELETE FROM state WHERE name='fileIndex'; DELETE FROM files"); e != nil {
			return e
		}
	}
	roots := c.Roots
	if len(roots) == 0 {
		roots = platform.DefaultRoots()
	}
	n := 0
	if e := i.DB.QueryRow("SELECT count(*) FROM files").Scan(&n); e != nil {
		return e
	}
	i.mu.Lock()
	i.state = Status{State: "准备索引", Count: n, Roots: roots}
	if c.Paused {
		i.state.State = "已暂停"
	}
	i.mu.Unlock()
	if c.Paused {
		i.publish()
		return nil
	}
	sub, cancel := context.WithCancel(ctx)
	i.cancel = cancel
	i.done = make(chan struct{})
	go func() { defer close(i.done); i.loop(sub, c, roots) }()
	return nil
}
func under(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimRight(dir, "\\")+"\\")
}
func fold(s string) string { return strings.ToLower(filepath.Clean(s)) }

type scan struct {
	*Index
	cfg            config.Index
	ctx            context.Context
	dirs, ext      map[string]bool
	roots          []string
	self           string
	buffer         []row
	scanConn       *sql.Conn // owns temp.seen for the duration of one full scan
	lastScanIssue  string
	count, skipped int
}

func (i *Index) loop(ctx context.Context, c config.Index, roots []string) {
	done := startup.Begin("目录监听与首次索引校验")
	s := &scan{Index: i, cfg: c, ctx: ctx, dirs: map[string]bool{}, ext: map[string]bool{}, self: fold(i.Data)}
	for _, v := range c.Exclude {
		s.dirs[fold(v)] = true
	}
	for _, v := range c.Extensions {
		s.ext[strings.TrimPrefix(strings.ToLower(v), ".")] = true
	}
	var workers sync.WaitGroup
	events := make(chan string, 4096)
	overflow := make(chan struct{}, 1)
	for _, root := range roots {
		root = filepath.Clean(root)
		if !platform.SafeRoot(root) || under(fold(root), s.self) {
			i.issue(fmt.Errorf("已跳过不可用或重解析目录 %s", root))
			continue
		}
		s.roots = append(s.roots, root)
		workers.Add(1)
		go func() {
			defer workers.Done()
			e := platform.Watch(ctx, root, func(p string) {
				if p != "" && under(fold(p), s.self) {
					return
				}
				if p != "" {
					select {
					case events <- p:
						return
					default:
					}
				}
				select {
				case overflow <- struct{}{}:
				default:
				}
			})
			if e != nil {
				i.issue(fmt.Errorf("目录监听失败 %w", e))
				i.publish()
			}
		}()
	}
	defer workers.Wait()
	// Start watching before checking changes made while the app was closed.
	next := s.resume()
	if err := ctx.Err(); err != nil {
		done(err)
		return
	}
	if issue := i.Status().Issue; issue != "" {
		done(errors.New(issue))
	} else {
		done(nil)
	}
	period := time.NewTimer(next)
	defer period.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-period.C:
			s.reconcile()
			period.Reset(checkInterval)
		case <-overflow:
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				s.reconcile()
				period.Reset(checkInterval)
			}
		case p := <-events:
			batch := map[string]string{fold(p): p}
			timer := time.NewTimer(220 * time.Millisecond)
		collect:
			for len(batch) < 1024 {
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					break collect
				case p = <-events:
					batch[fold(p)] = p
				}
			}
			timer.Stop()
			for _, path := range batch {
				if ctx.Err() != nil {
					return
				}
				i.issue(s.refresh(path))
			}
			i.issue(s.flush())
			s.finish()
		}
	}
}
func (s *scan) excluded(p string) bool {
	name := strings.ToLower(filepath.Base(p))
	return s.dirs[name] || s.dirs[fold(p)] || (!s.cfg.Hidden && strings.HasPrefix(name, ".")) || under(fold(p), s.self)
}
func (s *scan) allowed(p string) bool {
	for _, root := range s.roots {
		if !under(fold(p), fold(root)) {
			continue
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || !filepath.IsLocal(rel) || !platform.SafeRoot(root) {
			continue
		}
		curr := root
		ok := true
		for _, part := range strings.Split(rel, "\\") {
			curr = filepath.Join(curr, part)
			if s.excluded(curr) || !platform.SafeEntry(curr, s.cfg.Hidden) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
func (s *scan) refresh(p string) error {
	if !s.allowed(p) {
		return s.remove(fold(p))
	}
	f, e := os.Stat(p)
	if e != nil {
		return e
	}
	if f.IsDir() {
		return s.walk(p, false)
	}
	return s.add(p, f)
}
func (s *scan) remove(key string) error {
	_, err := s.DB.ExecContext(s.ctx, "DELETE FROM files WHERE key=? OR (key>=? AND key<?)", key, key+"\\", key+"]")
	return err
}

func (s *scan) reconcile() {
	s.mu.Lock()
	if s.state.Issue == s.lastScanIssue {
		s.state.Issue = ""
	}
	s.state.State = "扫描中"
	s.state.Reused = false
	s.state.Scanned = 0
	s.state.Skipped = 0
	s.mu.Unlock()
	s.publish()
	s.count = 0
	s.skipped = 0
	started := time.Now()
	// A partial scan must not become the basis for the next startup.
	_, err := s.DB.ExecContext(s.ctx, "DELETE FROM state WHERE name='fileIndex'")
	if err == nil {
		err = s.scanFiles()
	}
	if err == nil {
		err = s.checkpoint(started, time.Now())
	}
	s.buffer = nil
	if err != nil && s.ctx.Err() == nil {
		issue := fmt.Errorf("文件索引扫描失败：%w", err)
		s.lastScanIssue = issue.Error()
		s.issue(issue)
		slog.Warn("文件索引扫描失败", "scanned", s.count, "err", err)
	}
	s.finish()
}

func (s *scan) scanFiles() error {
	// TEMP tables belong to a physical SQLite connection. Keep it across
	// batches, but never hold a write transaction while walking or sleeping.
	conn, err := s.DB.Conn(s.ctx)
	if err != nil {
		return err
	}
	s.scanConn = conn
	defer func() {
		s.scanConn = nil
		// A pause cancels s.ctx. Release any temporary data before returning
		// this connection to the pool, even if a batch was interrupted.
		_, _ = conn.ExecContext(context.Background(), "DROP TABLE IF EXISTS temp.seen")
		conn.Close()
	}()
	if _, err := conn.ExecContext(s.ctx, "DROP TABLE IF EXISTS temp.seen; CREATE TEMP TABLE seen(key TEXT PRIMARY KEY) WITHOUT ROWID"); err != nil {
		return err
	}
	for _, root := range s.roots {
		if err := s.walk(root, true); err != nil {
			return err
		}
	}
	if e := s.flush(); e != nil {
		return e
	}
	_, err = conn.ExecContext(s.ctx, "DELETE FROM files WHERE key NOT IN (SELECT key FROM temp.seen)")
	return err
}
func (s *scan) finish() {
	if s.ctx.Err() != nil {
		return
	}
	var n int
	s.issue(s.DB.QueryRowContext(s.ctx, "SELECT count(*) FROM files").Scan(&n))
	s.mu.Lock()
	s.state.State = "监听中"
	if len(s.roots) == 0 {
		s.state.State = "无可用目录"
	}
	s.state.Count = n
	s.state.Scanned = s.count
	s.state.Skipped = s.skipped
	s.mu.Unlock()
	s.publish()
}
func (s *scan) walk(root string, skipRoot bool) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if e := s.ctx.Err(); e != nil {
			return e
		}
		if err != nil {
			s.skipped++
			return nil
		}
		if p == root && skipRoot {
			if !platform.SafeRoot(p) {
				return fs.SkipDir
			}
			return nil
		}
		if s.excluded(p) || !platform.SafeEntry(p, s.cfg.Hidden) {
			s.skipped++
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, e := d.Info()
		if e != nil {
			s.skipped++
			return nil
		}
		return s.add(p, info)
	})
}

type row struct {
	key, path, name, ext string
	folder               bool
	size, modified       int64
	phonetic             string
}

func (s *scan) add(p string, f fs.FileInfo) error {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")
	if !f.IsDir() && s.ext[ext] {
		s.skipped++
		if s.scanConn == nil {
			_, e := s.DB.ExecContext(s.ctx, "DELETE FROM files WHERE key=?", fold(p))
			return e
		}
		return nil
	}
	if f.IsDir() {
		ext = ""
	}
	s.buffer = append(s.buffer, row{fold(p), p, strings.ToLower(f.Name()), ext, f.IsDir(), f.Size(), f.ModTime().Unix(), search.Phonetic(f.Name())})
	if len(s.buffer) >= min(200, max(10, s.cfg.Rate/5)) {
		return s.flush()
	}
	return nil
}
func (s *scan) flush() error {
	batch := s.buffer
	s.buffer = nil
	if len(batch) == 0 {
		return nil
	}
	begin := s.DB.BeginTx
	if s.scanConn != nil {
		begin = s.scanConn.BeginTx
	}
	tx, e := begin(s.ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	stmt, e := tx.PrepareContext(s.ctx, `INSERT INTO files VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET path=excluded.path,name=excluded.name,ext=excluded.ext,folder=excluded.folder,bytes=excluded.bytes,modified=excluded.modified,phonetic=excluded.phonetic WHERE path<>excluded.path OR modified<>excluded.modified OR bytes<>excluded.bytes OR folder<>excluded.folder`)
	if e != nil {
		return e
	}
	defer stmt.Close()
	for _, v := range batch {
		if _, e = stmt.ExecContext(s.ctx, v.key, v.path, v.name, v.ext, v.folder, v.size, v.modified, v.phonetic); e != nil {
			return e
		}
		if s.scanConn != nil {
			if _, e = tx.ExecContext(s.ctx, "INSERT OR IGNORE INTO temp.seen VALUES(?)", v.key); e != nil {
				return e
			}
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	prev := s.count
	s.count += len(batch)
	s.mu.Lock()
	s.state.Scanned = s.count
	s.state.Skipped = s.skipped
	s.mu.Unlock()
	if s.scanConn != nil && prev/s.cfg.Rate != s.count/s.cfg.Rate {
		s.publish()
	}
	if len(batch) >= 10 {
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-time.After(time.Second * time.Duration(len(batch)) / time.Duration(s.cfg.Rate)):
		}
	}
	return nil
}
func (i *Index) Search(ctx context.Context, raw string, limit int) []search.Item {
	q := search.Parse(raw)
	args := []any{}
	query := "SELECT path,folder,bytes,modified FROM files WHERE 1"
	if q.Ext != "" {
		query += " AND ext=?"
		args = append(args, q.Ext)
	}
	if q.Text != "" {
		query += " AND (instr(key,?)>0 OR instr(phonetic,?)>0) ORDER BY name=? DESC, instr(name,?)=1 DESC, length(name)"
		args = append(args, q.Text, q.Text, q.Text, q.Text)
	} else {
		query += " ORDER BY modified DESC"
	}
	rows, e := i.DB.QueryContext(ctx, query+" LIMIT ?", append(args, min(max(0, limit), 200))...)
	if e != nil {
		i.issue(e)
		return nil
	}
	defer rows.Close()
	list := []search.Item{}
	for rows.Next() {
		var p string
		var dir bool
		var size, mod int64
		if rows.Scan(&p, &dir, &size, &mod) == nil {
			list = append(list, search.File(p, dir, size, mod))
		}
	}
	return list
}
