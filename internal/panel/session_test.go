package panel

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

func TestPipeBoundaries(t *testing.T) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for i := 1; i <= 5; i++ {
		if err := enc.Encode(Message{ID: uint64(i), Name: "State", Value: encode(map[string]string{"test": "换行\n内容"})}); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	read(io.LimitReader(&buf, 1<<20), func(m Message) {
		n++
		if m.ID != uint64(n) {
			t.Fatal(m)
		}
	})
	if n != 5 {
		t.Fatal(n)
	}
}
