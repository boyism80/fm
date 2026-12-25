package wz

import (
	"encoding/xml"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boyism80/fm/maple/constant"
	"github.com/boyism80/fm/types"
)

var mutex sync.Mutex = sync.Mutex{}
var visit map[string]bool = map[string]bool{}

func loadCashItems(path string) (*[]*CashItem, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	cashItems := []*CashItem{}
	for _, v := range root.Children {
		model := CashItem{
			ItemCore: &ItemCore{},
		}

		id, err := strconv.Atoi(v.Name)
		if err != nil {
			return nil, err
		}
		model.ID = uint32(id)
		model.classify()
		info := v.find("info")
		model.setTradeFlags(info)
		if info != nil {
			for _, intField := range info.Ints {
				switch intField.Name {
				case "slotMax":
					model.SlotMax = uint16(intField.Value)
				case "life":
					model.Life = intField.Value
				case "stateChangeItem":
					model.StateChangeItem = uint32(intField.Value)
				case "add":
					model.PetSkillAdd = intField.Value == 1
				case "pickupItem":
					model.PetSkill |= constant.PetSkillPickupItem
				case "longRange":
					model.PetSkill |= constant.PetSkillLongRange
				case "dropSweep":
					model.PetSkill |= constant.PetSkillDropSweep
				case "ignorePickup":
					model.PetSkill |= constant.PetSkillIgnorePickup
				case "pickupAll":
					model.PetSkill |= constant.PetSkillPickupAll
				case "consumeHP":
					model.PetSkill |= constant.PetSkillConsumeHP
				case "consumeMP":
					model.PetSkill |= constant.PetSkillConsumeMP
				case "soldInform":
					model.SoldInform = intField.Value == 1
				case "meso":
					model.Meso = intField.Value
				case "cash":
				}
			}

			for _, iv := range info.Children {
				switch iv.Name {
				case "icon":
				case "iconRaw":
				case "recoveryRate":
				case "npc":
				case "rate":
				case "time":
				case "path":
				case "meso":
				case "life":
				case "sample":
				case "addTime":
				case "maxDays":
				case "pickupItem":
				case "add":
				case "consumeHP":
				case "longRange":
				case "dropSweep":
				case "pickupAll":
				case "ignorePickup":
				case "consumeMP":
				case "type":
				case "floatType":
				case "stateChangeItem":
				case "direction":
				case "speed":
				case "isBgmOrEffect":
				case "bgmPath":
				case "repeat":
				case "soldInform":
				case "noFlip":
					break

				default:
					mutex.Lock()
					if _, ok := visit[iv.Name]; ok {
						mutex.Unlock()
						continue
					}
					visit[iv.Name] = true
					mutex.Unlock()
					log.Printf("%s is not declared in %s:info\n", iv.Name, filepath.Base(path))
				}
			}
		}
		if model.ID/10000 == constant.ItemCategoryPetCashFood {
			model.PetFood = v.find("spec").petFood()
		}

		cashItems = append(cashItems, &model)
	}

	return &cashItems, nil
}

func loadConsumes(path string) (*[]*Consume, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	consumes := []*Consume{}
	for _, v := range root.Children {
		model := Consume{
			CatchProb: 100,
			ItemCore:  &ItemCore{},
			MoveTo:    -1,
		}

		id, err := strconv.Atoi(v.Name)
		if err != nil {
			return nil, err
		}
		model.ID = uint32(id)
		model.classify()
		model.setConsumeType()
		nodeInfo := v.find("info")
		model.setTradeFlags(nodeInfo)
		if nodeInfo != nil {
			book := SkillBook{}
			for _, intField := range nodeInfo.Ints {
				switch intField.Name {
				case "price":
					model.Price = intField.Value
				case "slotMax":
					model.SlotMax = uint16(intField.Value)
				case "tradeBlock":
				case "notSale":
				case "only":
				case "timeLimited":
				case "quest":
					if intField.Value == 1 {
						model.Traits |= constant.ItemTraitQuest
					}
				case "incPAD":
					model.ScrollIncPAD = int16(intField.Value)
				case "reqLevel":
					model.RequiredLevel = uint8(intField.Value)
				case "tradeAvailable":
				case "incPDD":
					model.ScrollIncPDD = int16(intField.Value)
				case "incMDD":
					model.ScrollIncMDD = int16(intField.Value)
				case "incACC":
					model.ScrollIncACC = int16(intField.Value)
				case "incMHP":
					model.ScrollIncMaxHP = int16(intField.Value)
				case "incINT":
					model.ScrollIncInt = int16(intField.Value)
				case "incMAD":
					model.ScrollIncMAD = int16(intField.Value)
				case "incDEX":
					model.ScrollIncDex = int16(intField.Value)
				case "incLUK":
					model.ScrollIncLuk = int16(intField.Value)
				case "incSTR":
					model.ScrollIncStr = int16(intField.Value)
				case "incSpeed":
					model.ScrollIncSpeed = int16(intField.Value)
				case "incMMP":
					model.ScrollIncMaxMP = int16(intField.Value)
				case "incEVA":
					model.ScrollIncAvoid = int16(intField.Value)
				case "incJump":
					model.ScrollIncJump = int16(intField.Value)
				case "incCraft":
					model.ScrollIncHands = int16(intField.Value)
				case "tradBlock":
				case "bigSize":
				case "scanTradeBlock":
				case "mcType":
				case "cursed":
					model.ScrollCursed = int32(intField.Value)
				case "preventslip":
					model.ScrollFlag |= constant.ItemFlagSpikes
				case "warmsupport":
					model.ScrollFlag |= constant.ItemFlagCold
				case "reqRUC":
					model.ScrollReqRUC = int32(intField.Value)
				case "recover":
					model.ScrollRecover = int32(intField.Value)
				case "randstat":
					model.ScrollRandStat = int32(intField.Value)
				case "useDelay":
					model.CatchDelay = time.Duration(intField.Value) * time.Millisecond
				case "delayMsg":
				case "reqSkillLevel":
					book.RequiredLevel = intField.Value
				case "success":
					model.ScrollSuccess = int32(intField.Value)
					book.Success = intField.Value
				case "masterLevel":
					book.MasterLevel = intField.Value
				case "mob":
					model.MobID = uint32(intField.Value)
				case "monsterBook":
					model.MonsterBook = intField.Value != 0
				case "create":
					model.CreateID = uint32(intField.Value)
				case "mobHP":
					model.CatchHP = int(intField.Value)
				case "bridleMsgType":
				case "bridleProp":
					model.CatchProb = int(intField.Value)
				case "bridlePropChg":
				case "noCancelMouse":
				}
			}
			model.UnitPrice = nodeInfo.Float("unitPrice", float64(model.Price))
			if skillNode := nodeInfo.find("skill"); skillNode != nil {
				for _, field := range skillNode.Ints {
					book.Skills = append(book.Skills, uint32(field.Value))
				}
				sort.Slice(book.Skills, func(i, j int) bool { return book.Skills[i] < book.Skills[j] })
			}
			if len(book.Skills) > 0 && book.MasterLevel > 0 {
				model.SkillBook = &book
			}

			for _, iv := range nodeInfo.Children {
				switch iv.Name {
				case "icon":
				case "iconRaw":
				case "pquest":
				case "skill":
				case "mob":
				case "create":
				case "left":
				case "right":
				case "top":
				case "bottom":
				case "type":
				case "effect":
				case "monsterBook":
					break

				default:
					mutex.Lock()
					if _, ok := visit[iv.Name]; ok {
						mutex.Unlock()
						continue
					}
					visit[iv.Name] = true
					mutex.Unlock()
					log.Printf("%s is not declared in %s:info\n", iv.Name, filepath.Base(path))
				}
			}
		}

		if mobNode := v.find("mob"); mobNode != nil {
			for _, child := range mobNode.Children {
				mobID, ok := child.IntOK("id")
				if !ok || mobID <= 0 {
					continue
				}
				model.SummonBag = append(model.SummonBag, SummonBagEntry{
					MobID:       uint32(mobID),
					Probability: child.Int("prob", 0),
				})
			}
			sort.Slice(model.SummonBag, func(i, j int) bool { return model.SummonBag[i].MobID < model.SummonBag[j].MobID })
		}

		if rewardNode := v.find("reward"); rewardNode != nil {
			for _, child := range rewardNode.Children {
				reward := RewardEntry{
					ItemID: uint32(child.Int("item", 0)),
					Count:  uint16(child.Int("count", 1)),
					Prob:   child.Int("prob", 0),
					Period: time.Duration(child.Int("period", 0)) * time.Minute,
					Effect: child.Text("Effect", ""),
				}
				if reward.ItemID == 0 || reward.Prob <= 0 {
					continue
				}
				model.Rewards = append(model.Rewards, reward)
				model.RewardProb += reward.Prob
			}
		}

		if reqNode := v.find("req"); reqNode != nil {
			for _, intField := range reqNode.Ints {
				model.ScrollReqs = append(model.ScrollReqs, uint32(intField.Value))
			}
		}

		if specEx := v.find("specEx"); specEx != nil {
			if specEx.Int("consumeOnPickup", 0) != 0 {
				model.Traits |= constant.ItemTraitConsumeOnPickup
			}
			if first := specEx.find("0"); first != nil {
				for _, intField := range first.Ints {
					switch intField.Name {
					case "mobSkill":
						model.MobSkillID = uint32(intField.Value)
					case "level":
						model.MobSkillLevel = uint8(intField.Value)
					case "target":
						model.MobSkillOnOthers = intField.Value != 0
					}
				}
			}
		}

		specNode := v.find("spec")
		if specNode != nil {
			for _, intField := range specNode.Ints {
				switch intField.Name {
				case "hp":
					model.ActiveEffect.HP = intField.Value
				case "mp":
					model.ActiveEffect.MP = intField.Value
				case "hpR":
					model.ActiveEffect.HPRate = intField.Value
				case "mpR":
					model.ActiveEffect.MPRate = intField.Value
				case "time":
					model.BuffDuration = time.Duration(intField.Value) * time.Millisecond
				case "consumeOnPickup":
					if intField.Value != 0 {
						model.Traits |= constant.ItemTraitConsumeOnPickup
					}
				case "cp":
					model.CP = intField.Value
				case "nuffSkill":
					model.NuffSkillID = uint32(intField.Value)
				case "party":
					model.Party = intField.Value != 0
				case "moveTo":
					model.MoveTo = int32(intField.Value)
				case "expinc":
					model.ExpInc = int32(intField.Value)
				case "incFatigue":
					model.MountFatigue = intField.Value
				default:
					if debuffFlag, ok := consumeSpecKeyToCureDebuffFlag(intField.Name); ok && intField.Value > 0 {
						model.CureDebuffs = append(model.CureDebuffs, debuffFlag)
					} else if buffFlag, ok := consumeSpecKeyToBuffFlag(intField.Name); ok {
						if model.BuffValues == nil {
							model.BuffValues = make(map[constant.BuffFlag]int32)
						}
						model.BuffValues[buffFlag] = int32(intField.Value)
					}
				}
			}
			if model.ID/10000 == constant.ItemCategoryPetFood {
				model.PetFood = specNode.petFood()
			}
			if conNode := specNode.find("con"); conNode != nil {
				for _, child := range conNode.Children {
					r := MapRange{End: 999999999}
					for _, intField := range child.Ints {
						switch intField.Name {
						case "sMap":
							r.Start = uint32(intField.Value)
						case "eMap":
							r.End = uint32(intField.Value)
						}
					}
					model.AvailableMaps = append(model.AvailableMaps, r)
				}
			}
			if mobNode := specNode.find("mob"); mobNode != nil {
				for _, intField := range mobNode.Ints {
					model.BarrierMobs = append(model.BarrierMobs, uint32(intField.Value))
				}
			}
			if nuffNode := specNode.find("nuffSkill"); nuffNode != nil {
				for _, child := range nuffNode.Children {
					for _, intField := range child.Ints {
						switch intField.Name {
						case "id":
							model.NuffSkillID = uint32(intField.Value)
						case "level":
							model.NuffSkillLevel = uint8(intField.Value)
						}
					}
					for _, field := range child.Children {
						switch field.Name {
						case "id":
							if val, err := strconv.Atoi(field.Value); err == nil {
								model.NuffSkillID = uint32(val)
							}
						case "level":
							if val, err := strconv.Atoi(field.Value); err == nil {
								model.NuffSkillLevel = uint8(val)
							}
						}
					}
					break
				}
			}
		}

		node := v.find("model")
		if node != nil {

			for _, sv := range node.Children {
				switch sv.Name {
				case "0":
				case "1":
				case "2":
				case "3":
				case "4":
				case "5":
				case "6":
				case "7":
				case "8":
				case "9":
					break

				case "acc":
				case "accRate":
				case "barrier":
				case "con":
				case "consumeOnPickup":
				case "cp":
				case "curse":
				case "darkness":
				case "defenseAtt":
				case "defenseState":
				case "dojangshield":
				case "eva":
				case "evaRate":
				case "expinc":
				case "ghost":
				case "hp":
				case "hpR":
				case "ignoreContinent":
				case "inc":
				case "incFatigue":
				case "itemCode":
				case "itemRange":
				case "itemupbyitem":
				case "jump":
				case "mad":
				case "madRate":
				case "mdd":
				case "mddRate":
				case "mesoupbyitem":
				case "mhpR":
				case "mhpRRate":
				case "mmpR":
				case "mmpRRate":
				case "morph":
				case "moveTo":
				case "mp":
				case "mpR":
				case "npc":
				case "nuffSkill":
				case "onlyPickup":
				case "pad":
				case "padRate":
				case "party":
				case "pdd":
				case "pddRate":
				case "poison":
				case "prob":
				case "randomMoveInFieldSet":
				case "respectFS":
				case "respectMimmune":
				case "respectPimmune":
				case "returnMapQR":
				case "script":
				case "seal":
				case "speed":
				case "speedRate":
				case "thaw":
				case "time":
				case "weakness":
				case "mob":
					break

				default:
					mutex.Lock()
					if _, ok := visit[sv.Name]; ok {
						mutex.Unlock()
						continue
					}
					visit[sv.Name] = true
					mutex.Unlock()
					log.Printf("%s is not declared in %s:model\n", sv.Name, filepath.Base(path))
				}
			}
		}

		if model.SlotMax == 0 {
			model.SlotMax = 100
		}

		consumes = append(consumes, &model)
	}

	return &consumes, nil
}

