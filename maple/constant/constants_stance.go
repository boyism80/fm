package constant

type StanceKind uint8

const (
	StanceDefault  StanceKind = 0
	StanceWalk     StanceKind = 2
	StanceStanding StanceKind = 4
	StanceJump     StanceKind = 6
	StanceAttack   StanceKind = 8
	StanceProne    StanceKind = 10
	StanceLadder   StanceKind = 14
	StanceRope     StanceKind = 16
	StanceSit      StanceKind = 21
)

// A stance is the client's move action times two, plus one facing left; the client plays move action 6 as fly (the
// swim pose), 7 as ladder and 8 as rope (0x443910).

const (
	StanceDefaultValue  = 0
	StanceWalkRight     = 2
	StanceWalkLeft      = 3
	StanceStandingRight = 4
	StanceStandingLeft  = 5
	StanceJumpRight     = 6
	StanceJumpLeft      = 7
	StanceAttackRight   = 8
	StanceAttackLeft    = 9
	StanceProneRight    = 10
	StanceProneLeft     = 11
	StanceLadderRight   = 14
	StanceLadderLeft    = 15
	StanceRopeRight     = 16
	StanceRopeLeft      = 17
	StanceSitValue      = 21
)

// A pet's stance numbers its own actions past the jump (0x5F7B5D): it swims with move action 6 and hangs, on a rope or a
// ladder, with 15.

const (
	StancePetSwimRight = 12
	StancePetSwimLeft  = 13
	StancePetHangRight = 30
	StancePetHangLeft  = 31
)

func AllStanceConstants() map[string]uint8 {
	return map[string]uint8{
		"Default":       StanceDefaultValue,
		"WalkRight":     StanceWalkRight,
		"WalkLeft":      StanceWalkLeft,
		"Walk":          StanceWalkRight,
		"StandingRight": StanceStandingRight,
		"StandingLeft":  StanceStandingLeft,
		"Standing":      StanceStandingRight,
		"JumpRight":     StanceJumpRight,
		"JumpLeft":      StanceJumpLeft,
		"Jump":          StanceJumpRight,
		"AttackRight":   StanceAttackRight,
		"AttackLeft":    StanceAttackLeft,
		"Attack":        StanceAttackRight,
		"ProneRight":    StanceProneRight,
		"ProneLeft":     StanceProneLeft,
		"Prone":         StanceProneRight,
		"RopeRight":     StanceRopeRight,
		"RopeLeft":      StanceRopeLeft,
		"Rope":          StanceRopeRight,
		"LadderRight":   StanceLadderRight,
		"LadderLeft":    StanceLadderLeft,
		"Ladder":        StanceLadderRight,
		"Sit":           StanceSitValue,
	}
}

var StanceGroupByKind = map[StanceKind][]uint8{
	StanceDefault:  {StanceDefaultValue},
	StanceWalk:     {StanceWalkRight, StanceWalkLeft},
	StanceStanding: {StanceStandingRight, StanceStandingLeft},
	StanceJump:     {StanceJumpRight, StanceJumpLeft},
	StanceAttack:   {StanceAttackRight, StanceAttackLeft},
	StanceProne:    {StanceProneRight, StanceProneLeft},
	StanceRope:     {StanceRopeRight, StanceRopeLeft},
	StanceLadder:   {StanceLadderRight, StanceLadderLeft},
	StanceSit:      {StanceSitValue},
}
