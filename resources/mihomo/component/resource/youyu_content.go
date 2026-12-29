// SPDX-License-Identifier: GPL-3.0-only
package resource

// Reuse the fingerprint that decides whether the provider accepts a new list.
func (f *Fetcher[V]) DesktopContentHash() []byte {
	f.loadBufMutex.Lock()
	defer f.loadBufMutex.Unlock()
	return f.hash.Bytes()
}
