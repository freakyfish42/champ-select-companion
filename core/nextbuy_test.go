package core

import (
	"strconv"
	"strings"
	"testing"
)

// a small slice of item.json: Luden's = Lost Chapter + Blasting Wand + 1000? (made-up but shaped like the real one)
const itemsJSON = `{"data":{
 "1052":{"name":"Amplifying Tome","gold":{"total":400}},
 "1026":{"name":"Blasting Wand","gold":{"total":850}},
 "3802":{"name":"Lost Chapter","from":["1052","1052"],"gold":{"total":1200}},
 "6655":{"name":"Luden's Echo","from":["3802","1026"],"gold":{"total":2750}},
 "1001":{"name":"Boots","gold":{"total":300}},
 "3020":{"name":"Sorcerer's Shoes","from":["1001"],"gold":{"total":1100}},
 "1056":{"name":"Doran's Ring","gold":{"total":400}},
 "2003":{"name":"Health Potion","gold":{"total":50}},
 "3089":{"name":"Rabadon's Deathcap","from":["1058","1058"],"gold":{"total":3600}},
 "1058":{"name":"Needlessly Large Rod","gold":{"total":1200}}
}}`

func TestNextBuy(t *testing.T) {
	db, err := ParseItems(strings.NewReader(itemsJSON))
	if err != nil || db[6655].Cost != 2750 || len(db[6655].From) != 2 {
		t.Fatal(db[6655], err)
	}
	order := BuyOrder([]int{1056, 2003, 2003}, []int{6655, 3089}, []int{3020}, 600)
	if len(order) != 3 || order[0] != 6655 || order[1] != 3020 || order[2] != 3089 {
		t.Fatal("order", order)
	}
	if o := BuyOrder([]int{1056}, []int{6655}, []int{3020}, 10); o[0] != 1056 {
		t.Error("start items first in the first minutes", o)
	}
	for _, c := range []struct {
		name  string
		owned []int
		gold  float64
		want  string
	}{
		{"nothing yet, rich", []int{1056}, 3000, "6655 2750 ready"},
		{"nothing yet, 1250g: best part is Lost Chapter", []int{1056}, 1250, "6655 2750 part 3802 1200"},
		{"own a tome: Lost Chapter costs 800 now", []int{1056, 1052}, 900, "6655 2350 part 1026 850"},
		{"own Lost Chapter: Luden's costs 1550", []int{1056, 3802}, 1550, "6655 1550 ready"},
		{"Luden's done: boots next", []int{1056, 6655}, 350, "3020 1100 part 1001 300"},
		{"own Boots: Sorcs cost 800", []int{6655, 1001}, 800, "3020 800 ready"},
		{"poor: nothing affordable", []int{6655, 3020}, 100, "3089 3600"},
	} {
		b, ok := NextBuy(order, c.owned, c.gold, db)
		got := ""
		if ok {
			got = strings.TrimSpace(strings.Join([]string{itoa(b.ID), itoa(b.Cost), map[bool]string{true: "ready"}[b.Ready]}, " "))
			if b.PartID != 0 {
				got += " part " + itoa(b.PartID) + " " + itoa(b.PartC)
			}
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if _, ok := NextBuy(order, []int{6655, 3020, 3089}, 5000, db); ok {
		t.Error("all bought: nothing")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
