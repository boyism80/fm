package wz

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/boyism80/fm/types"
)

// Action is a character action's timing: Delay is the sum of its frame delays, the time the client holds the
// character in it, and Hit is when within it the attack lands.
type Action struct {
	Delay, Hit int
}

// loadActions reads each character action's timing as the client does (0x4064F5). A frame without a delay takes
// 150. A plain action hits at the start of its last frame. A composite action, whose frames borrow other actions'
// frames, hits after its frames whose delay is written negative.
func loadActions(path string) (map[string]Action, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	actions := make(map[string]Action)
	for i := range root.Children {
		action := &root.Children[i]
		var timing Action
		composite := false
		last := 0
		for j := range action.Children {
			frame := &action.Children[j]
			if _, err := strconv.Atoi(frame.Name); err != nil {
				continue
			}
			delay := frame.Int("delay", 150)
			if frame.Text("action", "") != "" {
				composite = true
			}
			if delay < 0 {
				delay = -delay
				timing.Hit += delay
			}
			timing.Delay += delay
			last = delay
		}
		if timing.Delay == 0 {
			continue
		}
		if !composite {
			timing.Hit = timing.Delay - last
		}
		actions[action.Name] = timing
	}
	return actions, nil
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
