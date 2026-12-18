package nativeindex

import (
	"context"
	"desktophub/internal/config"
	"desktophub/internal/storage"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLive(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	db, err := storage.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	i := Index{DB: db.DB, Data: data}
	defer i.Close()
	write := func(path string) {
		if e := os.WriteFile(filepath.Join(root, path), []byte("123"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	os.Mkdir(filepath.Join(root, "node_modules"), 0700)
	write("node_modules/hidden.txt")
	write("年度报告.txt")
	write("omit.xyz")
	write(".private.txt")
	c := config.Default().Index
	c.Roots = []string{root}
	c.Extensions = []string{"xyz"}
	ctx := context.Background()
	start := func() {
		if e := i.Start(ctx, c, false); e != nil {
			t.Fatal(e)
		}
	}
	wait := func(n int, q string) {
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(40 * time.Millisecond) {
			if i.Status().State == "监听中" && i.Status().Count == n && len(i.Search(ctx, q, 20)) == n {
				return
			}
		}
		t.Fatalf("expected %d %q, status %+v", n, q, i.Status())
	}
	start()
	wait(1, "ndbg ext:txt")
	write("文档.txt")
	wait(2, "*.txt")
	if e := os.Rename(filepath.Join(root, "文档.txt"), filepath.Join(root, "改名.csv")); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 100 && len(i.Search(ctx, "改名 ext:csv", 10)) == 0; n++ {
		time.Sleep(30 * time.Millisecond)
	}
	if len(i.Search(ctx, "改名 ext:csv", 10)) != 1 {
		t.Fatal("rename", i.Status())
	}
	if e := os.Remove(filepath.Join(root, "改名.csv")); e != nil {
		t.Fatal(e)
	}
	wait(1, "")
	c.Paused = true
	start()
	write("paused.txt")
	time.Sleep(300 * time.Millisecond)
	if i.Status().Count != 1 {
		t.Fatal("pause")
	}
	c.Paused = false
	start()
	wait(2, "")
	if err := i.Start(ctx, c, true); err != nil {
		t.Fatal(err)
	}
	wait(2, "")
}
func TestReconcileAcrossConnectionChanges(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	db, err := storage.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Force the shared pool to replace every returned connection, as can
	// happen after an interrupted search. A full scan spans many batches.
	db.SetMaxIdleConns(0)
	if _, err := db.Exec("INSERT INTO files VALUES('old','old','old','',0,0,0,'')"); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 51; n++ {
		name := filepath.Join(root, fmt.Sprintf("file-%02d.txt", n))
		if err := os.WriteFile(name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	i := &Index{DB: db.DB, Data: data}
	s := scan{Index: i, ctx: t.Context(), cfg: config.Index{Rate: 50}, roots: []string{root}, self: fold(data)}
	searched := false
	i.Notify = func() {
		if i.Status().Scanned != 50 {
			return
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if len(i.Search(ctx, "file-00", 1)) != 1 {
			t.Error("search unavailable between scan batches")
		}
		searched = true
	}
	s.reconcile()
	if st := i.Status(); !searched || st.Issue != "" || st.Count != 51 || st.Scanned != 51 {
		t.Fatalf("full scan: %+v", st)
	}
	if len(i.Search(t.Context(), "file-00", 1)) != 1 || len(i.Search(t.Context(), "old", 1)) != 0 {
		t.Fatal("full scan must keep the first batch and remove the stale entry")
	}
	if db.Stats().InUse != 0 {
		t.Fatal("scan kept a connection")
	}
}

func TestRestartReusesIndexAndCatchesUp(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	db, err := storage.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sub := filepath.Join(root, "文档")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	before := filepath.Join(sub, "before.txt")
	if err := os.WriteFile(before, nil, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default().Index
	cfg.Roots = []string{root}
	restart := func() Status {
		t.Helper()
		i := &Index{DB: db.DB, Data: data}
		defer i.Close()
		if err := i.Start(t.Context(), cfg, false); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if st := i.Status(); st.State == "监听中" && st.Issue == "" {
				return st
			}
		}
		t.Fatal(i.Status())
		return Status{}
	}
	if st := restart(); st.Reused || st.Count != 2 {
		t.Fatal("initial scan", st)
	}
	if st := restart(); !st.Reused || st.Scanned != 0 || st.Count != 2 {
		t.Fatal("unnecessary rescan", st)
	}
	if err := os.Rename(before, filepath.Join(sub, "after.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "new"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "new", "inside.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if st := restart(); !st.Reused || st.Count != 4 {
		t.Fatal("offline changes", st)
	}
	i := &Index{DB: db.DB}
	if len(i.Search(t.Context(), "before", 1)) != 0 || len(i.Search(t.Context(), "after", 1)) != 1 || len(i.Search(t.Context(), "inside", 1)) != 1 {
		t.Fatal("offline rename or new subtree not reflected")
	}
	cfg.Extensions = []string{"txt"}
	if st := restart(); st.Reused || st.Count != 2 {
		t.Fatal("changed rules must invalidate the old index", st)
	}
}

func BenchmarkSearch50K(b *testing.B) {
	d, err := storage.Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	tx, _ := d.Begin()
	for n := 0; n < 50000; n++ {
		p := fmt.Sprintf("report-%05d.txt", n)
		if _, err = tx.Exec("INSERT INTO files VALUES(?,?,?,'txt',0,20,1,'')", "c:\\docs\\"+p, "C:\\docs\\"+p, p); err != nil {
			b.Fatal(err)
		}
	}
	if e := tx.Commit(); e != nil {
		b.Fatal(e)
	}
	i := Index{DB: d.DB}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if len(i.Search(context.Background(), "report-12", 60)) != 60 {
			b.Fatal("count")
		}
	}
}
