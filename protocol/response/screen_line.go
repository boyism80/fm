package response

import "github.com/boyism80/fm/maple/constant"

// ScreenLine is a packet the client may write as a line above its status bar. A client whose status bar is closed ends
// when it writes one.
type ScreenLine interface {
	WritesScreenLine() bool
}

func (p *FamilyReputation) WritesScreenLine() bool {
	return p.Amount >= 0
}

func (m *GainExp) WritesScreenLine() bool {
	return true
}

func (p *ItemGainFailed) WritesScreenLine() bool {
	return true
}

func (p *ShowItemGain) WritesScreenLine() bool {
	return p.Mode == constant.ShowItemGainTypeStatus
}

func (p *ShowMesoGain) WritesScreenLine() bool {
	return p.Mode == constant.ShowMesoGainTypeStatus
}

func (p *ShowQuestText) WritesScreenLine() bool {
	return true
}

func (p *ShowSelfQuestText) WritesScreenLine() bool {
	return true
}
