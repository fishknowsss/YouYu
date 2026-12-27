//go:build !darwin

package biz

func copyCommitted(_, dst string, data []byte) error {
	return writeFileAtomic(dst, data)
}
