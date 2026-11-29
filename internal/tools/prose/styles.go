package prose

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// The styles heron ships, offered beside a project's own: a .vale.ini
// names `Heron` or `AITells` in BasedOnStyles as it names any style under
// its StylesPath, and a style of the project's own of the same name wins.
//
//go:embed styles/Heron styles/AITells
var builtinStyles embed.FS

var builtinOnce sync.Once
var builtinSum string

// builtinKey hashes the built-in styles, for the lint cache.
func builtinKey() string {
	builtinOnce.Do(func() {
		h := sha256.New()
		_ = fs.WalkDir(builtinStyles, "styles", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := builtinStyles.ReadFile(p)
				h.Write([]byte(p))
				h.Write(b)
			}
			return nil
		})
		builtinSum = hex.EncodeToString(h.Sum(nil))
	})
	return builtinSum
}

var stylesPathRe = regexp.MustCompile(`(?m)^\s*StylesPath\s*=.*$`)

// runConfig is the configuration Vale runs with: the .vale.ini, its
// StylesPath pointed at a folder in heron's cache that holds the built-in
// styles and, over them, the project's own. The folder is named by key,
// so it's written once for each state of the styles.
func (c *ValeConfig) runConfig(key string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "heron", "vale", key[:16])
	ini := filepath.Join(dir, "vale.ini")
	if _, err := os.Stat(ini); err == nil {
		return ini, nil
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), "tmp-")
	if err != nil {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return "", err
		}
		if tmp, err = os.MkdirTemp(filepath.Dir(dir), "tmp-"); err != nil {
			return "", err
		}
	}
	styles := filepath.Join(tmp, "styles")
	sub, _ := fs.Sub(builtinStyles, "styles")
	if err := copyFS(styles, sub); err != nil {
		return "", err
	}
	if fi, err := os.Stat(c.StylesPath); err == nil && fi.IsDir() {
		if err := copyFS(styles, os.DirFS(c.StylesPath)); err != nil {
			return "", err
		}
	}
	b, err := os.ReadFile(c.Config)
	if err != nil {
		return "", err
	}
	line := "StylesPath = " + filepath.Join(dir, "styles")
	text := string(b)
	if stylesPathRe.MatchString(text) {
		text = stylesPathRe.ReplaceAllLiteralString(text, line)
	} else {
		text = line + "\n" + text
	}
	if err := os.WriteFile(filepath.Join(tmp, "vale.ini"), []byte(text), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dir); err != nil {
		os.RemoveAll(tmp)
		if _, err := os.Stat(ini); err != nil {
			return "", err
		}
	}
	return ini, nil
}

// valeConfig is runConfig for the configuration's current styles.
func (c *ValeConfig) valeConfig(bin string) (string, error) {
	if c.runKey == "" {
		c.runKey = c.key(bin)
	}
	return c.runConfig(c.runKey)
}

// copyFS copies every file of src into dir, over what's there.
func copyFS(dir string, src fs.FS) error {
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dir, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}
