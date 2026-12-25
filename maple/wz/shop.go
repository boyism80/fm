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

type PointPrices struct {
	HP, MP float64
}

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

func (p PointPrices) Of(hp, mp float64) float64 {
	return hp*p.HP + mp*p.MP
}