func consumeSpecKeyToCureDebuffFlag(specKey string) (constant.DebuffFlag, bool) {
	switch specKey {
	case "poison":
		return constant.DebuffFlagPoison, true
	case "seal":
		return constant.DebuffFlagSeal, true
	case "darkness":
		return constant.DebuffFlagDarkness, true
	case "weakness":
		return constant.DebuffFlagWeaken, true
	case "curse":
		return constant.DebuffFlagCurse, true
	default:
		return constant.DebuffFlag{}, false
	}
}

func consumeSpecKeyToBuffFlag(specKey string) (constant.BuffFlag, bool) {
	switch specKey {
	case "acc":
		return constant.BuffFlagAcc, true
	case "eva":
		return constant.BuffFlagAvoid, true
	case "jump":
		return constant.BuffFlagJump, true
	case "mad":
		return constant.BuffFlagMagicAtk, true
	case "mdd":
		return constant.BuffFlagMagicDef, true
	case "morph":
		return constant.BuffFlagMorph, true
	case "pad":
		return constant.BuffFlagWeaponAtk, true
	case "pdd":
		return constant.BuffFlagWeaponDef, true
	case "speed":
		return constant.BuffFlagSpeed, true
	case "itemupbyitem":
		return constant.BuffFlagDropRate, true
	case "mesoupbyitem":
		return constant.BuffFlagMesoRate, true
	case "thaw":
		return constant.BuffFlagHpLossGuard, true
	case "barrier":
		return constant.BuffFlagBarrier, true
	default:
		return constant.BuffFlag{}, false
	}
}

func loadWeapons(path string) (Item, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	model := EquipmentCore{
		ItemCore: &ItemCore{},
	}
	id, err := strconv.Atoi(strings.TrimSuffix(root.Name, ".img"))
	if err != nil {

		return nil, nil
	}
	model.ID = uint32(id)
	model.classify()
	model.setEquipmentType()
	node := root.find("info")
	if node == nil {
		return nil, fmt.Errorf("'info' does not exist in %s", path)
	}
	model.setTradeFlags(node)

	for _, intField := range slices.Concat(node.Ints, node.Shorts) {
		switch intField.Name {
		case "reqJob":
			model.Required.Class = intField.Value
		case "reqLevel":
			model.Required.Level = uint8(intField.Value)
		case "reqPOP":
			model.Required.Popularity = int16(intField.Value)
		case "reqSTR":
			model.Required.Str = uint16(intField.Value)
		case "reqDEX":
			model.Required.Dex = uint16(intField.Value)
		case "reqINT":
			model.Required.Int = uint16(intField.Value)
		case "reqLUK":
			model.Required.Luk = uint16(intField.Value)
		case "incSTR":
			model.Ability.Str = uint16(intField.Value)
		case "incDEX":
			model.Ability.Dex = uint16(intField.Value)
		case "incINT":
			model.Ability.Int = uint16(intField.Value)
		case "incLUK":
			model.Ability.Luk = uint16(intField.Value)
		case "incPAD":
			model.Ability.PAD = uint16(intField.Value)
		case "incMAD":
			model.Ability.MAD = uint16(intField.Value)
		case "incPDD":
			model.Ability.PDD = uint16(intField.Value)
		case "incMDD":
			model.Ability.MDD = uint16(intField.Value)
		case "incPVPDamage":
			model.Ability.PVPDamage = intField.Value
		case "incSpeed":
			model.Ability.Speed = uint16(intField.Value)
		case "incJump":
			model.Ability.Jump = uint16(intField.Value)
		case "incACC":
			model.Ability.ACC = uint16(intField.Value)
		case "incEVA":
			model.Ability.EVA = intField.Value
		case "incMHP":
			model.Ability.MaxHP = uint16(intField.Value)
		case "incMMP":
			model.Ability.MaxMP = uint16(intField.Value)
		case "tuc":
			model.EnhanceChance = uint8(intField.Value)
		case "price":
			model.Price = intField.Value
		case "attackSpeed":
			model.AttackSpeed = intField.Value
		case "attack":
			model.Attack = intField.Value
		case "cash":
			if intField.Value == 1 {
				model.Traits |= constant.ItemTraitCash
			}
		case "slotMax":
			model.SlotMax = uint16(intField.Value)
		case "quest":
			if intField.Value == 1 {
				model.Traits |= constant.ItemTraitQuest
			}
		case "equipTradeBlock":
			if intField.Value == 1 {
				model.Traits |= constant.ItemTraitEquipTradeBlock
			}
		case "tradeAvailable":
			model.TradeAvailable = intField.Value
		case "hide":
			model.Hide = intField.Value == 1
		case "royalSpecial":
			model.RoyalSpecial = intField.Value == 1
		case "masterSpecial":
			model.MasterSpecial = intField.Value == 1
		case "walk":
		case "stand":
		case "charmEXP":
		case "bossReward":
		case "exItem":
		case "imdR":
		case "bdR":
		case "willEXP":
		case "charismaEXP":
		case "kaiserOffsetX":
		case "kaiserOffsetY":
		case "knockback":
			model.Knockback = intField.Value
		case "noMoveToLocker":
		case "weekly":
		case "cashTradeBlock":
		case "abilityTimeLimited":
		case "cashForceCharmExp":
		case "effect":
		case "invisibleFace":
		case "equippedEmotion":
		case "equippedSound":
		case "baseLevel":
		case "medalTag":
		case "tradBlock":
		case "MaxHP":
		case "incCraft":
		case "specialID":
		case "speed":
		case "epicItem":
		case "notExtend":
		case "origin":
		case "incMMD":
		case "accountShareTag":
		case "pachinko":
		case "incHP":
		case "onlyCash":
		case "incMHPr":
		case "incMMPr":
		case "keywordEffect":
		case "extendFrame":
		case "vehicleDefaultFrame":
		case "isAbleToTradeOnce":
		case "noExtend":
		case "incLUk":
		case "recovery":
		case "groupEffectID":
		case "sample":
		case "nameTag":
		case "chatBalloon":
		case "pickupMeso":
		case "pickupItem":
		case "pickupOthers":
		case "sweepForDrop":
		case "longRange":
		case "consumeMP":
		case "onlyEquip":
		case "scope":
		case "bestFriendPartyBonusExp":
		case "bloodAllianceExpRate":
		case "bloodAlliancePartyExpRate":
		case "fs":
		case "tamingMob":
			model.TamingMob = uint32(intField.Value)
		case "vehicleNaviFlyingLevel":
		case "vehicleDoubleJumpLevel":
		case "vehicleGlideLevel":
		case "vehicleNewFlyingLevel":
		case "vehicleSkillIsTown":
		case "passengerNum":
		case "removeBody":
		case "ActionEffect":
		case "incSwim":
		case "incFatigue":
		case "hpRecovery":
		case "mpRecovery":
		case "partsQuestID":
		case "partsCount":
		}
	}

	for _, v := range node.Children {
		switch v.Name {
		case "icon":
		case "iconRaw":
		case "islot":
		case "vslot":
		case "afterImage":
		case "sfx":
		case "tradeBlock":
		case "TradeBlock":
		case "only":
		case "timeLimited":
		case "notSale":
		case "expireOnLogout":
		case "level":
		case "setItemID":
			break
		case "bonusExp":
			model.BonusExp = v.bonusExp()

		default:
			mutex.Lock()
			if _, ok := visit[v.Name]; ok {
				mutex.Unlock()
				continue
			}
			visit[v.Name] = true
			mutex.Unlock()
			log.Printf("%s is not declared in %s\n", v.Name, filepath.Base(path))
		}
	}

	if model.SlotMax == 0 {
		model.SlotMax = 1
	}

	if model.EquipmentType == constant.EquipmentTypePetEquip {
		for _, v := range root.Children {
			if petID, err := strconv.ParseUint(v.Name, 10, 32); err == nil {
				model.Pets = append(model.Pets, uint32(petID))
			}
		}
		for _, v := range root.Uols {
			if petID, err := strconv.ParseUint(v.Name, 10, 32); err == nil {
				model.Pets = append(model.Pets, uint32(petID))
			}
		}
	}

	eq := &model
	if model.EquipmentType == constant.EquipmentTypeWeapon {
		weapon := &Weapon{EquipmentCore: eq, AfterImage: node.Text("afterImage", "")}
		weapon.setWeaponType()
		return weapon, nil
	}
	return &Armor{EquipmentCore: eq}, nil
}

