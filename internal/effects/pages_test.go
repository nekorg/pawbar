package effects

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/nekorg/katnip/shader"
)

const bigBulkSrc = `#language slang 2026
import pawbar_v1;

struct Params {
    [Max(8192)] Bulk data;
};

float4 draw(float4 color, Ctx c, Params p) {
    uint i = uint(max(0.0, c.px.x - c.rect.x));
    float v = c.unorm_at(p.data, i);
    return p.data.len > 0u ? float4(v, 0.0, 0.0, 1.0) : color;
}
`

func TestInstallBulkEnablesStorePages(t *testing.T) {
	needTools(t)
	list := []Effect{{Name: "bigbulk", File: "bigbulk.slang", Source: []byte(bigBulkSrc)}}

	o := Options{Dir: filepath.Join(t.TempDir(), "fx"), Cache: filepath.Join(t.TempDir(), "cache"), Persist: true}
	res, err := Install(o, list)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("install persist: %v %v", err, res.Problems)
	}
	if !res.Set.store || !res.Set.pages || res.Set.slots {
		t.Fatalf("flags store=%v pages=%v slots=%v", res.Set.store, res.Set.pages, res.Set.slots)
	}
	loaded, err := Load(o.Dir)
	if err != nil || !loaded.store || !loaded.pages {
		t.Fatalf("load: %v %+v", err, loaded)
	}

	o.Dir, o.Persist = filepath.Join(t.TempDir(), "fx-np"), false
	res, err = Install(o, list)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("install no-persist: %v %v", err, res.Problems)
	}
	if !res.Set.Has("bigbulk") || res.Set.store || res.Set.pages {
		t.Fatalf("no-persist: has=%v store=%v pages=%v", res.Set.Has("bigbulk"), res.Set.store, res.Set.pages)
	}
}

func TestBulkPagesAllocReuseSweep(t *testing.T) {
	st, err := shader.NewStore(shader.StoreLayout{
		Width:      400,
		Height:     24,
		PageTexels: 32,
		FieldBase:  fieldBytes,
		MaxPages:   8,
	})
	if err != nil {
		t.Fatal(err)
	}
	var bp bulkPages
	bp.reset(st.Pages(), st.PageBytes())
	pb := st.PageBytes() // 96 bytes

	o1 := &owner{}
	payload := bytes.Repeat([]byte{0x42}, pb+10)
	off, ok := bp.put(st, o1, 0, payload)
	if !ok || off != 0 {
		t.Fatalf("first put: off=%d ok=%v", off, ok)
	}
	if !bytes.Equal(st.Bytes()[:len(payload)], payload) {
		t.Fatal("store did not receive payload")
	}
	// same owner, same size reuses offset
	off2, ok := bp.put(st, o1, 0, payload)
	if !ok || off2 != 0 {
		t.Fatalf("reuse: off=%d ok=%v", off2, ok)
	}
	// shrinking releases the tail page
	small := bytes.Repeat([]byte{0x11}, 10)
	if off3, ok := bp.put(st, o1, 0, small); !ok || off3 != 0 {
		t.Fatalf("shrink: off=%d ok=%v", off3, ok)
	}
	if bp.used[1] {
		t.Fatal("tail page was not freed on shrink")
	}
	// second owner takes the freed page 1
	o2 := &owner{}
	if off4, ok := bp.put(st, o2, 0, small); !ok || off4 != pb {
		t.Fatalf("second owner at %d, want %d", off4, pb)
	}
	bp.drop(o1, 0)
	if bp.used[0] {
		t.Fatal("drop did not release page 0")
	}
	// GC sweep reclaims unreachable owners
	func() {
		tmp := &owner{}
		if _, ok := bp.put(st, tmp, 0, small); !ok {
			t.Fatal("temp put failed")
		}
	}()
	for range 10 {
		runtime.GC()
		bp.sweep()
		if !bp.used[0] {
			break
		}
	}
	if bp.used[0] {
		t.Fatal("sweep did not reclaim unreachable owner's page")
	}
	runtime.KeepAlive(o2)
}

