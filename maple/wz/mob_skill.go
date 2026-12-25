package wz

import (
	"encoding/xml"
	"os"
	"strconv"

	"github.com/boyism80/fm/types"
)

type MobSkillSlot struct {
	Slot     int
	SkillID  uint32
	Level    uint8
	Action   int
	Duration int
}

type MobAttack struct {
	Index        int
	DeadlyAttack bool
	Knockback    bool
	MpBurn       int
	MpCon        int
	DiseaseSkill uint32
	DiseaseLevel uint8
	AttackAfter  int
	PADamage     int
	MADamage     int
	Magic        bool
	RangeR       int
	RangeBounds  types.Rect[int32]
	HasRange     bool
	Duration     int

	Form                            MobAttackForm
	GroundOnly                      bool
	BallSpeed                       int
	MuzzleOffset                    types.Point[int32]
	AreaStart, AreaCount, AreaPicks int
}

type MobSkillLevelData struct {
	SkillWz     *Skill
	SkillID     uint32
	Level       uint8
	HpPercent   int
	MpCon       int
	X           int
	Y           int
	DurationMs  int64
	CooltimeMs  int64
	Prop        float32
	Limit       int16
	ElemAttr    string
	SpawnEffect int
	SummonOnce  bool
	Summons     []uint32
	Bounds      types.Rect[int32]
}

func (m *Mob) HasSkill(skillID uint32, level uint8) bool {
	if m == nil {
		return false
	}
	for _, slot := range m.Skills {
		if slot.SkillID == skillID && slot.Level == level {
			return true
		}
	}
	return false
}

// Attack takes the client's 0-based attack number; WZ names the first attack "attack1".
func (m *Mob) Attack(number int) *MobAttack {
	for i := range m.Attacks {
		if m.Attacks[i].Index == number+1 {
			return &m.Attacks[i]
		}
	}
	return nil
}

func parseMobInfoSkills(skillRoot node) []MobSkillSlot {
	var out []MobSkillSlot
	for _, slotDir := range skillRoot.Children {
		slot, err := strconv.Atoi(slotDir.Name)
		if err != nil {
			continue
		}
		skillID := slotDir.Int("skill", 0)
		level := slotDir.Int("level", 0)
		if skillID <= 0 || level <= 0 {
			continue
		}
		entry := MobSkillSlot{
			Slot:    slot,
			SkillID: uint32(skillID),
			Level:   uint8(level),
			Action:  -1,
		}
		if action := slotDir.Int("action", -1); action >= 0 {
			entry.Action = action
		}
		out = append(out, entry)
	}
	return out
}

func parseMobAttackInfo(attackIndex int, info *node) *MobAttack {
	if info == nil {
		return nil
	}
	attack := &MobAttack{
		Index:        attackIndex,
		DiseaseSkill: uint32(info.Int("disease", 0)),
		DiseaseLevel: uint8(info.Int("level", 0)),
		MpCon:        info.Int("conMP", 0),
		MpBurn:       info.Int("mpBurn", 0),
		AttackAfter:  info.Int("attackAfter", 0),
		PADamage:     info.Int("PADamage", 0),
		MADamage:     info.Int("MADamage", 0),
		Magic:        info.Int("magic", 0) > 0,
		Knockback:    info.Int("knockback", 0) != 0,
		Form:         MobAttackForm(info.Int("type", 0)),
		GroundOnly:   info.Int("jumpAttack", 0) != 0,
		BallSpeed:    info.Int("bulletSpeed", 100),
	}
	if _, ok := info.IntOK("deadlyAttack"); ok || info.find("deadlyAttack") != nil {
		attack.DeadlyAttack = true
	}
	rangeNode := info.find("range")
	if rangeNode != nil {
		attack.RangeR = rangeNode.Int("r", 0)
		attack.RangeBounds = GetRectFromWzNode(rangeNode)
		attack.AreaStart = rangeNode.Int("start", 0)
		attack.AreaCount = min(rangeNode.Int("areaCount", 0), mobSpotsMost)
		attack.AreaPicks = rangeNode.Int("attackCount", 0)
		for _, v := range rangeNode.Vectors {
			if v.Name == "sp" {
				attack.MuzzleOffset = types.Point[int32]{X: int32(v.X), Y: int32(v.Y)}
			}
		}
		attack.HasRange = attack.RangeR > 0 || attack.RangeBounds != (types.Rect[int32]{})
	}
	return attack
}