func loadMiscItems(path string) (*[]*MiscItem, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	miscItems := []*MiscItem{}
	for _, v := range root.Children {
		model := MiscItem{
			ItemCore: &ItemCore{},
		}

		id, err := strconv.Atoi(v.Name)
		if err != nil {
			return nil, err
		}
		model.ID = uint32(id)
		model.classify()
		info := v.find("info")
		model.setTradeFlags(info)
		if info != nil {
			grade := 0
			for _, intField := range info.Ints {
				switch intField.Name {
				case "price":
					model.Price = intField.Value
				case "slotMax":
					model.SlotMax = uint16(intField.Value)
				case "tradeBlock":
				case "only":
				case "timeLimited":
				case "cash":
				case "notSale":
				case "incPAD", "incMAD", "incACC", "incEVA", "incSpeed", "incJump", "incMaxHP", "incMaxMP", "incSTR", "incINT", "incLUK", "incDEX":
					if model.MakerBonus == nil {
						model.MakerBonus = make(map[string]int16)
					}
					model.MakerBonus[makerBonusStats[intField.Name]] = int16(intField.Value)
					model.Traits |= constant.ItemTraitMakerGem
				case "randOption", "randStat":
					if model.MakerBonus == nil {
						model.MakerBonus = make(map[string]int16)
					}
					model.MakerBonus[intField.Name] = int16(intField.Value)
					model.Traits |= constant.ItemTraitMakerGem
				case "incReqLevel":
					model.Traits |= constant.ItemTraitMakerGem
				case "quest":
					if intField.Value == 1 {
						model.Traits |= constant.ItemTraitQuest
					}
				case "exp":
					model.Exp = intField.Value
				case "grade":
					grade = intField.Value
				case "questId":
					model.QuestID = uint32(intField.Value)
				case "lv":
					model.MakerLevel = intField.Value
				case "lvMin":
				case "lvMax":
				case "pquest":
					if intField.Value == 1 {
						model.Traits |= constant.ItemTraitPartyQuest
					}
				case "bigSize":
				case "pickUpBlock":
					if intField.Value == 1 {
						model.Traits |= constant.ItemTraitPickUpBlock
					}
				case "showMessage":
				case "mcType":
				case "autoPrice":
				case "noDrop":
				case "notExtend":
				case "expireOnLogout":
				}
			}

			for _, iv := range info.Children {
				switch iv.Name {
				case "icon":
				case "iconRaw":
				case "iconShop":
				case "iconReward":
				case "name":
				case "uiData":
				case "message":
				case "consumeItem":
					for _, feed := range iv.Ints {
						model.ConsumeItems = append(model.ConsumeItems, uint32(feed.Value))
					}

				default:
					mutex.Lock()
					if _, ok := visit[iv.Name]; ok {
						mutex.Unlock()
						continue
					}
					visit[iv.Name] = true
					mutex.Unlock()
					log.Printf("%s is not declared in %s:info\n", iv.Name, filepath.Base(path))
				}
			}
			model.MaxExp = model.Exp * grade
		}

		if model.SlotMax == 0 {
			model.SlotMax = 100
		}

		miscItems = append(miscItems, &model)
	}

	return &miscItems, nil
}

func loadInstallations(path string) (*[]*Installation, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	installations := []*Installation{}
	for _, v := range root.Children {
		model := Installation{
			ItemCore: &ItemCore{},
		}

		id, err := strconv.Atoi(v.Name)
		if err != nil {
			return nil, err
		}
		model.ID = uint32(id)
		model.classify()
		info := v.find("info")
		model.setTradeFlags(info)
		if info != nil {
			for _, intField := range info.Ints {
				switch intField.Name {
				case "slotMax":
					model.SlotMax = uint16(intField.Value)
				case "price":
				case "tradeBlock":
				case "notSale":
				case "only":
				case "lv":
				case "timeLimited":
				case "expireOnLogout":
				case "recoveryHP":
				case "reqLevel":
				case "recoveryMP":
				case "tamingMob":
				case "reqGuildLevel":
				case "guild":
				case "bodyRelMove":
				case "accountSharable":
				case "accountShareTag":
				case "sitAction":
				case "sitEmotion":
				case "distanceX":
				case "distanceY":
				case "maxDiff":
				case "direction":
				}
			}

			for _, iv := range info.Children {
				switch iv.Name {
				case "icon":
				case "iconRaw":
				case "iconReward":
					break

				default:
					mutex.Lock()
					if _, ok := visit[iv.Name]; ok {
						mutex.Unlock()
						continue
					}
					visit[iv.Name] = true
					mutex.Unlock()
					log.Printf("%s is not declared in %s:info\n", iv.Name, filepath.Base(path))
				}
			}
		}

		if model.SlotMax == 0 {
			model.SlotMax = 100
		}

		installations = append(installations, &model)
	}

	return &installations, nil
}