func TestEncodeSpillsBulkToStore(t *testing.T) {
	d := Decl{Params: []Param{{Name: "b", Kind: Bulk, N: 1, Max: 4096}}}
	s := newSet([]loaded{{Effect{Name: "m"}, d}}, nil)
	s.persist, s.store, s.pages = true, true, true

	st, err := shader.NewStore(shader.StoreLayout{
		Width:      120,
		Height:     24,
		PageTexels: 20,
		FieldBase:  fieldBytes,
		MaxPages:   16,
	})
	if err != nil {
		t.Fatal(err)
	}
	var bp bulkPages
	bp.reset(st.Pages(), st.PageBytes())

	enc, err := shader.NewEncoder(make([]byte, 120*3), fieldBytes+st.FieldBytes())
	if err != nil {
		t.Fatal(err)
	}
	big, _ := s.New("m")
	bigData := bytes.Repeat([]byte{0xab}, 500)
	_ = big.SetBulk("b", bigData)

	tiny, _ := s.New("m")
	tinyData := []byte{1, 2, 3, 4}
	_ = tiny.SetBulk("b", tinyData)

	dataOff := st.PageBytes()
	n := encodeWith(enc, []Entry{{X0: 0, X1: 50, Params: big}, {X0: 50, X1: 100, Params: tiny}}, dataOff,
		func(o *owner, off int, data []byte) (int, bool) { return bp.put(st, o, off, data) },
		bp.drop,
		func(Params, int) { t.Error("spilled data counted as lost") },
	)
	if n != 2 {
		t.Fatalf("encoded %d, want 2", n)
	}
	if err := st.Encode(time.Unix(100, 0), enc.Fields()[fieldBytes:], enc.Data()); err != nil {
		t.Fatal(err)
	}
	enc.Seal()

	raw := enc.Data()
	// entry 0: big bulk spilled to store at offset 0 with bulkPagedFlag
	p0 := int(binary.BigEndian.Uint16(raw[dataOff+8:]))
	b0Off := binary.BigEndian.Uint16(raw[p0:])
	b0Len := binary.BigEndian.Uint16(raw[p0+2:])
	if b0Off != 0 || b0Len != uint16(len(bigData))|bulkPagedFlag {
		t.Fatalf("big bulk descriptor: off=%d len=%#x", b0Off, b0Len)
	}
	if !bytes.Equal(st.Bytes()[:len(bigData)], bigData) {
		t.Fatal("spilled bulk bytes missing from store")
	}
	// entry 1: tiny bulk stayed inline after blocks
	p1 := int(binary.BigEndian.Uint16(raw[dataOff+entryBytes+8:]))
	b1Off := int(binary.BigEndian.Uint16(raw[p1:]))
	b1Len := int(binary.BigEndian.Uint16(raw[p1+2:]))
	if b1Len != len(tinyData) || !bytes.Equal(raw[b1Off:b1Off+b1Len], tinyData) {
		t.Fatalf("tiny bulk inline: off=%d len=%d bytes=%x", b1Off, b1Len, raw[b1Off:b1Off+b1Len])
	}
}

// a kitty that draws nothing for a while still ends up with every page
func TestResendReachesEveryPage(t *testing.T) {
	st, err := shader.NewStore(shader.StoreLayout{Width: 400, Height: 24, PageTexels: 32, FieldBase: fieldBytes, MaxPages: 8})
	if err != nil {
		t.Fatal(err)
	}
	fields, data := make([]byte, st.FieldBytes()), make([]byte, st.PageBytes())
	var r resend
	now := time.Unix(100, 0)
	step := func(shown, changed bool) (page int, more bool) {
		r.before(st, now, shown, changed)
		if err := st.Encode(now, fields, data); err != nil {
			t.Fatal(err)
		}
		more = r.after(st, now)
		now = now.Add(16 * time.Millisecond)
		return int(fields[8]), more
	}
	// the first send, all of it missed
	step(true, true)
	for _, ok := st.Next(now); ok; _, ok = st.Next(now) {
		step(true, false)
	}
	for _, gap := range []time.Duration{resendFirst, 2 * resendFirst, 4 * resendFirst, 8 * resendFirst, resendMax, resendMax} {
		if d := r.at.Sub(now); d <= 0 || d > gap {
			t.Fatalf("next round in %v, want up to %v", d, gap)
		}
		now = r.at
		seen := map[int]bool{}
		more := true
		for n := 0; more; n++ {
			if n > 200 {
				t.Fatal("the round does not end")
			}
			var p int
			p, more = step(true, false)
			seen[p] = true
		}
		if len(seen) != st.Pages() {
			t.Errorf("round showed %d of %d pages", len(seen), st.Pages())
		}
		if _, ok := st.Next(now); ok {
			t.Error("the store wants frames between rounds")
		}
	}

	// new data does not wait for a round
	now = r.at
	step(true, false)
	if err := st.Write(5*st.PageBytes(), []byte{1}); err != nil {
		t.Fatal(err)
	}
	for n := 0; ; n++ {
		if p, _ := step(true, n == 0); p == 5 {
			break
		}
		if n > 3 {
			t.Fatal("new data waited behind the repeats")
		}
	}
	if step(false, false); !r.at.IsZero() {
		t.Error("still due with nothing on screen")
	}
}

func TestEncodeReportsLostBulk(t *testing.T) {
	d := Decl{Params: []Param{{Name: "b", Kind: Bulk, N: 1, Max: 4096}}}
	s := newSet([]loaded{{Effect{Name: "small"}, d}, {Effect{Name: "big"}, d}}, nil)
	enc, err := shader.NewEncoder(make([]byte, 120*3), fieldBytes)
	if err != nil {
		t.Fatal(err)
	}
	small, _ := s.New("small")
	_ = small.SetBulk("b", make([]byte, 40))
	big, _ := s.New("big")
	_ = big.SetBulk("b", make([]byte, 500))
	var got []string
	encodeWith(enc, []Entry{{X1: 50, Params: small}, {X0: 50, X1: 100, Params: big}}, 0, nil, nil, func(p Params, n int) {
		got = append(got, fmt.Sprintf("%s %d", p.Name(), n))
	})
	if len(got) != 1 || got[0] != "big 500" {
		t.Errorf("lost %q, want only the big one", got)
	}
}
