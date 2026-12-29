package effects

import (
	"bytes"
	"weak"

	"github.com/nekorg/katnip/shader"
)

type bulkKey struct {
	owner weak.Pointer[owner]
	off   int
}

type bulkAlloc struct {
	start int
	pages int
	fresh bool
}

// bulkPages hands out contiguous store pages for Bulk parameters that do not
// fit inline in the strip.
type bulkPages struct {
	allocs    map[bulkKey]*bulkAlloc
	used      []bool
	pageBytes int
	// what put saw since the last frame, for resend
	shown, changed bool
}

func (p *bulkPages) reset(pages, pageBytes int) {
	p.allocs = map[bulkKey]*bulkAlloc{}
	p.used = make([]bool, pages)
	p.pageBytes = pageBytes
}

func (p *bulkPages) take(n int) int {
	run := 0
	for i, u := range p.used {
		if u {
			run = 0
			continue
		}
		if run++; run == n {
			b := i + 1 - n
			for j := b; j <= i; j++ {
				p.used[j] = true
			}
			return b
		}
	}
	return -1
}

func (p *bulkPages) release(a *bulkAlloc) {
	for i := range a.pages {
		p.used[a.start+i] = false
	}
}

func (p *bulkPages) sweep() {
	for k, a := range p.allocs {
		if k.owner.Value() == nil {
			p.release(a)
			delete(p.allocs, k)
		}
	}
}

func (p *bulkPages) drop(o *owner, paramOff int) {
	if o == nil || p.allocs == nil {
		return
	}
	k := bulkKey{weak.Make(o), paramOff}
	if a, ok := p.allocs[k]; ok {
		p.release(a)
		delete(p.allocs, k)
	}
}

// put writes data into the store at a stable page-aligned offset for (o, paramOff).
func (p *bulkPages) put(st *shader.Store, o *owner, paramOff int, data []byte) (int, bool) {
	if st == nil || o == nil || len(data) == 0 || p.pageBytes <= 0 || len(p.used) == 0 {
		return 0, false
	}
	need := (len(data) + p.pageBytes - 1) / p.pageBytes
	k := bulkKey{weak.Make(o), paramOff}
	a := p.allocs[k]
	switch {
	case a == nil:
		start := p.take(need)
		if start < 0 {
			return 0, false
		}
		a = &bulkAlloc{start: start, pages: need, fresh: true}
		p.allocs[k] = a
	case a.pages < need:
		p.release(a)
		start := p.take(need)
		if start < 0 {
			delete(p.allocs, k)
			return 0, false
		}
		a.start, a.pages, a.fresh = start, need, true
	case a.pages > need:
		for i := need; i < a.pages; i++ {
			p.used[a.start+i] = false
		}
		a.pages = need
	}
	off := a.start * p.pageBytes
	if off > 0xffff {
		return 0, false
	}
	fresh := a.fresh || off+len(data) > st.BulkBytes() || !bytes.Equal(st.Bytes()[off:off+len(data)], data)
	if err := st.Write(off, data); err != nil {
		return 0, false
	}
	a.fresh = false
	p.shown, p.changed = true, p.changed || fresh
	return off, true
}
