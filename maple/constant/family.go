package constant

import "time"

const FamilyAnswerDuration = 60 * time.Second

const FamilyMoveDuration = 20 * time.Second

const FamilyMaxJuniors = 2
const FamilyMinJuniorLevel = 10
const FamilyMaxLevelGap = 20

var FamilyCosts = [...]uint32{300, 500, 700, 800, 1000, 1200, 3000}
