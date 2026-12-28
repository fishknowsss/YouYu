package update

import (
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"os"
)

func removeTemporary(path string, created os.FileInfo) error {
	return install.RemoveUpdateArtifact(path, created)
}
