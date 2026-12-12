package sim

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/boyism80/fm/bot"
	"github.com/boyism80/fm/bot/conn"
	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/dto"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/protocol/response"
)

// readyNotice is the reply to the last setup command of a load bot (load.playerModeDone): the character is made.
const readyNotice = "플레이어 모드: enabled"

// tapeLine is one packet of a recorded run (bot.tape).
type tapeLine struct {
	in     bool
	opcode uint16
	body   []byte
}

// recording is what a live run recorded: the packets that made the character, up to its ready notice, and what the
// game server's scripts decide that the world takes as recorded, since it cannot run them: the buff each skill gave,
// whether cast on the tape or on before it began, the summon it called, how much a level grew the HP and MP, and how
// many of each rechargeable item a slot held.
type recording struct {
	made    []tapeLine
	buffs   map[uint32]castBuff
	summons map[uint32]response.SpawnSummon
	growHP  int32
	growMP  int32
	fullest map[uint32]uint16
	// invincible tells a character the server took no HP of when hit (the admin command 무적, services/game
	// Character.invincible): it answered the hit it reported with no stats.
	invincible bool
}

// castBuff is the buff a cast of a skill gave.
type castBuff struct {
	duration time.Duration
	entries  []dto.BuffEntry
}

func readTape(path string) ([]tapeLine, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []tapeLine
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<24)
	for scanner.Scan() {
		parts := strings.Split(scanner.Text(), " ")
		if len(parts) < 3 {
			continue
		}
		opcode, err := strconv.ParseUint(parts[2], 16, 16)
		if err != nil {
			return nil, fmt.Errorf("tape %s: %w", path, err)
		}
		var body []byte
		if len(parts) > 3 {
			if body, err = hex.DecodeString(parts[3]); err != nil {
				return nil, fmt.Errorf("tape %s: %w", path, err)
			}
		}
		lines = append(lines, tapeLine{in: parts[1] == "in", opcode: uint16(opcode), body: body})
	}
	return lines, scanner.Err()
}

// study reads a recorded run, following the character it made on scratch.
func study(lines []tapeLine, scratch *bot.Bot) (*recording, error) {
	rec := &recording{buffs: make(map[uint32]castBuff), summons: make(map[uint32]response.SpawnSummon), fullest: make(map[uint32]uint16)}
	ready := false
	var cast uint32
	var struck bool
	var grownHP, grownMP, levels int32
	for _, line := range lines {
		if !line.in {
			if !ready {
				continue
			}
			if line.opcode == uint16((&request.Damaged{}).Opcode()) {
				struck = true
			}
			if pkt, ok := decodeRequest(line); ok {
				cast = pkt.SkillID
			} else if line.opcode != uint16((&request.MoveMob{}).Opcode()) && line.opcode != uint16((&request.MovePlayer{}).Opcode()) {
				cast = 0
			}
			continue
		}
		pkt, err := conn.Decode(line.opcode, line.body)
		if err != nil || pkt == nil {
			if !ready {
				rec.made = append(rec.made, line)
			}
			continue
		}
		if u, ok := pkt.(*response.UpdateStats); ok && struck {
			if _, hurt := u.Stats[constant.StatHP]; hurt || len(u.Stats) == 0 {
				rec.invincible, struck = !hurt, false
			}
		}
		// A buff of its own skill before the ready notice was on when the tape began (services/game StartTape): it is
		// what the skill gives, and the character starts without it, as a load bot does, to cast it itself.
		if b, ok := pkt.(*response.UpdateSelfBuff); ok && !ready && scratch.Skills[uint32(b.BuffID)] > 0 {
			rec.buffs[uint32(b.BuffID)] = castBuff{duration: b.Duration, entries: b.Buffs}
			continue
		}
		level, maxHP, maxMP := scratch.Level, scratch.MaxHP, scratch.MaxMP
		scratch.Update(pkt)
		if !ready {
			rec.made = append(rec.made, line)
			if n, ok := pkt.(*response.Notice); ok && strings.Contains(n.Message, readyNotice) {
				ready = true
			}
		} else if scratch.Level == level+1 {
			grownHP += int32(scratch.MaxHP) - int32(maxHP)
			grownMP += int32(scratch.MaxMP) - int32(maxMP)
			levels++
		}
		if b, ok := pkt.(*response.UpdateSelfBuff); ok && cast != 0 && b.BuffID == int32(cast) {
			rec.buffs[cast] = castBuff{duration: b.Duration, entries: b.Buffs}
		}
		if s, ok := pkt.(*response.SpawnSummon); ok && scratch.Skills[uint32(s.SkillID)] > 0 {
			rec.summons[uint32(s.SkillID)] = *s
		}
		for _, bag := range scratch.Items {
			for _, held := range bag {
				if rec.fullest[held.ItemID] < held.Count {
					rec.fullest[held.ItemID] = held.Count
				}
			}
		}
	}
	if !ready {
		return nil, fmt.Errorf("the tape never reaches the ready notice %q", readyNotice)
	}
	if levels > 0 {
		rec.growHP, rec.growMP = grownHP/levels, grownMP/levels
	}
	return rec, nil
}

// decodeRequest reads the skill of a recorded ActiveSkill the bot sent: its old position, then the skill.
func decodeRequest(line tapeLine) (*request.ActiveSkill, bool) {
	if line.opcode != uint16((&request.ActiveSkill{}).Opcode()) || len(line.body) < 8 {
		return nil, false
	}
	return &request.ActiveSkill{SkillID: uint32(line.body[4]) | uint32(line.body[5])<<8 | uint32(line.body[6])<<16 | uint32(line.body[7])<<24}, true
}