func loadMaps(path string, mapId uint32, obstacles mobObstacles) (*Map, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	model := Map{
		ID:                mapId,
		Portals:           map[uint8]Portal{},
		NpcSpawns:         map[uint32]NpcSpawn{},
		PlayerNpcSeats:    map[uint32]NpcSpawn{},
		MobSpawns:         map[uint32]MobSpawn{},
		ReactorSpawns:     map[uint32]ReactorSpawn{},
		Continent:         mapId / 100000000,
		FreeMarket:        mapId >= freeMarketFirstMapID && mapId <= freeMarketLastMapID,
		MessageBoxBlocked: mapId/10000000 == messageBoxBlockedRegion,
		MoveBlocked:       moveBlockedMapIDs[mapId],
		KeepsExpOnDeath:   mapId/1000000 == eventMapRegion || mapId/10000000 == carnivalMapRegion,
		WheelBlocked:      mapId/1000000 == eventMapRegion || mapId/100000000 == instanceMapRegion || mapId/1000 == orbisShipMapRegion,
	}
	for _, r := range moveBlockedMapRanges {
		if mapId >= r[0] && mapId <= r[1] {
			model.MoveBlocked = true
		}
	}

	info := root.find("info")
	model.Name = info.Text("mapName", "")
	model.Version = info.Int("version", 0)
	model.Cloud = info.Int("cloud", 0)
	model.ReturnMapId = info.Int("returnMap", 0)
	if forced := info.Int("forcedReturn", 0); forced > 0 && forced != forcedReturnNone {
		model.ForcedReturn = uint32(forced)
	}
	model.TimeLimit = time.Duration(info.Int("timeLimit", 0)) * time.Second
	model.LevelLimit = uint8(info.Int("lvLimit", 0))
	model.DecHP = info.Int("decHP", 0)
	model.DecInterval = time.Duration(info.Int("decInterval", 10000)) * time.Millisecond
	model.ProtectItem = uint32(info.Int("protectItem", 0))
	model.OnFirstUserEnter = info.Text("onFirstUserEnter", "")
	model.OnUserEnter = info.Text("onUserEnter", "")
	model.FieldLimit = constant.FieldLimit(info.Int("fieldLimit", 0))
	model.FieldType = FieldType(info.Int("fieldType", 0))
	model.VRTop = info.Int("VRTop", 0)
	model.VRLeft = info.Int("VRLeft", 0)
	model.VRBottom = info.Int("VRBottom", 0)
	model.VRRight = info.Int("VRRight", 0)
	model.HideMinimap = info.Int("hideMinimap", 0) != 0
	model.PartyBonusRate = info.Int("partyBonusR", 0) / 2
	if partyPlayMaps[model.ID] {
		model.PartyBonusRate = partyPlayRate
	}
	model.IsTown = info.Int("town", 0) == 1
	model.Everlast = info.Int("everlast", 0) > 0
	model.HasClock = info.Int("clock", 0) > 0
	model.MobRate = float32(info.Float("mobRate", 0))
	model.RecoveryRate = float32(info.Float("recovery", 1))
	model.ConsumeCooldown = time.Duration(info.Int("consumeItemCoolTime", 0)) * time.Second
	model.MiniMapOnOff = info.Int("miniMapOnOff", 0) != 0
	model.PersonalShop = info.Int("personalShop", 0) != 0
	model.EntrustedShop = info.Int("entrustedShop", 0) != 0
	model.BGM = info.Text("bgm", "")
	model.MapMark = info.Text("mapMark", "")
	model.MapDesc = info.Text("mapDesc", "")
	model.Swim = info.Int("swim", 0) != 0
	if model.FS = info.Float("fs", 0); model.FS == 0 {
		model.FS = 1
	}

	if root.find("clock") != nil {
		model.HasClock = true
	}
	if ship := root.find("shipObj"); ship != nil {
		model.ShipKind = ship.Int("shipKind", 0)
	}

	portals := root.find("portal")
	if portals != nil {
		nextDoorPortalID := 0x80
		for _, v := range portals.Children {
			var portal Portal

			for _, strField := range v.Strings {
				switch strField.Name {
				case "pn":
					portal.Name = strField.Value
				case "tn":
					portal.Target = strField.Value
				case "script":
					portal.ScriptName = strField.Value
				}
			}

			for _, intField := range v.Ints {
				switch intField.Name {
				case "pt":
					portal.Type = uint8(intField.Value)
				case "tm":
					portal.TargetMapId = int32(intField.Value)
				case "x":
					portal.Position.X = int16(intField.Value)
				case "y":
					portal.Position.Y = int16(intField.Value)
				}
			}

			for _, field := range v.Children {
				switch field.Name {
				case "pn":
					portal.Name = field.Value
				case "pt":
					if val, err := strconv.Atoi(field.Value); err == nil {
						portal.Type = uint8(val)
					}
				case "tm":
					if val, err := strconv.Atoi(field.Value); err == nil {
						portal.TargetMapId = int32(val)
					}
				case "tn":
					portal.Target = field.Value
				case "x":
					if val, err := strconv.Atoi(field.Value); err == nil {
						portal.Position.X = int16(val)
					}
				case "y":
					if val, err := strconv.Atoi(field.Value); err == nil {
						portal.Position.Y = int16(val)
					}
				case "script":
					portal.ScriptName = field.Value
				}
			}

			var portalID uint8
			if portal.Type == 6 {
				if nextDoorPortalID > 0xff {
					log.Printf("door portal id overflow (>=256) in map %d (file: %s)", mapId, filepath.Base(path))
					continue
				}
				portalID = uint8(nextDoorPortalID)
				nextDoorPortalID++
			} else {
				id, err := strconv.Atoi(v.Name)
				if err != nil {
					log.Printf("Skipping portal with non-numeric name '%s' in map %d (file: %s)", v.Name, mapId, filepath.Base(path))
					continue
				}
				if id < 0 || id > 255 {
					log.Printf("Portal id %d out of uint8 range in map %d (file: %s)", id, mapId, filepath.Base(path))
					continue
				}
				portalID = uint8(id)
			}
			portal.ID = portalID
			model.Portals[portal.ID] = portal
		}
	}
	model.buildDoorReturnPortal()

	if areaNode := root.find("area"); areaNode != nil {
		type areaEntry struct {
			idx  int
			rect types.Rect[int16]
		}
		entries := make([]areaEntry, 0, len(areaNode.Children))
		for _, child := range areaNode.Children {
			idx, err := strconv.Atoi(child.Name)
			if err != nil || idx < 0 {
				continue
			}
			var x1, y1, x2, y2 int
			var foundX1, foundY1, foundX2, foundY2 bool
			for _, intField := range child.Ints {
				switch intField.Name {
				case "x1":
					x1, foundX1 = intField.Value, true
				case "y1":
					y1, foundY1 = intField.Value, true
				case "x2":
					x2, foundX2 = intField.Value, true
				case "y2":
					y2, foundY2 = intField.Value, true
				}
			}
			for _, field := range child.Children {
				switch field.Name {
				case "x1":
					if val, err := strconv.Atoi(field.Value); err == nil {
						x1, foundX1 = val, true
					}
				case "y1":
					if val, err := strconv.Atoi(field.Value); err == nil {
						y1, foundY1 = val, true
					}
				case "x2":
					if val, err := strconv.Atoi(field.Value); err == nil {
						x2, foundX2 = val, true
					}
				case "y2":
					if val, err := strconv.Atoi(field.Value); err == nil {
						y2, foundY2 = val, true
					}
				}
			}
			if !foundX1 || !foundY1 || !foundX2 || !foundY2 {
				continue
			}
			entries = append(entries, areaEntry{
				idx: idx,
				rect: types.Rect[int16]{
					Left:   int16(x1),
					Top:    int16(y1),
					Right:  int16(x2),
					Bottom: int16(y2),
				},
			})
		}
		if len(entries) > 0 {
			sort.Slice(entries, func(i, j int) bool {
				return entries[i].idx < entries[j].idx
			})
			model.Areas = make([]types.Rect[int16], 0, len(entries))
			for _, e := range entries {
				model.Areas = append(model.Areas, e.rect)
			}
		}
	}

	bound := types.Rect[int16]{}
	footholds := root.find("foothold")
	buffer := []Foothold{}
	if footholds != nil {
		for _, v1 := range footholds.Children {
			for _, v2 := range v1.Children {
				zmass, _ := strconv.Atoi(v2.Name)
				for _, v3 := range v2.Children {

					id, err := strconv.Atoi(v3.Name)
					if err != nil {
						log.Printf("Skipping non-numeric foothold node '%s' in map %d (file: %s)", v3.Name, mapId, filepath.Base(path))
						continue
					}

					findIntValue := func(fieldName string) (int, bool) {
						for _, intField := range v3.Ints {
							if intField.Name == fieldName {
								return intField.Value, true
							}
						}

						if childNode := v3.find(fieldName); childNode != nil {
							if val, err := strconv.Atoi(childNode.Value); err == nil {
								return val, true
							}
						}
						return 0, false
					}

					x1, found := findIntValue("x1")
					if !found {
						log.Printf("Missing 'x1' field in foothold node '%s' (ID: %d) in map %d (file: %s)", v3.Name, id, mapId, filepath.Base(path))
						continue
					}

					x2, found := findIntValue("x2")
					if !found {
						log.Printf("Missing 'x2' field in foothold node '%s' (ID: %d) in map %d (file: %s)", v3.Name, id, mapId, filepath.Base(path))
						continue
					}

					y1, found := findIntValue("y1")
					if !found {
						log.Printf("Missing 'y1' field in foothold node '%s' (ID: %d) in map %d (file: %s)", v3.Name, id, mapId, filepath.Base(path))
						continue
					}

					y2, found := findIntValue("y2")
					if !found {
						log.Printf("Missing 'y2' field in foothold node '%s' (ID: %d) in map %d (file: %s)", v3.Name, id, mapId, filepath.Base(path))
						continue
					}

					prev, found := findIntValue("prev")
					if !found {
						log.Printf("Missing 'prev' field in foothold node '%s' (ID: %d) in map %d (file: %s)", v3.Name, id, mapId, filepath.Base(path))
						continue
					}

					next, found := findIntValue("next")
					if !found {
						log.Printf("Missing 'next' field in foothold node '%s' (ID: %d) in map %d (file: %s)", v3.Name, id, mapId, filepath.Base(path))
						continue
					}

					foothold := Foothold{
						ID:    int16(id),
						X1:    int16(x1),
						Y1:    int16(y1),
						X2:    int16(x2),
						Y2:    int16(y2),
						Prev:  int16(prev),
						Next:  int16(next),
						Wall:  x1 == x2,
						ZMass: int16(zmass),
					}
					if force, ok := findIntValue("force"); ok {
						foothold.Force = float64(force) / 100
					}
					if forbid, ok := findIntValue("forbidFallDown"); ok {
						foothold.ForbidFallDown = forbid != 0
					}
					if b := foothold.Bounds(); len(buffer) == 0 {
						bound = b
					} else {
						bound = types.Rect[int16]{Left: min(bound.Left, b.Left), Top: min(bound.Top, b.Top), Right: max(bound.Right, b.Right), Bottom: max(bound.Bottom, b.Bottom)}
					}
					buffer = append(buffer, foothold)
				}
			}
		}

		model.Footholds = types.NewQuadTreeNode[int16, Foothold](bound, 0)
		for _, foothold := range buffer {
			model.Footholds.Insert(foothold)
		}
	}

	if ladderRopes := root.find("ladderRope"); ladderRopes != nil {
		for _, child := range ladderRopes.Children {
			id, err := strconv.Atoi(child.Name)
			if err != nil {
				continue
			}
			ladderRope := LadderRope{ID: int16(id)}
			for _, field := range child.Ints {
				switch field.Name {
				case "l":
					ladderRope.Ladder = field.Value != 0
				case "uf":
					ladderRope.UpperFloor = field.Value != 0
				case "x":
					ladderRope.X = int16(field.Value)
				case "y1":
					ladderRope.Y1 = int16(field.Value)
				case "y2":
					ladderRope.Y2 = int16(field.Value)
				}
			}
			model.LadderRopes = append(model.LadderRopes, ladderRope)
		}
		sort.Slice(model.LadderRopes, func(i, j int) bool {
			return model.LadderRopes[i].ID < model.LadderRopes[j].ID
		})
	}

	lives := root.find("life")
	if lives != nil {
		var spawnId int
		for _, life := range lives.Children {
			spawnId, _ = strconv.Atoi(life.Name)
			var spawn Spawn
			baseSpawn := BaseSpawn{
				FacingDirection: FACING_DIRECTION_LEFT,
				Team:            -1,
			}

			lifeType := ""
			for _, strField := range life.Strings {
				if strField.Name == "type" {
					lifeType = strField.Value
					break
				}
			}

			if lifeType == "" {
				for _, prop := range life.Children {
					if prop.Name == "type" {
						lifeType = prop.Value
						break
					}
				}
			}

			if lifeType == "n" {
				spawn = NpcSpawn{
					BaseSpawn: &baseSpawn,
				}
			} else if lifeType == "m" {
				spawn = MobSpawn{
					BaseSpawn: &baseSpawn,
				}
			} else {
				err := fmt.Errorf("invalid life type '%s' for life entry '%s' in map %d (file: %s)", lifeType, life.Name, mapId, filepath.Base(path))
				log.Printf("Error: %v", err)
				return nil, err
			}

			for _, strField := range life.Strings {
				switch strField.Name {
				case "id":
					value, err := strconv.Atoi(strField.Value)
					if err != nil {
						return nil, err
					}
					baseSpawn.ID = uint32(value)
				case "limitedname":
					baseSpawn.LimitedName = strField.Value
				}
			}

			for _, intField := range life.Ints {
				switch intField.Name {
				case "x":
					baseSpawn.Position.X = int16(intField.Value)
				case "y":
					baseSpawn.Position.Y = int16(intField.Value)
				case "mobTime":
					baseSpawn.MobTime = time.Duration(intField.Value) * time.Second
				case "f":
					if intField.Value == 0 {
						baseSpawn.FacingDirection = FACING_DIRECTION_LEFT
					} else {
						baseSpawn.FacingDirection = FACING_DIRECTION_RIGHT
					}
				case "fh":
					baseSpawn.Foothold = int16(intField.Value)
				case "cy":
					baseSpawn.CollisionY = int16(intField.Value)
				case "rx0":
					baseSpawn.RenderX0 = int16(intField.Value)
				case "rx1":
					baseSpawn.RenderX1 = int16(intField.Value)
				case "hide":
					baseSpawn.Hide = intField.Value != 0
				case "useDay":
					baseSpawn.UseDay = intField.Value != 0
				case "useNight":
					baseSpawn.UseNight = intField.Value != 0
				case "info":
					baseSpawn.Info = uint8(intField.Value)
				case "nofoothold":
					baseSpawn.NoFoothold = intField.Value != 0
				case "team":
					baseSpawn.Team = intField.Value
				}
			}

			for _, prop := range life.Children {

				alreadyProcessed := false
				for _, strField := range life.Strings {
					if strField.Name == prop.Name {
						alreadyProcessed = true
						break
					}
				}
				if !alreadyProcessed {
					for _, intField := range life.Ints {
						if intField.Name == prop.Name {
							alreadyProcessed = true
							break
						}
					}
				}
				if alreadyProcessed {
					continue
				}

				switch prop.Name {
				case "type":

					continue
				default:
					mutex.Lock()
					if _, ok := visit[prop.Name]; ok {
						mutex.Unlock()
						continue
					}
					visit[prop.Name] = true
					mutex.Unlock()
					log.Printf("%s is not declared in %s:info\n", prop.Name, filepath.Base(path))
				}
			}

			switch v := spawn.(type) {
			case NpcSpawn:
				model.NpcSpawns[uint32(spawnId)] = v

			case MobSpawn:
				model.MobSpawns[uint32(spawnId)] = v

			default:
				err := fmt.Errorf("uninitialized spawn type for life entry '%s' in map %d (file: %s)", life.Name, mapId, filepath.Base(path))
				log.Printf("Error: %v", err)
				return nil, err
			}
			spawn = nil
		}
	}
	model.addFieldBoss()
	model.setMobRespawn()

	model.ObstacleDamages = obstacles.damagesIn(&root)

	reactors := root.find("reactor")
	if reactors != nil {
		for _, reactorNode := range reactors.Children {
			spawnId, err := strconv.Atoi(reactorNode.Name)
			if err != nil {
				log.Printf("Skipping non-numeric reactor node '%s' in map %d (file: %s)", reactorNode.Name, mapId, filepath.Base(path))
				continue
			}

			spawn := ReactorSpawn{}
			for _, strField := range reactorNode.Strings {
				switch strField.Name {
				case "id":
					value, parseErr := strconv.Atoi(strField.Value)
					if parseErr != nil {
						return nil, parseErr
					}
					spawn.ReactorID = uint32(value)
				case "name":
					spawn.Name = strField.Value
				}
			}
			for _, intField := range reactorNode.Ints {
				switch intField.Name {
				case "x":
					spawn.Position.X = int16(intField.Value)
				case "y":
					spawn.Position.Y = int16(intField.Value)
				case "f":
					if intField.Value == 0 {
						spawn.FacingDirection = FACING_DIRECTION_RIGHT
					} else {
						spawn.FacingDirection = FACING_DIRECTION_LEFT
					}
				case "reactorTime":
					if intField.Value > 0 {
						spawn.RespawnDelay = time.Duration(intField.Value) * time.Second
					}
				}
			}
			for _, field := range reactorNode.Children {
				switch field.Name {
				case "id":
					if spawn.ReactorID == 0 {
						value, parseErr := strconv.Atoi(field.Value)
						if parseErr != nil {
							return nil, parseErr
						}
						spawn.ReactorID = uint32(value)
					}
				case "name":
					if spawn.Name == "" {
						spawn.Name = field.Value
					}
				case "x":
					if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
						spawn.Position.X = int16(val)
					}
				case "y":
					if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
						spawn.Position.Y = int16(val)
					}
				case "f":
					if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
						if val == 0 {
							spawn.FacingDirection = FACING_DIRECTION_RIGHT
						} else {
							spawn.FacingDirection = FACING_DIRECTION_LEFT
						}
					}
				case "reactorTime":
					if val, parseErr := strconv.Atoi(field.Value); parseErr == nil && val > 0 {
						spawn.RespawnDelay = time.Duration(val) * time.Second
					}
				}
			}

			if spawn.ReactorID == 0 {
				log.Printf("Skipping reactor spawn %d with missing id in map %d (file: %s)", spawnId, mapId, filepath.Base(path))
				continue
			}
			model.ReactorSpawns[uint32(spawnId)] = spawn
		}
	}

	if mcNode := root.find("monsterCarnival"); mcNode != nil {
		model.Carnival = parseCarnivalField(mcNode)
	}

	if healerNode := root.find("healer"); healerNode != nil {
		model.Healer = &Healer{
			YMin:    int16(healerNode.Int("yMin", 0)),
			YMax:    int16(healerNode.Int("yMax", 0)),
			Fall:    int16(healerNode.Int("fall", 0)),
			Rise:    int16(healerNode.Int("rise", 0)),
			HealMin: healerNode.Int("healMin", 0),
			HealMax: healerNode.Int("healMax", 0),
		}
	}

	return &model, nil
}

