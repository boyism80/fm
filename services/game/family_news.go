package game

import "slices"

// FamilyNews is why internal sent the family again.
type FamilyNews struct {
	Presence   *FamilyPresence          `json:"presence"`
	Reputation []FamilyReputationChange `json:"reputation"`
}

type FamilyPresence struct {
	CharacterID uint32 `json:"character_id"`
	Online      bool   `json:"online"`
}

// FamilyReputationChange names the junior who earned the reputation, or the character who spent it.
type FamilyReputationChange struct {
	CharacterID uint32 `json:"character_id"`
	Name        string `json:"name"`
	Amount      int32  `json:"amount"`
}

func (f *Family) Announce(news FamilyNews) {
	id := f.owner.GetID()
	if presence := news.Presence; presence != nil && presence.CharacterID != id {
		member := f.tree.Member(presence.CharacterID)
		if member != nil && slices.Contains(f.tree.Pedigree(id), member) {
			f.owner.listener.OnFamilyMemberOnline(f.owner, member.Name(), presence.Online)
		}
	}
	for _, change := range news.Reputation {
		if change.CharacterID == id {
			f.owner.listener.OnFamilyReputation(f.owner, change.Name, change.Amount)
		}
	}
}
