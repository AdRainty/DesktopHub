package platform

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

func TestIPCFields(t *testing.T) {
	p := filepath.Join(os.TempDir(), "测试.txt")
	var b []byte
	units := utf16.Encode([]rune(p))
	for _, v := range []uint32{1, 1, 0, requestFields, 1, 0, 28, uint32(len(units))} {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	for _, v := range append(units, 0) {
		b = binary.LittleEndian.AppendUint16(b, v)
	}
	b = binary.LittleEndian.AppendUint64(b, 456)
	b = binary.LittleEndian.AppendUint64(b, 116444736500000000)
	r, e := parseEverything(b, 10)
	if e != nil || len(r) != 1 || r[0].Target != p || r[0].Size != 456 || r[0].Modified != 50 {
		t.Fatal(r, e)
	}
	for i := 0; i < len(b); i++ {
		if _, e := parseEverything(b[:i], 10); e == nil {
			t.Fatal("truncated", i)
		}
	}
	if _, e := parseEverything(b, 0); e == nil {
		t.Fatal("limit")
	}
}