func parseCarnivalField(root *node) *CarnivalField {
	if root == nil {
		return nil
	}
	mc := &CarnivalField{}
	if posNode := root.find("mobGenPos"); posNode != nil {
		mc.MobGenPos = parseCarnivalPositions(posNode)
	}
	if posNode := root.find("guardianGenPos"); posNode != nil {
		mc.GuardianGenPos = parseCarnivalPositions(posNode)
	}
	if mobNode := root.find("mob"); mobNode != nil {
		for _, child := range mobNode.Children {
			entry := CarnivalMobEntry{}
			for _, intField := range child.Ints {
				switch intField.Name {
				case "id":
					entry.ID = uint32(intField.Value)
				case "spendCP":
					entry.SpendCP = intField.Value
				}
			}
			for _, field := range child.Children {
				switch field.Name {
				case "id":
					if val, err := strconv.Atoi(field.Value); err == nil {
						entry.ID = uint32(val)
					}
				case "spendCP":
					if val, err := strconv.Atoi(field.Value); err == nil {
						entry.SpendCP = val
					}
				}
			}
			if entry.ID > 0 {
				mc.Mobs = append(mc.Mobs, entry)
			}
		}
	}
	if skillNode := root.find("skill"); skillNode != nil {
		mc.Skills = make([]uint32, len(skillNode.Ints))
		for _, intField := range skillNode.Ints {
			idx, err := strconv.Atoi(intField.Name)
			if err != nil || idx < 0 || idx >= len(mc.Skills) {
				continue
			}
			mc.Skills[idx] = uint32(intField.Value)
		}
	}
	for _, intField := range root.Ints {
		switch intField.Name {
		case "reactorRed":
			mc.ReactorRed = uint32(intField.Value)
		case "reactorBlue":
			mc.ReactorBlue = uint32(intField.Value)
		case "deathCP":
			mc.DeathCP = intField.Value
		}
	}
	return mc
}

func parseCarnivalPositions(root *node) []CarnivalGenPos {
	if root == nil {
		return nil
	}
	type posEntry struct {
		idx int
		gen CarnivalGenPos
	}
	entries := make([]posEntry, 0, len(root.Children))
	for _, child := range root.Children {
		idx, err := strconv.Atoi(child.Name)
		if err != nil {
			continue
		}
		gen := CarnivalGenPos{Team: -1}
		for _, intField := range child.Ints {
			switch intField.Name {
			case "x":
				gen.Pos.X = int16(intField.Value)
			case "y":
				gen.Pos.Y = int16(intField.Value)
			case "team":
				gen.Team = intField.Value
			}
		}
		for _, field := range child.Children {
			switch field.Name {
			case "x":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					gen.Pos.X = int16(val)
				}
			case "y":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					gen.Pos.Y = int16(val)
				}
			case "team":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					gen.Team = val
				}
			}
		}
		entries = append(entries, posEntry{idx: idx, gen: gen})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].idx < entries[j].idx
	})
	out := make([]CarnivalGenPos, len(entries))
	for i, e := range entries {
		out[i] = e.gen
	}
	return out
}

func loadPets(path string) (*Pet, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	id, err := strconv.Atoi(strings.TrimSuffix(root.Name, ".img"))
	if err != nil {
		return nil, err
	}
	model := &Pet{
		ItemCore: &ItemCore{
			ID:      uint32(id),
			SlotMax: 100,
		},
	}
	model.classify()
	info := root.find("info")
	model.setTradeFlags(info)
	model.Hungry = info.Int("hungry", 1)
	model.Life = info.Int("life", 0)
	model.LimitedLife = info.Int("limitedLife", 0)
	model.NoRevive = info.Int("noRevive", 0) == 1
	for _, f := range info.Ints {
		if f.Value != 1 {
			continue
		}
		switch f.Name {
		case "pickupItem":
			model.Skills |= constant.PetSkillPickupItem
		case "longRange":
			model.Skills |= constant.PetSkillLongRange
		case "sweepForDrop":
			model.Skills |= constant.PetSkillDropSweep
		case "pickupAll":
			model.Skills |= constant.PetSkillPickupAll
		case "consumeHP":
			model.Skills |= constant.PetSkillConsumeHP
		case "consumeMP":
			model.Skills |= constant.PetSkillConsumeMP
		}
	}
	if interact := root.find("interact"); interact != nil {
		for _, cmd := range interact.Children {
			idx, err := strconv.Atoi(cmd.Name)
			if err != nil || idx < 0 {
				continue
			}
			for len(model.Commands) <= idx {
				model.Commands = append(model.Commands, PetCommand{})
			}
			model.Commands[idx] = PetCommand{
				Prob:     cmd.Int("prob", 0),
				Inc:      cmd.Int("inc", 0),
				MinLevel: cmd.Int("l0", 1),
				MaxLevel: cmd.Int("l1", constant.PetMaxLevel),
			}
		}
	}
	for _, iv := range info.Children {
		switch iv.Name {
		case "mob":
		case "icon":
		case "iconRaw":
		case "iconD":
		case "iconRawD":
		case "hungry":
		case "cash":
		case "life":
		case "limitedLife":
		case "noRevive":
		case "noMoveToLocker":
		case "pickupItem":
		case "consumeHP":
		case "consumeMP":
		case "sweepForDrop":
		case "nameTag":
		case "chatBalloon":
		case "pickupAll":
		case "longRange":
		case "multiPet":
		case "autoBuff":
		case "setItemID":
			break

		default:
			mutex.Lock()
			if _, ok := visit[iv.Name]; ok {
				mutex.Unlock()
				continue
			}
			visit[iv.Name] = true
			mutex.Unlock()
			log.Printf("%s is not declared in %s:info\n", iv.Name, filepath.Base(path))
		}
	}
	return model, nil
}

func loadSpecialItems(path string) (*[]*SpecialItem, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	specialItems := []*SpecialItem{}
	for _, v := range root.Children {
		model := SpecialItem{
			ItemCore: &ItemCore{
				SlotMax: 1,
			},
		}

		id, err := strconv.Atoi(v.Name)
		if err != nil {
			return nil, err
		}
		model.ID = uint32(id)
		model.classify()
		for _, iv := range v.Children {
			switch iv.Name {
			case "icon":
			case "name":
			case "delta":
			case "iconRaw":
			case "desc":
				break

			default:
				mutex.Lock()
				if _, ok := visit[iv.Name]; ok {
					mutex.Unlock()
					continue
				}
				visit[iv.Name] = true
				mutex.Unlock()
				log.Printf("%s is not declared in %s:info\n", iv.Name, filepath.Base(path))
			}
		}

		specialItems = append(specialItems, &model)
	}

	return &specialItems, nil
}

func loadStringNodeRecursive(root *node) map[uint32]map[string]string {

	result := map[uint32]map[string]string{}
	for _, child := range root.Children {

		id, err := strconv.Atoi(child.Name)
		if err != nil {

			childResult := loadStringNodeRecursive(&child)
			for k, v := range childResult {
				result[k] = v
			}
			continue
		}

		stringData := map[string]string{}
		for _, v := range child.Children {
			stringData[v.Name] = v.Value
		}

		result[uint32(id)] = stringData
	}

	return result
}

func loadStringResources(path string) (*map[uint32]map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	result := loadStringNodeRecursive(&root)
	return &result, nil
}

var rechargeableItems = []uint32{
	2070000, 2070001, 2070002, 2070003, 2070004, 2070005,
	2070006, 2070007, 2070008, 2070009, 2070010, 2070011,
	2070012, 2070013,
	2330000, 2330001, 2330002, 2330003, 2330004, 2330005,
	2331000, 2332000,
}

func loadNpcShops(path string) (*map[uint32]*Shop, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root shopRoot
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	result := make(map[uint32]*Shop)

	for _, shopNode := range root.Shops {
		npcID, err := strconv.ParseUint(shopNode.Name, 10, 32)
		if err != nil {
			continue
		}

		shop := &Shop{
			NpcID: uint32(npcID),
			Items: make([]ShopItem, 0, len(shopNode.Items)),
		}

		for _, itemNode := range shopNode.Items {
			item := ShopItem{}

			for _, intField := range itemNode.Ints {
				switch intField.Name {
				case "item":
					item.ItemID = uint32(intField.Value)
				case "price":
					item.Price = intField.Value
				}
			}

			if item.ItemID > 0 {
				if item.ItemID/10000 == constant.ItemCategoryShuriken && item.ItemID != constant.ItemShurikenBase {
					continue
				}
				shop.Items = append(shop.Items, item)
			}
		}

		existingRechargeable := make(map[uint32]bool)
		for _, existingItem := range shop.Items {
			category := existingItem.ItemID / 10000
			if category == constant.ItemCategoryShuriken || category == constant.ItemCategoryBullet {
				existingRechargeable[existingItem.ItemID] = true
			}
		}

		for _, rechargeID := range rechargeableItems {
			if !existingRechargeable[rechargeID] {
				shop.Items = append(shop.Items, ShopItem{ItemID: rechargeID})
			}
		}

		if len(shop.Items) > 0 {
			result[shop.NpcID] = shop
		}
	}

	return &result, nil
}

