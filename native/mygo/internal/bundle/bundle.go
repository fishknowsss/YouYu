// Package bundle defines the desktop files shared by the builder, installer,
// and update verifier. User profiles and cloud credentials are never payloads.
package bundle

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	Windows     = "windows-x64"
	Mac         = "mac-arm64"
	maxFiles    = 2048
	maxFile     = 128 << 20
	maxExpanded = 256 << 20
	MaxDownload = 128 << 20
)

type Product struct {
	Schema  int    `json:"schema"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Target  string `json:"target"`
	Core    string `json:"coreSha256"`
	Source  string `json:"sourceSha256"`
}

func ValidVersion(v string) bool {
	p := strings.Split(v, ".")
	if len(p) != 3 {
		return false
	}
	for i, s := range p {
		n, err := strconv.ParseUint(s, 10, 16)
		if err != nil || strconv.FormatUint(n, 10) != s || (i == 0 && n == 0) {
			return false
		}
	}
	return true
}
func DesktopVersion(v string) bool { return ValidVersion(v) && !strings.HasPrefix(v, "1.") }
func Newer(v, base string) bool {
	if !ValidVersion(v) || !ValidVersion(base) {
		return false
	}
	a, b := strings.Split(v, "."), strings.Split(base, ".")
	for i, s := range a {
		x, _ := strconv.Atoi(s)
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}
func Digest(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func (p Product) Valid() bool {
	return p.Name == "YouYu" && p.Schema == 2 && DesktopVersion(p.Version) && (p.Target == Windows || p.Target == Mac) && Digest(p.Core) && Digest(p.Source)
}

func ResourceDir(target string) string {
	if target == Mac {
		return "Contents/Resources"
	}
	return "resources"
}

func EntryPoint(target string) string {
	if target == Mac {
		return "Contents/MacOS/YouYu"
	}
	return "YouYu.exe"
}

func coreName(target string) string {
	if target == Mac {
		return "Contents/Resources/mihomo"
	}
	return "resources/mihomo.exe"
}

var licenses = []string{"YouYu-LICENSE.txt", "Mihomo-LICENSE.txt", "THIRD-PARTY-NOTICES.txt"}
var macFiles = []string{"Contents/Info.plist", "Contents/_CodeSignature/CodeResources", "Contents/Library/LaunchServices/studio.youyu.mac.tunnel", "Contents/Resources/AppIcon.icns", "Contents/Resources/youyu-platform"}
var licenseFile = regexp.MustCompile(`^[A-Za-z0-9._-]+-LICENSE\.txt$`)
var webFile = regexp.MustCompile(`^web/assets/[A-Za-z0-9_-]+\.(js|css|webp|png|svg|woff2)$`)

func required(target string) map[string]bool {
	files := map[string]bool{EntryPoint(target): true, coreName(target): true}
	for _, v := range []string{"YouYu.json", "traffic-api-url.txt", "Mihomo-source.json", "web/index.html", "web/assets/pet.json"} {
		files[ResourceDir(target)+"/"+v] = true
	}
	for _, v := range licenses {
		files[ResourceDir(target)+"/"+v] = true
	}
	if target == Mac {
		for _, v := range macFiles {
			files[v] = true
		}
	}
	return files
}
func validName(name string) bool {
	if name == "." || len(name) > 240 || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(name) {
		return false
	}
	for _, p := range strings.Split(name, "/") {
		if strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") {
			return false
		}
	}
	return true
}

func executable(target, name string) bool {
	return name == EntryPoint(target) || name == coreName(target) || name == "Contents/Resources/youyu-platform" || name == "Contents/Library/LaunchServices/studio.youyu.mac.tunnel"
}

func openBundle(dir, target string) (*os.Root, error) {
	if target != Windows && target != Mac {
		return nil, errors.New("未知平台")
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("应用目录无效")
	}
	return os.OpenRoot(dir)
}

// Inventory refuses to remove or replace a directory that contains user files.
// Updating does not require the old app's core to be intact.
func Inventory(dir, target string) (Product, error) {
	root, err := openBundle(dir, target)
	if err != nil {
		return Product{}, err
	}
	defer root.Close()
	return scanLayout(root.FS(), target, "")
}

// ReadProduct verifies an existing 2.x installation via its entrypoint and
// YouYu.json without failing on harmless OS/runtime files or cross-version layout diffs.
func ReadProduct(dir, target string) (Product, error) {
	root, err := openBundle(dir, target)
	if err != nil {
		return Product{}, err
	}
	defer root.Close()
	files := root.FS()
	info, err := fs.Stat(files, EntryPoint(target))
	if err != nil || !info.Mode().IsRegular() {
		return Product{}, errors.New("缺少应用主程序")
	}
	var product Product
	if err := readRecord(files, ResourceDir(target)+"/YouYu.json", &product); err != nil || !product.Valid() || product.Target != target {
		return Product{}, errors.New("应用版本或平台不匹配")
	}
	return product, nil
}

type inventory struct {
	needed                     map[string]bool
	prefix                     string
	js, css, petMain, petExtra bool
}

func list(target string) *inventory {
	return &inventory{needed: required(target), prefix: ResourceDir(target) + "/"}
}
func (v *inventory) accept(n string) error {
	// stapler may add a notarization ticket outside _CodeSignature.
	if v.prefix == "Contents/Resources/" && n == "Contents/CodeResources" {
		return nil
	}
	if v.needed[n] {
		delete(v.needed, n)
		return nil
	}
	rel, ok := strings.CutPrefix(n, v.prefix)
	if !ok {
		return errors.New("安装包含意外文件")
	}
	if licenseFile.MatchString(rel) {
		return nil
	}
	if !webFile.MatchString(rel) {
		return errors.New("安装包含意外文件")
	}
	v.js = v.js || strings.HasSuffix(n, ".js")
	v.css = v.css || strings.HasSuffix(n, ".css")
	v.petMain = v.petMain || strings.HasPrefix(path.Base(n), "main-spritesheet-") && strings.HasSuffix(n, ".webp")
	v.petExtra = v.petExtra || strings.HasPrefix(path.Base(n), "extra-spritesheet-") && strings.HasSuffix(n, ".webp")
	return nil
}

func readRecord(files fs.FS, name string, v any) error {
	f, err := files.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(data) > 65536 {
		return errors.New("安装信息大小异常")
	}
	return json.Unmarshal(data, v)
}

func (v *inventory) finish(files fs.FS, target, version string) (Product, error) {
	var product Product
	if len(v.needed) > 0 || !v.js || !v.css || !v.petMain || !v.petExtra {
		return product, fmt.Errorf("安装内容不完整，缺少 %d 个必要文件或界面资源", len(v.needed))
	}
	if err := readRecord(files, v.prefix+"YouYu.json", &product); err != nil || !product.Valid() || product.Target != target || version != "" && product.Version != version {
		return product, errors.New("应用版本或平台不匹配")
	}
	return product, nil
}

func scanLayout(files fs.FS, target, version string) (Product, error) {
	return walkLayout(files, target, version, false, nil)
}

func shellMetadata(target, name string) bool {
	if target == Mac {
		return name == ".DS_Store"
	}
	return strings.EqualFold(name, "desktop.ini") || strings.EqualFold(name, "thumbs.db")
}

func walkLayout(files fs.FS, target, version string, ignoreShell bool, visit func(string, int64) error) (Product, error) {
	var product Product
	layout := list(target)
	seen := make(map[string]bool)
	var total int64
	err := fs.WalkDir(files, ".", func(n string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if n == "." {
			return nil
		}
		key := strings.ToLower(n)
		if !validName(n) || seen[key] || len(seen) >= maxFiles {
			return errors.New("安装内容存在重复或非法路径")
		}
		seen[key] = true
		if e.IsDir() {
			// WalkDir visits a directory before any of its required children.
			for name := range layout.needed {
				if strings.HasPrefix(name, n+"/") {
					return nil
				}
			}
			return errors.New("安装目录包含其他数据")
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if ignoreShell && info.Mode().IsRegular() && shellMetadata(target, e.Name()) {
			return nil
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxFile || total+info.Size() > maxExpanded {
			return errors.New("安装文件类型或大小异常")
		}
		total += info.Size()
		if err := layout.accept(n); err != nil {
			return err
		}
		if visit != nil {
			return visit(n, info.Size())
		}
		return nil
	})
	if err != nil {
		return product, err
	}
	return layout.finish(files, target, version)
}

// Inspect is for the builder only. Keep executable parsing out of the GUI
// and the installer, which use Inventory and authenticated extraction.
func Inspect(dir, target, version string) (Product, error) {
	root, err := openBundle(dir, target)
	if err != nil {
		return Product{}, err
	}
	defer root.Close()
	return inspectBuild(root, target, version)
}

func inspectBuild(root *os.Root, target, version string) (Product, error) {
	files := root.FS()
	product, err := scanLayout(files, target, version)
	if err != nil {
		return product, err
	}
	prefix := ResourceDir(target) + "/"
	var meta struct {
		CorrespondingSourceSha256, BuildProfile string
		BuildTags, PrunedOutbounds              []string
	}
	if err = readRecord(files, prefix+"Mihomo-source.json", &meta); err != nil || meta.CorrespondingSourceSha256 != product.Source ||
		meta.BuildProfile != target+"-client-gvisor" || len(meta.BuildTags) != 1 || meta.BuildTags[0] != "with_gvisor" ||
		meta.PrunedOutbounds == nil || len(meta.PrunedOutbounds) != 0 {
		return product, errors.New("内核来源不匹配")
	}
	if err = verifyBinary(root, coreName(target), target, "github.com/metacubex/mihomo", product.Core); err != nil {
		return product, err
	}
	return product, verifyBinary(root, EntryPoint(target), target, "github.com/fishknowsss/YouYu/native/mygo", "")
}

func verifyBinary(root *os.Root, name, target, module, digest string) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	if digest != "" {
		h := sha256.New()
		if _, err = io.Copy(h, f); err != nil || hex.EncodeToString(h.Sum(nil)) != digest {
			return errors.New("内核校验失败")
		}
	}
	info, err := buildinfo.Read(f)
	if err != nil || info.Path != module {
		return errors.New("应用或内核文件不匹配")
	}
	var osName, arch, tags string
	for _, s := range info.Settings {
		switch s.Key {
		case "GOOS":
			osName = s.Value
		case "GOARCH":
			arch = s.Value
		case "-tags":
			tags = s.Value
		}
	}
	if module == "github.com/metacubex/mihomo" {
		if tags != "with_gvisor" {
			return errors.New("内核构建标签不匹配")
		}
	} else if strings.Contains(tags, "youyucheck") || strings.Contains(tags, "with_gvisor") {
		return errors.New("应用构建标签不匹配")
	}
	if target == Windows && osName == "windows" && arch == "amd64" || target == Mac && osName == "darwin" && arch == "arm64" {
		return nil
	}
	return errors.New("二进制架构不匹配")
}
