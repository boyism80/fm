package cluster

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	botactor "github.com/boyism80/fm/bot/actor"
	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

// Code is the bot of a working tree as a master runs it: built for each platform, with its scripts, its configs, the
// tapes they name and a manifest, laid out as in the repository. The master and the workers take whatever code is pushed
// to them, so none of them has to change with the bot.
const (
	codeManifest = "manifest.json"
	// BotConfig and MeasureConfig are the configs of a code as seen from its bot directory, where its bot runs.
	BotConfig     = "../config/bot.yaml"
	MeasureConfig = "../config/bot-measure.yaml"
)

// Manifest is what a master has to know of a code without running it.
type Manifest struct {
	// Revision is the commit the working tree is at, with -dirty for one that differs from it, and From the computer.
	Revision   string             `json:"revision"`
	From       string             `json:"from"`
	Suites     []*CatalogSuite    `json:"suites"`
	Characters []CatalogCharacter `json:"characters"`
	// Version is the one the config gives the runs of a measurement.
	Version string `json:"version"`
	// Data is the sum of the game data the code was pushed with (dataSum).
	Data string `json:"data"`
}

type CatalogSuite struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	Bots      int    `json:"bots"`
	Serial    bool   `json:"serial"`
	Explicit  bool   `json:"explicit"`
	TimeoutMs int    `json:"timeout_ms"`
	Error     string `json:"error,omitempty"`
}

// CatalogCharacter is a character the code can measure.
type CatalogCharacter struct {
	Class uint16 `json:"class"`
	Level uint8  `json:"level"`
}

// programPath is where a code has the bot of a platform.
func programPath(system, arch string) string {
	name := "bot"
	if system == "windows" {
		name += ".exe"
	}
	return filepath.Join("bin", system+"-"+arch, name)
}

// program is the bot of the code at dir for this machine.
func program(dir string) string {
	return filepath.Join(dir, programPath(runtime.GOOS, runtime.GOARCH))
}

// Push builds the code of the working tree and gives it to the master at the address, which runs it from then on. It is
// called in bot, with the configs at BotConfig and MeasureConfig.
func Push(cfg, measure *config.Bot, resources *wz.Resources, master, token string) error {
	root, err := filepath.Abs("..")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "fm-push-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	platforms := [][2]string{{"linux", "amd64"}}
	if own := [2]string{runtime.GOOS, runtime.GOARCH}; !slices.Contains(platforms, own) {
		platforms = append(platforms, own)
	}
	errs := make([]error, len(platforms)+1)
	var manifest *Manifest
	var wg sync.WaitGroup
	for i, p := range platforms {
		wg.Go(func() {
			build := exec.Command("go", "build", "-trimpath", "-tags", "timetzdata", "-o", filepath.Join(dir, programPath(p[0], p[1])), "./cmd/bot")
			build.Dir = root
			build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+p[0], "GOARCH="+p[1])
			if out, err := build.CombinedOutput(); err != nil {
				errs[i] = fmt.Errorf("build for %s: %w\n%s", p[0], err, out)
			}
		})
	}
	wg.Go(func() { manifest, errs[len(platforms)] = newManifest(cfg, measure, resources) })
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}

	paths := []string{BotConfig, MeasureConfig, cfg.ScriptDir, cfg.GameScriptDir, measure.Load.BrainDir}
	paths = append(paths, measure.Sim.BuffTapes...)
	for _, c := range measure.Measure.Characters {
		paths = append(paths, c.Tape)
	}
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		to := filepath.Join("bot", path)
		if !filepath.IsLocal(to) {
			return fmt.Errorf("%s lies outside the repository", path)
		}
		if err := copyTree(path, filepath.Join(dir, to)); err != nil {
			return err
		}
	}

	data, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, codeManifest), data, 0o644); err != nil {
		return err
	}
	bundle := filepath.Join(dir, codeBundle)
	if err := pack(dir, bundle); err != nil {
		return err
	}
	return send(bundle, "http"+strings.TrimPrefix(master, "ws")+"/code", token)
}

func newManifest(cfg, measure *config.Bot, resources *wz.Resources) (*Manifest, error) {
	m := &Manifest{Version: measure.Measure.Version}
	m.From, _ = os.Hostname()
	if out, err := exec.Command("git", "describe", "--always", "--dirty", "--exclude=*").Output(); err == nil {
		m.Revision = strings.TrimSpace(string(out))
	}
	for _, c := range measure.Measure.Characters {
		m.Characters = append(m.Characters, CatalogCharacter{Class: c.Class, Level: c.Level})
	}
	suites, err := botactor.LoadSuites(cfg.ScriptDir)
	if err != nil {
		return nil, err
	}
	for _, suite := range suites {
		entry := &CatalogSuite{Name: suite.Name, Serial: suite.Serial, Explicit: suite.Explicit, TimeoutMs: cfg.SuiteTimeoutMs}
		if suite.TimeoutMs > 0 {
			entry.TimeoutMs = suite.TimeoutMs
		}
		entry.Title, entry.Bots, err = suite.Describe(cfg, resources)
		if err != nil {
			entry.Error = err.Error()
		}
		m.Suites = append(m.Suites, entry)
	}
	m.Data, err = dataSum(cfg.WzPath)
	return m, err
}

// copyTree copies the file or the directory at from.
func copyTree(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.CopyFS(to, os.DirFS(from))
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}

// pack writes the files of dir to bundle, which may lie in dir. The same files make the same bundle.
func pack(dir, bundle string) (err error) {
	file, err := os.Create(bundle)
	if err != nil {
		return err
	}
	zipped, _ := gzip.NewWriterLevel(file, gzip.BestSpeed)
	packed := tar.NewWriter(zipped)
	defer func() { err = errors.Join(err, packed.Close(), zipped.Close(), file.Close()) }()
	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == bundle {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if err := packed.WriteHeader(&tar.Header{Name: filepath.ToSlash(name), Mode: 0o755, Size: int64(len(data))}); err != nil {
			return err
		}
		_, err = packed.Write(data)
		return err
	})
}

// unpack lays a bundle out in dir.
func unpack(bundle io.Reader, dir string) error {
	zipped, err := gzip.NewReader(bundle)
	if err != nil {
		return err
	}
	files := tar.NewReader(zipped)
	for {
		header, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(header.Name) {
			return fmt.Errorf("the bundle has %q, which lies outside it", header.Name)
		}
		to := filepath.Join(dir, filepath.FromSlash(header.Name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		file, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(file, files)
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
}

func readManifest(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, codeManifest))
	if err != nil {
		return nil, err
	}
	m := &Manifest{}
	return m, json.Unmarshal(data, m)
}

func send(bundle, url, token string) error {
	file, err := os.Open(bundle)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPut, url, file)
	if err != nil {
		return err
	}
	req.ContentLength = info.Size()
	req.Header.Set(TokenHeader, token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var answer struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	_ = json.NewDecoder(res.Body).Decode(&answer)
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the master refused the code: %s %s", res.Status, answer.Error)
	}
	log.Printf("push: the master runs code %s (%.1f MB)", answer.ID, float64(info.Size())/1e6)
	return nil
}
