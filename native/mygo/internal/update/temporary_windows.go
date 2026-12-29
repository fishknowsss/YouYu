package update

import (
	"os"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

func newDownloadDir() (string, error) {
	root, err := install.UpdateTempDir()
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "YouYu-update-")
}

func removeTemporary(path string, created os.FileInfo) error {
	return install.RemoveUpdateArtifact(path, created)
}
