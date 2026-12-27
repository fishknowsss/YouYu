package cachefile

import (
	"bytes"
	"net/netip"

	"github.com/metacubex/bbolt"
)

// The pool already serializes allocations. Waiting for a batch for each
// direction adds latency and lets a crash split the mapping.
func (c *FakeIpStore) CommitMapping(host string, ip netip.Addr, offsetKey, cycleKey string, cycle bool) error {
	if c.DB == nil {
		return bbolt.ErrDatabaseNotOpen
	}
	return c.DB.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(c.bucketName)
		if err != nil {
			return err
		}
		addr, name := ip.AsSlice(), []byte(host)
		if old := b.Get(addr); old != nil && bytes.Equal(b.Get(old), addr) {
			if err := b.Delete(old); err != nil {
				return err
			}
		}
		if err := b.Put(addr, name); err != nil {
			return err
		}
		if err := b.Put(name, addr); err != nil {
			return err
		}
		if err := b.Put([]byte(offsetKey), addr); err != nil {
			return err
		}
		if cycle && b.Get([]byte(cycleKey)) == nil {
			return b.Put([]byte(cycleKey), addr)
		}
		return nil
	})
}