func loadTamingMob(path string) (*TamingMob, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	id, err := strconv.Atoi(strings.TrimSuffix(root.Name, ".img"))
	if err != nil {
		return nil, err
	}
	info := root.find("info")
	if info == nil {
		return nil, fmt.Errorf("'info' node not found: %s", path)
	}
	return &TamingMob{ID: uint32(id), Fatigue: info.Int("fatigue", 1), Speed: info.Int("speed", 100), Jump: info.Int("jump", 100)}, nil
}

var mobHitActions = []string{"hit1", "hit2", "hitF"}

func loadMob(path string) (*Mob, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	id, err := strconv.Atoi(strings.TrimSuffix(root.Name, ".img"))
	if err != nil {
		return nil, err
	}
	model := &Mob{ID: uint32(id)}

	info := root.find("info")
	if info == nil {
		return nil, fmt.Errorf("'info' node not found: %s", path)
	}

	model.BodyAttack = info.Int("bodyAttack", 0)
	model.Level = uint8(info.Int("level", 0))
	model.MaxHP = info.Int("maxHP", 0) + info.Int("finalmaxHP", 0)
	model.MaxMP = info.Int("maxMP", 0)
	model.MPRecovery = info.Int("mpRecovery", 0)
	model.Speed = int16(info.Int("speed", 0))
	model.FlySpeed = int16(info.Int("flySpeed", 0))
	model.PADamage = info.Int("PADamage", 0)
	model.PDDamage = info.Int("PDDamage", 0)
	model.MADamage = info.Int("MADamage", 0)
	model.MDDamage = info.Int("MDDamage", 0)
	model.ACC = info.Int("acc", 0)
	model.EVA = info.Int("eva", 0)
	model.EXP = uint32(info.Int("exp", 0))
	model.Undead = info.Int("undead", 0) == 1
	model.Pushed = info.Int("pushed", 1)
	model.SummonType = uint8(info.Int("summonType", 0))
	model.MobType = uint8(info.Int("mobType", 0))
	model.Boss = info.Int("boss", 0) != 0
	model.NoDoom = info.Int("noDoom", 0) != 0
	model.FfaLoot = info.Int("publicReward", 0) > 0
	model.ExplosiveReward = info.Int("explosiveReward", 0) > 0
	model.RemoveAfter = info.Int("removeAfter", 0)
	model.HpTagColor = uint8(info.Int("hpTagColor", 0))
	model.HpTagBgColor = uint8(info.Int("hpTagBgcolor", 0))
	model.DropItemPeriod = info.Int("dropItemPeriod", 0)
	model.DamagedByMob = info.Int("damagedByMob", 0) > 0
	model.Invincible = info.Int("invincible", 0) != 0
	model.FirstAttack = info.Int("firstAttack", 0) != 0
	model.NoFlip = info.Int("noFlip", 0) != 0
	model.FixedDamage = info.Int("fixedDamage", 0)
	model.OnlyNormalAttack = info.Int("onlyNormalAttack", 0) != 0
	model.CP = info.Int("getCP", 0)
	model.Point = info.Int("point", 0)
	model.Buff = uint32(info.Int("buff", 0))
	model.Link = info.Text("link", "")
	model.FS = float32(info.Float("fs", 0))
	if elemAttr := info.Text("elemAttr", ""); elemAttr != "" {
		model.ElemResist = make(map[string]int)
		for i := 0; i+1 < len(elemAttr); i += 2 {
			model.ElemResist[strings.ToLower(elemAttr[i:i+1])] = int(elemAttr[i+1] - '0')
		}
	}

	for _, iv := range info.Children {
		switch iv.Name {
		case "PDRate":
		case "MDRate":
		case "category":
		case "firstAttack":
		case "link":
		case "skill":
			model.Skills = parseMobInfoSkills(iv)
		case "attack":
		case "fixedDamage":
		case "flySpeed":
		case "mpRecovery":
		case "boss":
			model.Boss = true
		case "hpRecovery":
		case "revive":
			for _, child := range iv.Children {
				for _, intf := range child.Ints {
					if intf.Value > 0 {
						model.Revives = append(model.Revives, uint32(intf.Value))
					}
				}
			}
			for _, intf := range iv.Ints {
				if intf.Value > 0 {
					model.Revives = append(model.Revives, uint32(intf.Value))
				}
			}
		case "HPgaugeHide":
		case "rareItemDropLevel":
		case "noFlip":
		case "mbookID":
		case "finalmaxHP":
			for _, intf := range iv.Ints {
				model.MaxHP += intf.Value
			}
		case "changeableMob":
		case "changeableMob_Type":
		case "wp":
		case "ban":
			model.Banish = parseMobBanish(&iv)
		case "chaseSpeed":
		case "default":
		case "noregen":
		case "isRemoteRange":
		case "showNotRemoteDam":
		case "ignoreMovable":
		case "ignoreMoveImpact":
		case "selfDestruction":
			model.HasSelfDestruction = true
			for _, sdf := range iv.Ints {
				switch sdf.Name {
				case "removeAfter":
					model.RemoveAfter = sdf.Value
				case "action":
					model.SelfDestructionAction = int8(sdf.Value)
				case "hp":
					model.SelfDestructionHP = sdf.Value
				}
			}
		case "buff":
		case "speak":
		case "useReaction":
		case "ignoreFieldOut":
		case "defaultHP":
		case "defaultMP":
		case "partyBonusMob":
		case "firstAttackRange":
		case "hideMove":
		case "mobJobCategory":
		case "invincible":
		case "hideHP":
		case "hideName":
		case "noMobStatus":
		case "charismaEXP":
		case "willEXP":
		case "fixedBodyAttackDamageR":
		case "bodyDisease":
		case "bodyDiseaseLevel":
		case "summonEffect":
		case "disable":
		case "notAttack":
		case "underObject":
		case "damagedBySelectedSkill":
			for _, skill := range iv.Ints {
				model.DamagedBySkills = append(model.DamagedBySkills, uint32(skill.Value))
			}
		case "atom":
		case "getCP":
		case "damagedBySelectedMob":
		case "doNotRemove":
		case "loseItem":
			for _, entry := range iv.Children {
				model.LostItems = append(model.LostItems, LostItem{
					ItemID: uint32(entry.Int("id", 0)),
					Prob:   entry.Int("prop", 0),
					Count:  uint16(entry.Int("x", 0)),
				})
			}
		case "thumbnail":
		case "Speed":
		case "fixDamage":
		case "nonLevelCheckACC":
		case "nonLevelCheckEVA":
		case "patrol":
		case "onlyNormalAttack":
		case "effectiveSkill":
		case "mobZone":
		case "ignoreSkill":
		case "individualReward":
		case "FlySpeed":
		case "firstattack":
		case "removeQuest":
		case "bodyattack":
		case "damageModification":
		default:
			mutex.Lock()
			if _, seen := visit[iv.Name]; !seen {
				visit[iv.Name] = true
				log.Printf("%s is not declared in %s:info\n", iv.Name, filepath.Base(path))
			}
			mutex.Unlock()
		}
	}

	model.Attacks = parseMobAttacks(root)
	for i, slot := range model.Skills {
		if motion := root.find("skill" + strconv.Itoa(slot.Action)); motion != nil {
			for _, frame := range motion.Canvases {
				model.Skills[i].Duration += frame.Int("delay", 0)
			}
		}
	}
	// The client counts every action named hit... and plays hit1, hit2, hitF as actions 6, 7, 8 (sub_5BC5FD 0x5BE16B).
	for _, child := range root.Children {
		if len(child.Name) < 3 || !strings.EqualFold(child.Name[:3], "hit") {
			continue
		}
		name := mobHitActions[min(len(model.Hits), len(mobHitActions)-1)]
		duration := 0
		if motion := root.find(name); motion != nil {
			for _, frame := range motion.Canvases {
				duration += frame.Int("delay", 0)
			}
		}
		model.Hits = append(model.Hits, duration)
	}
	if motion := root.find("die1"); motion != nil {
		for _, frame := range motion.Canvases {
			model.Die += time.Duration(frame.Int("delay", 0)) * time.Millisecond
		}
	}
	for _, name := range []string{"stand", "move", "fly"} {
		if motion := root.find(name); motion != nil && len(motion.Canvases) > 0 {
			model.Body = GetRectFromWzNode(&motion.Canvases[0])
			for _, v := range motion.Canvases[0].Vectors {
				if v.Name == "origin" {
					model.OriginX = int32(v.X)
				}
			}
			break
		}
	}
	model.Fly = root.find("fly") != nil
	model.Mobile = root.find("move") != nil || model.Fly
	model.PartyBonus = info.Int("partyBonusMob", 0) > 0
	if play, ok := partyPlayMobs[model.ID]; ok {
		model.MaxHP, model.EXP = play.maxHP, play.exp
		model.Boss, model.PartyBonus = true, true
	}
	switch {
	case model.DamagedByMob:
		model.HpDisplay = MobHpDisplayNone
	case model.Boss && model.HpTagColor > 0:
		model.HpDisplay = MobHpDisplayBossBar
	case model.Boss && !model.PartyBonus:
		model.HpDisplay = MobHpDisplayNone
	default:
		model.HpDisplay = MobHpDisplayAttacker
	}

	return model, nil
}

type dropEntry struct {
	XMLName xml.Name      `xml:"imgdir"`
	Name    string        `xml:"name,attr"`
	Ints    []intField    `xml:"int"`
	Strings []stringField `xml:"string"`
}

type mobDropNode struct {
	XMLName xml.Name    `xml:"imgdir"`
	Name    string      `xml:"name,attr"`
	Entries []dropEntry `xml:"imgdir"`
}

type rewardRoot struct {
	XMLName xml.Name      `xml:"imgdir"`
	Name    string        `xml:"name,attr"`
	Mobs    []mobDropNode `xml:"imgdir"`
}

type globalRewardRoot struct {
	XMLName xml.Name    `xml:"imgdir"`
	Name    string      `xml:"name,attr"`
	Drops   []dropEntry `xml:"imgdir"`
}

type shopItemNode struct {
	XMLName xml.Name      `xml:"imgdir"`
	Name    string        `xml:"name,attr"`
	Ints    []intField    `xml:"int"`
	Strings []stringField `xml:"string"`
}

type shopNode struct {
	XMLName xml.Name       `xml:"imgdir"`
	Name    string         `xml:"name,attr"`
	Items   []shopItemNode `xml:"imgdir"`
}

type shopRoot struct {
	XMLName xml.Name   `xml:"imgdir"`
	Name    string     `xml:"name,attr"`
	Shops   []shopNode `xml:"imgdir"`
}

