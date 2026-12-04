package wz

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/boyism80/fm/types"
)

// loadActionDelays sums the frame delays of each character action; the client holds the character in an action
// for that long before it takes the next one.
func loadActionDelays(path string) (map[string]int, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	delays := make(map[string]int)
	for i := range root.Children {
		action := &root.Children[i]
		total := 0
		for j := range action.Children {
			frame := &action.Children[j]
			if _, err := strconv.Atoi(frame.Name); err != nil {
				continue
			}
			total += max(frame.Int("delay", 0), -frame.Int("delay", 0))
		}
		if total > 0 {
			delays[action.Name] = total
		}
	}
	return delays, nil
}

// loadAfterImages reads the swing box of each action of every afterimage kind, by level: the box the client hits
// mobs in when it swings a weapon of that kind (AfterImage_GetSwingBox 0x40944C reads its lt and rb).
func loadAfterImages(dir string) (map[string][]map[string]types.Rect[int32], error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.img.xml"))
	if err != nil {
		return nil, err
	}
	afterImages := make(map[string][]map[string]types.Rect[int32])
	for _, path := range files {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		var root node
		err = xml.NewDecoder(file).Decode(&root)
		file.Close()
		if err != nil {
			return nil, err
		}

		var levels []map[string]types.Rect[int32]
		for i := range root.Children {
			level, err := strconv.Atoi(root.Children[i].Name)
			if err != nil {
				continue
			}
			boxes := make(map[string]types.Rect[int32])
			for j := range root.Children[i].Children {
				action := &root.Children[i].Children[j]
				corners := make(map[string]types.Point[int32])
				for _, v := range action.Vectors {
					corners[v.Name] = types.Point[int32]{X: int32(v.X), Y: int32(v.Y)}
				}
				lt, okLT := corners["lt"]
				rb, okRB := corners["rb"]
				if okLT && okRB {
					boxes[action.Name] = types.NewRect(lt, rb)
				}
			}
			for len(levels) <= level {
				levels = append(levels, nil)
			}
			levels[level] = boxes
		}
		afterImages[strings.TrimSuffix(filepath.Base(path), ".img.xml")] = levels
	}
	return afterImages, nil
}
