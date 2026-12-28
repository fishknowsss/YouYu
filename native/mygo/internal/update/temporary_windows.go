package update

import (
	"os"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

func removeTemporary(path string, created os.FileInfo) error {
	return install.RemoveUpdateArtifact(path, created)
}
