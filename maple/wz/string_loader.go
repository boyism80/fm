package wz

import (
	"encoding/xml"
	"os"
	"strconv"
)

func (sd *StringData) CountStrings() int {
	return len(sd.MapStrings) +
		len(sd.MobStrings) +
		len(sd.NpcStrings) +
		len(sd.SkillStrings) +
		len(sd.ItemStrings)
}

func loadSimpleStrings(path string) (*map[uint32]map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	result := make(map[uint32]map[string]string)

	var processNode func(n *node)
	processNode = func(n *node) {
		id, err := strconv.ParseUint(n.Name, 10, 32)
		if err != nil {
			for i := range n.Children {
				processNode(&n.Children[i])
			}
			return
		}

		stringData := make(map[string]string)
		for _, field := range n.Strings {
			stringData[field.Name] = field.Value
		}
		result[uint32(id)] = stringData
	}

	for i := range root.Children {
		processNode(&root.Children[i])
	}

	return &result, nil
}

func (r *Resources) GetMapName(mapId uint32) (mapName, streetName string) {
	mapData := r.Strings.MapStrings[mapId]
	return mapData["mapName"], mapData["streetName"]
}

func (r *Resources) GetMobName(mobId uint32) string {
	if mobData, ok := r.Strings.MobStrings[mobId]; ok {
		return mobData["name"]
	}
	return ""
}

func (r *Resources) GetNpcName(npcId uint32) string {
	if npcData, ok := r.Strings.NpcStrings[npcId]; ok {
		return npcData["name"]
	}
	return ""
}

func (r *Resources) GetSkillName(skillId uint32) string {
	if skillData, ok := r.Strings.SkillStrings[skillId]; ok {
		return skillData["name"]
	}
	return ""
}

func (r *Resources) GetItemName(itemId uint32) string {
	return r.Strings.ItemStrings[itemId]["name"]
}