func parseDropEntry(entry dropEntry) Drop {
	model := Drop{}

	for _, intField := range entry.Ints {
		switch intField.Name {
		case "item":
			model.Item = uint32(intField.Value)
		case "money":
			model.Money = uint32(intField.Value)
		case "min":
			model.Min = uint16(intField.Value)
		case "max":
			model.Max = uint16(intField.Value)
		case "quest":
			model.Quest = uint32(intField.Value)
		}
	}

	for _, stringField := range entry.Strings {
		if stringField.Name == "prob" {
			probStr := strings.TrimPrefix(stringField.Value, "[R8]")
			value, err := strconv.ParseFloat(probStr, 32)
			if err == nil {
				model.Prob = float32(value)
			}
		}
	}

	return model
}

func loadRewardDrops(path string) (map[uint32][]Drop, map[uint32][]Drop, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()

	var root rewardRoot
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, nil, err
	}

	mobDrops := map[uint32][]Drop{}
	reactorDrops := map[uint32][]Drop{}
	for _, node := range root.Mobs {
		if strings.HasPrefix(node.Name, "m") {
			id, err := strconv.Atoi(strings.TrimPrefix(node.Name, "m"))
			if err != nil {
				continue
			}
			mobID := uint32(id)
			for _, entry := range node.Entries {
				mobDrops[mobID] = append(mobDrops[mobID], parseDropEntry(entry))
			}
		} else if strings.HasPrefix(node.Name, "r") {
			id, err := strconv.Atoi(strings.TrimPrefix(node.Name, "r"))
			if err != nil {
				continue
			}
			reactorID := uint32(id)
			for _, entry := range node.Entries {
				reactorDrops[reactorID] = append(reactorDrops[reactorID], parseDropEntry(entry))
			}
		}
	}

	return mobDrops, reactorDrops, nil
}

func loadGlobalDrops(path string) ([]GlobalDrop, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root globalRewardRoot
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	drops := make([]GlobalDrop, 0, len(root.Drops))
	for i, entry := range root.Drops {
		drop := GlobalDrop{Continent: -1}
		itemSet := false
		moneySet := false
		for _, field := range entry.Ints {
			switch field.Name {
			case "item":
				if field.Value <= 0 {
					return nil, fmt.Errorf("global drop %d has invalid item %d", i, field.Value)
				}
				itemSet = true
				drop.Item = uint32(field.Value)
			case "money":
				if field.Value <= 0 || field.Value > 1<<31-1 {
					return nil, fmt.Errorf("global drop %d has invalid money %d", i, field.Value)
				}
				moneySet = true
				drop.Money = uint32(field.Value)
			case "min":
				if field.Value < 0 || field.Value > 1<<16-1 {
					return nil, fmt.Errorf("global drop %d has invalid minimum quantity %d", i, field.Value)
				}
				drop.Min = uint16(field.Value)
			case "max":
				if field.Value < 0 || field.Value > 1<<16-1 {
					return nil, fmt.Errorf("global drop %d has invalid maximum quantity %d", i, field.Value)
				}
				drop.Max = uint16(field.Value)
			case "continent":
				drop.Continent = int32(field.Value)
			case "type":
				if field.Value < 0 || field.Value > int(GlobalDropTypeRegular) {
					return nil, fmt.Errorf("global drop %d has invalid type %d", i, field.Value)
				}
				drop.Type = GlobalDropType(field.Value)
			case "quest":
				if field.Value < 0 {
					return nil, fmt.Errorf("global drop %d has invalid quest %d", i, field.Value)
				}
				drop.Quest = uint32(field.Value)
			}
		}
		for _, field := range entry.Strings {
			if field.Name != "prob" {
				continue
			}
			value, err := strconv.ParseFloat(strings.TrimPrefix(field.Value, "[R8]"), 32)
			if err != nil {
				return nil, fmt.Errorf("global drop %d has invalid probability %q", i, field.Value)
			}
			drop.Prob = float32(value)
		}

		if itemSet == moneySet {
			return nil, fmt.Errorf("global drop %d must have exactly one of item or money", i)
		}
		if drop.Prob <= 0 || drop.Prob > 1 {
			return nil, fmt.Errorf("global drop %d has invalid probability %v", i, drop.Prob)
		}
		if drop.Min > drop.Max {
			return nil, fmt.Errorf("global drop %d has invalid quantity range %d..%d", i, drop.Min, drop.Max)
		}
		if itemSet && (drop.Min == 0 || drop.Max == 0) {
			return nil, fmt.Errorf("global drop %d has zero item quantity", i)
		}
		if drop.Continent < -1 || drop.Continent > 999 {
			return nil, fmt.Errorf("global drop %d has invalid continent %d", i, drop.Continent)
		}
		drops = append(drops, drop)
	}

	return drops, nil
}

// loadStandardPDD reads the defense each class branch is expected to have by level. A level the file skips takes the
// value of the last level it lists, and a level before the first listed one has none (the client's sub_658437).
func loadStandardPDD(path string) ([][]int, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}
	table := make([][]int, 6)
	for branch := range table {
		table[branch] = make([]int, 201)
		levels := root.find(strconv.Itoa(branch))
		if levels == nil {
			continue
		}
		listed := make(map[int]int, len(levels.Ints))
		for _, f := range levels.Ints {
			if level, err := strconv.Atoi(f.Name); err == nil {
				listed[level] = f.Value
			}
		}
		last := 0
		for level := range table[branch] {
			if v, ok := listed[level]; ok && v > 0 {
				last = v
			}
			table[branch][level] = last
		}
	}
	return table, nil
}

func loadExpTable(path string) ([]uint32, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	info := root.find("info")
	var expNode *node
	if info != nil {
		expNode = info.find("exp")
	}

	if expNode == nil {
		expNode = &root
	}

	expTable := make([]uint32, 201)

	if expNode != nil {
		for _, child := range expNode.Children {
			level, err := strconv.Atoi(child.Name)
			if err != nil {
				continue
			}
			if level < 0 || level > 200 {
				continue
			}

			var expValue int
			for _, intField := range child.Ints {
				if intField.Name == "" || intField.Name == "value" {
					expValue = intField.Value
					break
				}
			}
			if expValue == 0 {
				for _, intField := range child.Ints {
					expValue = intField.Value
					break
				}
			}
			if expValue == 0 && child.Value != "" {
				if val, err := strconv.Atoi(child.Value); err == nil {
					expValue = val
				}
			}

			if expValue > 0 {
				expTable[level] = uint32(expValue)
			}
		}
	}

	hasData := false
	for i := 1; i <= 10; i++ {
		if expTable[i] > 0 {
			hasData = true
			break
		}
	}

	if !hasData {
		return nil, fmt.Errorf("no exp table data found in %s", path)
	}

	return expTable, nil
}

