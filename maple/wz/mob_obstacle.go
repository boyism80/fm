package wz

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// mobObstacles is the damage map objects do to the mobs they hit, by objectKey.
type mobObstacles map[string]uint32

func objectKey(image, l0, l1, l2 string) string {
	return strings.Join([]string{image, l0, l1, l2}, "/")
}

// The first state of an object is its own node, the others are its children s1, s2 and so on.
func (n *node) mobDamage() uint32 {
	damage := max(n.Int("mobdamage", 0), 0)
	for i := range n.Children {
		damage = max(damage, n.Children[i].Int("mobdamage", 0))
	}
	return uint32(damage)
}

func loadMobObstacles(objPath string) (mobObstacles, error) {
	files, err := filepath.Glob(filepath.Join(objPath, "*.img.xml"))
	if err != nil {
		return nil, err
	}
	obstacles := mobObstacles{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var root node
		if err := xml.Unmarshal(data, &root); err != nil {
			return nil, err
		}
		image := strings.TrimSuffix(filepath.Base(file), ".img.xml")
		for _, l0 := range root.Children {
			for _, l1 := range l0.Children {
				for _, l2 := range l1.Children {
					if damage := l2.mobDamage(); damage > 0 {
						obstacles[objectKey(image, l0.Name, l1.Name, l2.Name)] = damage
					}
				}
			}
		}
	}
	return obstacles, nil
}

func (o mobObstacles) damagesIn(root *node) map[uint32]struct{} {
	damages := map[uint32]struct{}{}
	for _, layer := range root.Children {
		if _, err := strconv.Atoi(layer.Name); err != nil {
			continue
		}
		objects := layer.find("obj")
		if objects == nil {
			continue
		}
		for i := range objects.Children {
			object := &objects.Children[i]
			key := objectKey(object.Text("oS", ""), object.Text("l0", ""), object.Text("l1", ""), object.Text("l2", ""))
			if damage := o[key]; damage > 0 {
				damages[damage] = struct{}{}
			}
		}
	}
	return damages
}

// HasObstacleDamage tells whether an obstacle of the map can do the damage to a mob. The client varies it by a tenth
// (MapStage_FindObstacleHit 0x589A4B).
func (m *Map) HasObstacleDamage(damage uint32) bool {
	for base := range m.ObstacleDamages {
		if damage >= base-base/10 && damage <= base+base/10 {
			return true
		}
	}
	return false
}
