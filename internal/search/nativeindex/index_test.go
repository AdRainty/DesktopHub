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
