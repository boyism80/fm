package wz

import (
	"encoding/xml"
	"os"
	"strconv"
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
