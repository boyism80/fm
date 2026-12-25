package cluster

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"

	"github.com/boyism80/fm/maple/wz"
)

func dataSum(wzPath string) (string, error) {
	root := filepath.Dir(wz.FindWzPath(wzPath))
	var files []string
	for _, dir := range []string{wz.FindWzPath(wzPath), filepath.Join(root, "drops")} {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				files = append(files, path)
			}
			return err
		})
		if err != nil {
			return "", err
		}
	}

	lines := make([]string, len(files))
	errs := make([]error, len(files))
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i, file := range files {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			data, err := os.ReadFile(file)
			if err != nil {
				errs[i] = err
				return
			}
			name, err := filepath.Rel(root, file)
			lines[i], errs[i] = fmt.Sprintf("%s %x\n", filepath.ToSlash(name), sha256.Sum256(data)), err
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return "", err
		}
	}
	slices.Sort(lines)
	sum := sha256.New()
	for _, line := range lines {
		sum.Write([]byte(line))
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
