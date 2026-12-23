package cluster

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/boyism80/fm/common/config"
	"github.com/boyism80/fm/maple/wz"
)

const (
	stageConfig = "measure.yaml"
	stageBundle = "bundle.tar.gz"
	stageBrain  = "script/load"
	stageGame   = "../services/game/script"
	stageData   = "data.sum"
)

// stage is all a measurement runs with but the game data, which each machine has, laid out as in the repository: the bot
// built from the working tree, for this machine and for the measurers, its scripts, the config, the tapes it names, and
// the sum the data of a measurer must have (dataSum).
type stage struct {
	dir    string
	root   string
	wz     string
	bundle string
}

func newStage(dir string) (*stage, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// The master runs in bot.
	root, err := filepath.Abs("..")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(root, "cmd", "bot")); err != nil {
		return nil, fmt.Errorf("a measurement builds the bot from its source, and the master runs without it: %w", err)
	}
	return &stage{dir: filepath.Join(dir, "stage"), root: root, bundle: filepath.Join(dir, stageBundle)}, os.MkdirAll(dir, 0o755)
}

func (s *stage) bot() string { return filepath.Join(s.dir, "bot") }
func (s *stage) program() string {
	return filepath.Join(s.dir, programPath(runtime.GOOS, runtime.GOARCH))
}

// programPath is where a stage has the bot of a platform.
func programPath(system, arch string) string {
	name := "bot"
	if system == "windows" {
		name += ".exe"
	}
	return filepath.Join("bin", system+"-"+arch, name)
}

func (s *stage) fill(ctx context.Context, cfg *config.Bot) error {
	platforms := [][2]string{{"linux", "amd64"}}
	if own := [2]string{runtime.GOOS, runtime.GOARCH}; !slices.Contains(platforms, own) {
		platforms = append(platforms, own)
	}
	for _, p := range platforms {
		build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-tags", "timetzdata", "-o", filepath.Join(s.dir, programPath(p[0], p[1])), "./cmd/bot")
		build.Dir = s.root
		build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+p[0], "GOARCH="+p[1])
		if out, err := build.CombinedOutput(); err != nil {
			return fmt.Errorf("build for %s: %w\n%s", p[0], err, out)
		}
	}

	if err := os.CopyFS(filepath.Join(s.bot(), stageBrain), os.DirFS(cfg.Load.BrainDir)); err != nil {
		return err
	}
	if err := os.CopyFS(filepath.Join(s.bot(), stageGame), os.DirFS(cfg.GameScriptDir)); err != nil {
		return err
	}
	tapes := slices.Clone(cfg.Sim.BuffTapes)
	for _, c := range cfg.Measure.Characters {
		tapes = append(tapes, c.Tape)
	}
	slices.Sort(tapes)
	for _, tape := range slices.Compact(tapes) {
		if !filepath.IsLocal(tape) {
			return fmt.Errorf("the tape %s is not under bot", tape)
		}
		data, err := os.ReadFile(tape)
		if err != nil {
			return err
		}
		to := filepath.Join(s.bot(), tape)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(to, data, 0o644); err != nil {
			return err
		}
	}

	staged := *cfg
	var err error
	if staged.Measure.Store, err = filepath.Abs(cfg.Measure.Store); err != nil {
		return err
	}
	if s.wz, err = filepath.Abs(wz.FindWzPath(cfg.WzPath)); err != nil {
		return err
	}
	sum, err := dataSum(s.wz)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.dir, stageData), []byte(sum), 0o644); err != nil {
		return err
	}
	staged.Load.BrainDir, staged.GameScriptDir = stageBrain, stageGame
	data, err := yaml.Marshal(&staged)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.bot(), stageConfig), data, 0o644); err != nil {
		return err
	}
	return s.pack(ctx)
}

// pack writes the bundle the measurers fetch.
func (s *stage) pack(ctx context.Context) (err error) {
	file, err := os.Create(s.bundle)
	if err != nil {
		return err
	}
	zipped, _ := gzip.NewWriterLevel(file, gzip.BestSpeed)
	bundle := tar.NewWriter(zipped)
	defer func() { err = errors.Join(err, bundle.Close(), zipped.Close(), file.Close()) }()
	return filepath.WalkDir(s.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return ctx.Err()
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(s.dir, path)
		if err != nil {
			return err
		}
		if err := bundle.WriteHeader(&tar.Header{Name: filepath.ToSlash(name), Mode: 0o755, Size: int64(len(data))}); err != nil {
			return err
		}
		_, err = bundle.Write(data)
		return err
	})
}

// remove leaves of the measurement only its log and what came of it.
func (s *stage) remove() {
	if err := errors.Join(os.RemoveAll(s.dir), os.RemoveAll(s.bundle)); err != nil {
		log.Printf("master: %v", err)
	}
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
