package constant

type RockPaperScissorsMode uint8

const (
	RockPaperScissorsLackMeso  RockPaperScissorsMode = 6
	RockPaperScissorsEtcFull   RockPaperScissorsMode = 7
	RockPaperScissorsOpen      RockPaperScissorsMode = 8
	RockPaperScissorsStarted   RockPaperScissorsMode = 9
	RockPaperScissorsTimedOut  RockPaperScissorsMode = 10
	RockPaperScissorsResult    RockPaperScissorsMode = 11
	RockPaperScissorsNextRound RockPaperScissorsMode = 12
	RockPaperScissorsClosed    RockPaperScissorsMode = 13
	RockPaperScissorsReset     RockPaperScissorsMode = 14
)

type RockPaperScissorsAction uint8

const (
	RockPaperScissorsActionStart    RockPaperScissorsAction = 0
	RockPaperScissorsActionChoose   RockPaperScissorsAction = 1
	RockPaperScissorsActionTimeOut  RockPaperScissorsAction = 2
	RockPaperScissorsActionContinue RockPaperScissorsAction = 3
	RockPaperScissorsActionQuit     RockPaperScissorsAction = 4
	RockPaperScissorsActionRetry    RockPaperScissorsAction = 5
)

type RockPaperScissorsHand uint8

const (
	RockPaperScissorsHandRock RockPaperScissorsHand = iota
	RockPaperScissorsHandPaper
	RockPaperScissorsHandScissors
	RockPaperScissorsHandCount
)