func loadSkillClassFile(path string) (map[uint32]*Skill, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	skills := make(map[uint32]*Skill)

	skillNode := root.find("skill")
	if skillNode == nil {
		return skills, nil
	}

	for _, skillChild := range skillNode.Children {
		skillIDStr := skillChild.Name
		skillID, err := strconv.Atoi(skillIDStr)
		if err != nil {
			continue
		}

		// The client takes a skill with 0 in the thousands digit of its ID for passive and never uses it (0x638EB4), but
		// for the three listed.
		skill := &Skill{
			ID:         uint32(skillID),
			Class:      constant.ClassType(skillID / 10000),
			LevelData:  make(map[int]*SkillLevelData),
			Charge:     skillChild.find("keydown") != nil,
			PartyArea:  skillChild.find("affected") != nil,
			Projectile: skillChild.find("ball") != nil,
			Passive:    skillID/1000%10 == 0 && !slices.Contains([]int{5210000, 5220002, 5220011}, skillID),
			Melee:      slices.Contains(meleeSkills, skillID),
			Meso:       skillID == int(constant.SkillMesoExplosion),
		}

		if action := skillChild.find("action"); action != nil {
			for _, name := range action.Strings {
				skill.Actions = append(skill.Actions, name.Value)
			}
		}
		if prepare := skillChild.find("prepare"); prepare != nil {
			for _, field := range prepare.Strings {
				if field.Name == "action" {
					skill.Prepare = field.Value
				}
			}
		}

		for _, strField := range skillChild.Strings {
			switch strField.Name {
			case "elemAttr":
				skill.ElemAttr = strField.Value
			}
		}

		for _, intField := range skillChild.Ints {
			switch intField.Name {
			case "masterLevel":
				skill.MasterLevel = intField.Value
			case "weapon":
				skill.Weapon = intField.Value
			case "skillType":
				skill.FinalActions = intField.Value == 3
			case "invisible":
				if intField.Value > 0 {
					skill.Invisible = true
				}
			case "timeLimited":
				if intField.Value > 0 {
					skill.TimeLimited = true
				}
			case "combatOrders":
				if intField.Value > 0 {
					skill.CombatOrders = true
				}
			}
		}

		if final := skillChild.find("finalAttack"); final != nil {
			skill.FinalAttacks = make(map[uint32][]int, len(final.Children))
			for _, fa := range final.Children {
				faID, err := strconv.ParseUint(fa.Name, 10, 32)
				if err != nil {
					continue
				}
				for _, weapon := range fa.Ints {
					skill.FinalAttacks[uint32(faID)] = append(skill.FinalAttacks[uint32(faID)], weapon.Value)
				}
			}
		}

		if req := skillChild.find("req"); req != nil {
			skill.RequiredSkills = make(map[uint32]int, len(req.Ints))
			for _, intField := range req.Ints {
				reqID, err := strconv.ParseUint(intField.Name, 10, 32)
				if err != nil {
					continue
				}
				skill.RequiredSkills[uint32(reqID)] = intField.Value
			}
		}

		info := skillChild.find("info")
		if info != nil {
			for _, intField := range info.Ints {
				switch intField.Name {
				case "masterLevel":
					if skill.MasterLevel == 0 {
						skill.MasterLevel = intField.Value
					}
				case "invisible":
					if intField.Value > 0 {
						skill.Invisible = true
					}
				case "timeLimited":
					if intField.Value > 0 {
						skill.TimeLimited = true
					}
				case "combatOrders":
					if intField.Value > 0 {
						skill.CombatOrders = true
					}
				}
			}
		}

		if attack := skillChild.find("summon:attack1"); attack != nil {
			skill.SummonMobCount = 1
			if info := attack.find("info"); info != nil {
				skill.SummonMobCount = info.Int("mobCount", 1)
				if area := info.find("range"); area != nil {
					for _, v := range area.Vectors {
						switch v.Name {
						case "lt":
							skill.SummonLT = types.Vector2[int32]{X: int32(v.X), Y: int32(v.Y)}
						case "rb":
							skill.SummonRB = types.Vector2[int32]{X: int32(v.X), Y: int32(v.Y)}
						case "sp":
							skill.SummonSP = types.Vector2[int32]{X: int32(v.X), Y: int32(v.Y)}
						}
					}
					skill.SummonRange = area.Int("r", 0)
				}
			}
		}

		common := skillChild.find("common")
		if common != nil {
			for _, intField := range common.Ints {
				if intField.Name == "maxLevel" {
					skill.MaxLevel = intField.Value
					break
				}
			}
		}

		levelNode := skillChild.find("level")
		if levelNode != nil {
			if skill.MaxLevel == 0 {
				skill.MaxLevel = len(levelNode.Children)
			}

			for _, levelChild := range levelNode.Children {
				levelNum, err := strconv.Atoi(levelChild.Name)
				if err != nil {
					continue
				}

				levelData := &SkillLevelData{}

				for _, intField := range levelChild.Ints {
					switch intField.Name {
					case "mpCon":
						levelData.MPCon = intField.Value
					case "hpCon":
						levelData.HPCon = intField.Value
					case "moneyCon":
						levelData.MoneyCon = intField.Value
					case "itemCon":
						levelData.ItemCon = intField.Value
					case "itemConNo":
						levelData.ItemConNo = intField.Value
					case "itemConsume":
						levelData.ItemConsume = intField.Value
					case "bulletConsume":
						levelData.BulletConsume = intField.Value
					case "bulletCount":
						levelData.BulletCount = intField.Value
					case "damage":
						levelData.Damage = intField.Value
					case "damagepc":
						levelData.DamagePC = intField.Value
					case "fixdamage":
						levelData.FixDamage = intField.Value
					case "criticalDamage":
						levelData.CriticalDamage = intField.Value
					case "attackCount":
						levelData.AttackCount = intField.Value
					case "mobCount":
						levelData.MobCount = intField.Value
					case "pad":
						levelData.PAD = intField.Value
					case "mad":
						levelData.MAD = intField.Value
					case "pdd":
						levelData.PDD = intField.Value
					case "mdd":
						levelData.MDD = intField.Value
					case "eva":
						levelData.EVA = intField.Value
					case "acc":
						levelData.ACC = intField.Value
					case "str":
						levelData.STR = intField.Value
					case "hp":
						levelData.HP = intField.Value
					case "mp":
						levelData.MP = intField.Value
					case "jump":
						levelData.Jump = intField.Value
					case "speed":
						levelData.Speed = intField.Value
					case "mastery":
						levelData.Mastery = intField.Value
					case "prop":
						levelData.Prop = intField.Value
					case "range":
						levelData.Range = intField.Value
					case "time":
						levelData.Time = time.Duration(intField.Value) * time.Second
					case "cooltime":
						levelData.Cooldown = time.Duration(intField.Value) * time.Second
					case "morph":
						levelData.Morph = intField.Value
					case "x":
						levelData.X = intField.Value
					case "y":
						levelData.Y = intField.Value
					case "z":
						levelData.Z = intField.Value
					}
				}

				for _, strField := range levelChild.Strings {
					switch strField.Name {
					case "damage":

						if val, err := strconv.Atoi(strField.Value); err == nil {
							levelData.Damage = val
						}
					case "attackCount":

						if val, err := strconv.Atoi(strField.Value); err == nil {
							levelData.AttackCount = val
						}
					case "mobCount":

						if val, err := strconv.Atoi(strField.Value); err == nil {
							levelData.MobCount = val
						}
					case "acc":

						if val, err := strconv.Atoi(strField.Value); err == nil {
							levelData.ACC = val
						}
					case "time":

						if val, err := strconv.Atoi(strField.Value); err == nil {
							levelData.Time = time.Duration(val) * time.Second
						}
					case "hs":
						levelData.HS = strField.Value
					case "action":
						levelData.Action = strField.Value
					}
				}

				for _, vecField := range levelChild.Vectors {
					switch vecField.Name {
					case "lt":
						levelData.LT = types.Vector2[int32]{X: int32(vecField.X), Y: int32(vecField.Y)}
					case "rb":
						levelData.RB = types.Vector2[int32]{X: int32(vecField.X), Y: int32(vecField.Y)}
					}
				}

				skill.LevelData[levelNum] = levelData
			}
		} else {
			if skill.MaxLevel == 0 {
				skill.MaxLevel = 1
			}
		}

		block := skill.ID / 10000
		skill.Beginner = slices.Contains([]uint32{0, 1, 1000, 2000, 2001, 2002, 3000, 3001}, block)
		switch {
		case block == 2312:
			skill.FourthClass = true
		case skill.MaxLevel <= 15 && !skill.Invisible && skill.MasterLevel <= 0,
			slices.Contains([]uint32{3220010, 3120011, 33120010, 32120009, 5321006, 21120011, 22181004, 4340010}, skill.ID):
		case block >= 2212 && block < 3000:
			skill.FourthClass = block%10 >= 7
		case block >= 430 && block <= 434:
			skill.FourthClass = block%10 == 4 || skill.MasterLevel > 0
		default:
			skill.FourthClass = block%10 == 2 && skill.ID < 90000000 && !skill.Beginner
		}
		skill.Distributable = !skill.Beginner || slices.Contains([]uint32{1000, 1001, 1002}, skill.ID%10000)
		// A skill that affects the party around its user (WZ affected) gives magic attack as mad too (Meditation); one
		// with a hit effect also strikes (Heal). A passive one only adds to other attacks (Critical Shot). One that
		// reaches mobs with no damage and no hit effect only changes their state (Threaten, Slow), which the client
		// sends apart from attacks. One that gives a state other skills swing from is a buff, though its damage adds
		// to them (a charge).
		hit := skillChild.find("hit") != nil
		buff := skill.PartyArea && !hit || skill.GivesState()
		for _, data := range skill.LevelData {
			if buff || skill.Passive {
				break
			}
			if data.Damage > 0 || data.MAD > 0 || data.FixDamage > 0 || data.AttackCount > 0 || data.BulletCount > 0 || data.MobCount > 0 && hit {
				skill.Attack = true
				break
			}
		}

		skills[uint32(skillID)] = skill
	}

	return skills, nil
}

func getHardcodedExpTable() []uint32 {
	exp := []uint32{0, 15, 34, 57, 92, 135, 372, 560, 840, 1242, 1716, 2360, 3216, 4200, 5460, 7050, 8840, 11040, 13716, 16680, 20216, 24402, 28980, 34320, 40512, 47216, 54900, 63666, 73080, 83720, 95700, 108480, 122760, 138666, 155540, 174216, 194832, 216600, 240500, 266682, 294216, 324240, 356916, 391160, 428280, 468450, 510420, 555680, 604416, 655200, 709716, 748608, 789631, 832902, 878545, 926689, 977471, 1031036, 1087536, 1147032, 1209994, 1276301, 1346242, 1420016, 1497832, 1579913, 1666492, 1757815, 1854143, 1955750, 2062925, 2175973, 2295216, 2420993, 2553663, 2693603, 2841212, 2996910, 3161140, 3334370, 3517093, 3709829, 3913127, 4127566, 4353756, 4592341, 4844001, 5109452, 5389449, 5684790, 5996316, 6324914, 6671519, 7037118, 7422752, 7829518, 8258575, 8711144, 9188514, 9692044, 10223168, 10783397, 11374327, 11997640, 12655110, 13348610, 14080113, 14851703, 15665576, 16524049, 17429566, 18384706, 19392187, 20454878, 21575805, 22758159, 24005306, 25320796, 26708375, 28171993, 29715818, 31344244, 33061908, 34873700, 36784778, 38800583, 40926854, 43169645, 45535341, 48030677, 50662758, 53439077, 56367538, 59456479, 62714694, 66151459, 69776558, 73600313, 77633610, 81887931, 86375389, 91108760, 96101520, 101367883, 106992842, 112782213, 118962678, 125481832, 132358236, 139611467, 147262175, 155332142, 163844343, 172823012, 182293713, 192283408, 202820538, 213935103, 225658746, 238024845, 251068606, 264827165, 279339639, 294647508, 310794191, 327825712, 345790561, 364739883, 384727628, 405810702, 428049128, 451506220, 476248760, 502347192, 529875818, 558913012, 589541445, 621848316, 655925603, 691870326, 729784819, 769777027, 811960808, 856456260, 903390063, 952895838, 1005114529, 1060194805, 1118293480, 1179575962, 1244216724, 1312399800, 1384319309, 1460180007, 1540197871, 1624600714, 1713628833, 1807535693, 1906558648, 2011069705, 2121276324}

	expTable := make([]uint32, 201)
	copy(expTable, exp)
	if len(exp) < 201 {
		for i := len(exp); i < 201; i++ {
			expTable[i] = 0
		}
	}
	return expTable
}

func calculateDefaultExp(level int) uint32 {
	if level <= 0 || level > 200 {
		return 0
	}
	if level == 1 {
		return 15
	}

	baseExp := 15
	multiplier := 1.0
	if level > 10 {
		multiplier += float64(level-10) * 0.1
	}
	if level > 20 {
		multiplier += float64(level-20) * 0.15
	}
	if level > 30 {
		multiplier += float64(level-30) * 0.2
	}
	return uint32(float64(baseExp*level) * multiplier)
}

func loadCarnivalSkillData(path string) (map[uint32]*CarnivalSkill, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	out := make(map[uint32]*CarnivalSkill)
	for _, skillChild := range root.Children {
		skillID, err := strconv.Atoi(skillChild.Name)
		if err != nil {
			continue
		}
		skill := &CarnivalSkill{ID: uint32(skillID), HitChance: 100}
		target := 1
		for _, intField := range skillChild.Ints {
			switch intField.Name {
			case "spendCP":
				skill.SpendCP = intField.Value
			case "mobSkillID":
				skill.MobSkillID = uint32(intField.Value)
			case "level":
				skill.Level = uint8(intField.Value)
			case "target":
				target = intField.Value
			}
		}
		for _, field := range skillChild.Children {
			switch field.Name {
			case "spendCP":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					skill.SpendCP = val
				}
			case "mobSkillID":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					skill.MobSkillID = uint32(val)
				}
			case "level":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					skill.Level = uint8(val)
				}
			case "target":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					target = val
				}
			}
		}
		skill.TargetsAll = target > 1
		if skill.TargetsAll {
			skill.HitChance = 80
		}
		out[skill.ID] = skill
	}
	return out, nil
}

func loadCarnivalGuardianData(path string) (map[uint32]*CarnivalGuardian, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var root node
	if err := xml.NewDecoder(file).Decode(&root); err != nil {
		return nil, err
	}

	out := make(map[uint32]*CarnivalGuardian)
	for _, guardianChild := range root.Children {
		guardianID, err := strconv.Atoi(guardianChild.Name)
		if err != nil {
			continue
		}
		guardian := &CarnivalGuardian{ID: uint32(guardianID)}
		for _, intField := range guardianChild.Ints {
			switch intField.Name {
			case "spendCP":
				guardian.SpendCP = intField.Value
			case "mobSkillID":
				guardian.MobSkillID = uint32(intField.Value)
			case "level":
				guardian.Level = uint8(intField.Value)
			}
		}
		for _, field := range guardianChild.Children {
			switch field.Name {
			case "spendCP":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					guardian.SpendCP = val
				}
			case "mobSkillID":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					guardian.MobSkillID = uint32(val)
				}
			case "level":
				if val, parseErr := strconv.Atoi(field.Value); parseErr == nil {
					guardian.Level = uint8(val)
				}
			}
		}
		out[guardian.ID] = guardian
	}
	return out, nil
}
