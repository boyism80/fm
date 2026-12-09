package load

import (
	"slices"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/protocol/request"
	"github.com/boyism80/fm/types"
)

// keyDowns are the attacks the client makes by holding their key (Skill_IsKeyDown 0x4CF4ED), with the longest hold
// it counts (Skill_KeyDownMaxTime 0x7A39F0). The Monster Magnets are keydown skills too, but pull mobs rather than
// strike them, and the hunt never picks them.
var keyDowns = map[constant.SkillID]time.Duration{
	constant.SkillBigBang:             2 * time.Second,
	constant.SkillBigBang2221001:      2 * time.Second,
	constant.SkillBigBang2321001:      2 * time.Second,
	constant.SkillPiercing:            2 * time.Second,
	constant.SkillStormArrow:          2 * time.Second,
	constant.SkillRapidFire:           2 * time.Second,
	constant.SkillStormArrowCygnus:    2 * time.Second,
	constant.SkillCorkscrewBlow:       time.Second,
	constant.SkillCorkscrewBlowCygnus: time.Second,
	constant.SkillGrenade:             time.Second,
	constant.SkillPoisonBomb:          time.Second,
}

// keyDownStreams shoot again and again while the key is held and stop with it, instead of striking once on release
// (UserLocal_Update 0x7A36C6, Skill_KeyDownRelease 0x7B1897).
var keyDownStreams = []constant.SkillID{constant.SkillStormArrow, constant.SkillRapidFire, constant.SkillStormArrowCygnus}

// keyDownShot is how often a held stream shoots. The client shoots once more than 100 ms passed since the last shot
// (UserLocal_Update 0x7A36DD), skipping the action and the count in place (UserLocal_TryShootAttack 0x7AA7AC); the
// server takes at most 8 attacks a second (cheat_tracker attackRatePerSecond), so the bot shoots that often.
const keyDownShot = 125 * time.Millisecond

// keyDown is the keydown attack the bot holds: since when, facing which way, and when a stream next shoots.
type keyDown struct {
	skill uint32
	left  bool
	start time.Time
	shot  time.Time
}

func isStream(skill uint32) bool {
	return slices.Contains(keyDownStreams, constant.SkillID(skill))
}

// strikeTime is how long one attack of the skill holds the bot, swung in the given time: the swing, after the full
// hold of a keydown attack that strikes on release, or the shot interval of a stream.
func strikeTime(skill uint32, swing time.Duration) time.Duration {
	hold, ok := keyDowns[constant.SkillID(skill)]
	switch {
	case !ok:
		return swing
	case isStream(skill):
		return keyDownShot
	}
	return hold + swing
}

// chargeFactor is what a keydown attack held for charge does of its full damage: (10 + 90·held/longest)%, the held
// time truncated to the longest hold (the server's attack.ordinary, as the client figures it). A stream's shots go
// with no charge and do their full damage.
func chargeFactor(skill uint32, charge uint32) float64 {
	hold, ok := keyDowns[constant.SkillID(skill)]
	if !ok || charge == 0 {
		return 1
	}
	longest := float64(hold.Milliseconds())
	return float64(10+int(90*min(float64(charge), longest)/longest)) / 100
}

// press starts a keydown attack the way the client does when its key goes down (Skill_KeyDownStart 0x7BD712): it
// sends the skill with the facing and the skill's prepare action, so the others see the character gather it.
func (e *huntExec) press(a *BotActor, skill uint32, left bool) status {
	sk := a.wz.Skills[skill]
	flags := actionCodes[sk.Prepare] & 0x7F
	if left {
		flags |= 0x80
	}
	pkt := &request.SkillEffect{SkillID: skill, Level: uint8(a.b.Skills[skill]), Flags: flags, Speed: uint8(a.stats().attackSpeed)}
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	a.held = &keyDown{skill: skill, left: left, start: a.now, shot: a.now}
	return status{kind: running}
}

// hold goes on with the keydown attack held. A stream shoots at what is in front each interval and lets go once
// nothing is or it cannot shoot; another lets go at the longest hold and strikes then with the time held, at least
// 30 ms (Skill_KeyDownRelease 0x7B17F5).
func (e *huntExec) hold(a *BotActor, me types.Point[int16]) status {
	k := a.held
	if isStream(k.skill) {
		if a.now.Before(k.shot) {
			return status{kind: running}
		}
		o := e.pick(a, me, []attackChoice{{ID: k.skill}}, []bool{k.left}, false, nil, a.spare())
		if o.skill == 0 || len(o.targets) == 0 {
			return e.release(a)
		}
		pkt, st := a.attack(k.skill, o.action, me, k.left, o.targets, 0)
		if err := a.b.Send(pkt); err != nil {
			return failWith("SEND")
		}
		a.strikeSent(st)
		k.shot = k.shot.Add(keyDownShot)
		if k.shot.Before(a.now) {
			k.shot = a.now.Add(keyDownShot)
		}
		return status{kind: running}
	}
	held := a.now.Sub(k.start)
	if held < keyDowns[constant.SkillID(k.skill)] {
		return status{kind: running}
	}
	a.held = nil
	o := e.pick(a, me, []attackChoice{{ID: k.skill}}, []bool{k.left}, false, nil, int(a.b.MP))
	action, targets := o.action, o.targets
	if len(targets) == 0 {
		action = a.attackAction(k.skill, a.stats())
	}
	longest := keyDowns[constant.SkillID(k.skill)]
	pkt, st := a.attack(k.skill, action, me, k.left, targets, uint32(min(max(held, 30*time.Millisecond), longest).Milliseconds()))
	if err := a.b.Send(pkt); err != nil {
		return failWith("SEND")
	}
	a.strikeSent(st)
	return status{kind: running}
}

// release lets go of a held stream: the client sends the skill as cancelled, which ends the gathering the others see
// (Skill_SendCancel 0x7C01CE).
func (e *huntExec) release(a *BotActor) status {
	k := a.held
	a.held = nil
	if err := a.b.Send(&request.CancelBuff{SourceID: int32(k.skill)}); err != nil {
		return failWith("SEND")
	}
	return status{kind: running}
}