func parseMobAttacks(root node) []MobAttack {
	var out []MobAttack
	for _, ch := range root.Children {
		if len(ch.Name) < 7 || ch.Name[:6] != "attack" {
			continue
		}
		suffix := ch.Name[6:]
		index, err := strconv.Atoi(suffix)
		if err != nil || index < 1 {
			continue
		}
		info := ch.find("info")
		attack := parseMobAttackInfo(index, info)
		if attack == nil {
			continue
		}
		for _, frame := range ch.Canvases {
			attack.Duration += frame.Int("delay", 0)
		}
		out = append(out, *attack)
	}
	return out
}

func parseMobSkillSummons(levelNode *node) []uint32 {
	if levelNode == nil {
		return nil
	}
	var summons []uint32
	for i := 0; ; i++ {
		key := strconv.Itoa(i)
		found := false
		for _, intf := range levelNode.Ints {
			if intf.Name == key {
				summons = append(summons, uint32(intf.Value))
				found = true
				break
			}
		}
		if found {
			continue
		}
		child := levelNode.find(key)
		if child == nil {
			break
		}
		val := child.Int("id", 0)
		if val == 0 {
			for _, intf := range child.Ints {
				if intf.Name == "id" || intf.Name == "value" {
					val = intf.Value
					break
				}
			}
			if val == 0 && len(child.Ints) > 0 {
				val = child.Ints[0].Value
			}
			if val == 0 && child.Value != "" {
				if parsed, err := strconv.Atoi(child.Value); err == nil {
					val = parsed
				}
			}
		}
		if val <= 0 {
			break
		}
		summons = append(summons, uint32(val))
	}
	return summons
}

func parseMobSkillLevel(skillID uint32, level uint8, levelNode *node) *MobSkillLevelData {
	if levelNode == nil {
		return nil
	}
	data := &MobSkillLevelData{
		SkillID:     skillID,
		Level:       level,
		HpPercent:   levelNode.Int("hp", 100),
		MpCon:       levelNode.Int("mpCon", 0),
		X:           levelNode.Int("x", 1),
		Y:           levelNode.Int("y", 1),
		DurationMs:  int64(levelNode.Int("time", 0)) * 1000,
		CooltimeMs:  int64(levelNode.Int("interval", 0)) * 1000,
		Prop:        float32(levelNode.Int("prop", 100)) / 100,
		Limit:       int16(levelNode.Int("limit", 0)),
		ElemAttr:    levelNode.Text("elemAttr", ""),
		SpawnEffect: levelNode.Int("summonEffect", 0),
		SummonOnce:  levelNode.Int("summonOnce", 0) > 0,
		Summons:     parseMobSkillSummons(levelNode),
		Bounds:      GetRectFromWzNode(levelNode),
	}
	return data
}

func (d *MobSkillLevelData) Area(x, y int32, facingLeft bool) (types.Rect[int32], bool) {
	if d.Bounds == (types.Rect[int32]{}) {
		return types.Rect[int32]{}, false
	}
	if facingLeft {
		return d.Bounds.AtOrigin(types.Point[int32]{X: x, Y: y}), true
	}
	return types.Rect[int32]{Left: x - d.Bounds.Right, Top: y + d.Bounds.Top, Right: x - d.Bounds.Left, Bottom: y + d.Bounds.Bottom}, true
}

func loadMobSkillData(path string) (map[uint32]map[uint8]*MobSkillLevelData, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	out := make(map[uint32]map[uint8]*MobSkillLevelData)
	for _, skillDir := range root.Children {
		skillID64, err := strconv.ParseUint(skillDir.Name, 10, 32)
		if err != nil {
			continue
		}
		skillID := uint32(skillID64)
		skillWz := &Skill{ID: skillID, MobSkill: true}
		levelRoot := skillDir.find("level")
		if levelRoot == nil {
			continue
		}
		for _, levelDir := range levelRoot.Children {
			level64, err := strconv.ParseUint(levelDir.Name, 10, 8)
			if err != nil || level64 == 0 {
				continue
			}
			level := uint8(level64)
			data := parseMobSkillLevel(skillID, level, &levelDir)
			if data == nil {
				continue
			}
			data.SkillWz = skillWz
			levels, ok := out[skillID]
			if !ok {
				levels = make(map[uint8]*MobSkillLevelData)
				out[skillID] = levels
			}
			levels[level] = data
		}
	}
	return out, nil
}
