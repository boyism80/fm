package wz

type ShopItem struct {
	ItemID uint32
	Price  int
}

type Shop struct {
	NpcID uint32
	Items []ShopItem
}

func (s *Shop) Find(itemID uint32) *ShopItem {
	for i := range s.Items {
		if s.Items[i].ItemID == itemID {
			return &s.Items[i]
		}
	}
	return nil
}

// PointPrices are the least meso a shop asks for a point of HP and of MP, of the potions that fill a fixed amount of it.
type PointPrices struct {
	HP, MP float64
}

// PointPrices are the least the shops ask for a point of HP and of MP.
func (r *Resources) PointPrices() PointPrices {
	var p PointPrices
	least := func(at *float64, price, points int) {
		if points <= 0 {
			return
		}
		if per := float64(price) / float64(points); *at == 0 || per < *at {
			*at = per
		}
	}
	for _, s := range r.Shops {
		for _, it := range s.Items {
			if c, ok := r.Items[it.ItemID].(*Consume); ok && it.Price > 0 {
				least(&p.HP, it.Price, c.ActiveEffect.HP)
				least(&p.MP, it.Price, c.ActiveEffect.MP)
			}
		}
	}
	return p
}

// Of is what hp HP and mp MP cost at these prices: what a potion no shop sells spares of the ones they do for what it
// fills.
func (p PointPrices) Of(hp, mp float64) float64 {
	return hp*p.HP + mp*p.MP
}
