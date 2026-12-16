package provider

import (
	"context"
	"desktophub/internal/search"
	"errors"
	"testing"
)

type source struct{ calls int }

func (*source) Available() bool { return true }
func (s *source) Query(context.Context, string, int) ([]search.Item, error) {
	s.calls++
	return nil, errors.New("timeout")
}
func (*source) Search(context.Context, string, int) []search.Item {
	return []search.Item{{Name: "local"}}
}
func TestFallback(t *testing.T) {
	s := &source{}
	f := Files{Everything: s, Native: s}
	f.Set("auto")
	for range 3 {
		r := f.Search(context.Background(), "", 3)
		if len(r) != 1 || r[0].Name != "local" {
			t.Fatal(r)
		}
	}
	if s.calls != 1 {
		t.Fatal(s.calls)
	}
	f.Set("native")
	f.Search(context.Background(), "", 3)
	if s.calls != 1 {
		t.Fatal("forced native")
	}
}
