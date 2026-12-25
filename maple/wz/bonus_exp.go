package wz

import (
	"cmp"
	"slices"
	"time"
)

type BonusExpStep struct {
	WornFor time.Duration
	Percent int
}

type BonusExp []BonusExpStep

// The last step ends an hour after it starts in the data, but nothing says what follows it, so it is kept until the equipment is taken off.
func (n *node) bonusExp() BonusExp {
	if n == nil {
		return nil
	}
	steps := make(BonusExp, 0, len(n.Children))
	for i := range n.Children {
		step := &n.Children[i]
		steps = append(steps, BonusExpStep{
			WornFor: time.Duration(step.Int("termStart", 0)) * time.Hour,
			Percent: step.Int("incExpR", 0),
		})
	}
	slices.SortFunc(steps, func(a, b BonusExpStep) int { return cmp.Compare(a.WornFor, b.WornFor) })
	return steps
}

func (b BonusExp) At(worn time.Duration) (BonusExpStep, bool) {
	for _, step := range slices.Backward(b) {
		if step.WornFor <= worn {
			return step, true
		}
	}
	return BonusExpStep{}, false
}

func (b BonusExp) After(worn time.Duration) (BonusExpStep, bool) {
	for _, step := range b {
		if step.WornFor > worn {
			return step, true
		}
	}
	return BonusExpStep{}, false
}
