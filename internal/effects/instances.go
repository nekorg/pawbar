package effects

import "time"

// Instance is one effect's values kept across frames, so its State lives
// on.
type Instance struct {
	Params Params
	// when it was made, or its last trigger
	Start time.Time
}

// Instances hands out the same Instance for the same key and effect for as
// long as the cache is kept. Drop it to start every effect over.
type Instances struct {
	set *Set
	m   map[instKey]*Instance
}

type instKey struct{ key, name string }

// NewInstances makes an empty cache over set, which may be nil.
func NewInstances(set *Set) *Instances {
	return &Instances{set: set, m: map[instKey]*Instance{}}
}

// Set is the set the cache makes instances from.
func (c *Instances) Set() *Set { return c.set }

// Keep forgets every instance keep says no to.
func (c *Instances) Keep(keep func(key, name string) bool) {
	for k := range c.m {
		if !keep(k.key, k.name) {
			delete(c.m, k)
		}
	}
}

// Get returns key's instance of effect name, making it on first use with
// Start at now. made reports that it is new; ok is false when the set has
// no such effect.
func (c *Instances) Get(key, name string) (inst *Instance, made, ok bool) {
	k := instKey{key, name}
	if inst, ok := c.m[k]; ok {
		return inst, false, true
	}
	p, ok := c.set.New(name)
	if !ok {
		return nil, false, false
	}
	inst = &Instance{Params: p, Start: time.Now()}
	c.m[k] = inst
	return inst, true, true
}
