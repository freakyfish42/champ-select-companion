package core

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
)

// Item is one item from Riot's Data Dragon (item.json): its full price and what it's built from.
type Item struct {
	Name string
	Cost int   // full price
	From []int // components
}

// ItemDB maps item ids to items.
type ItemDB map[int]Item

// FetchItems reads Data Dragon's item list for a game version (the build's "version").
func FetchItems(hc *http.Client, version string) (ItemDB, error) {
	req, _ := http.NewRequest("GET", "https://ddragon.leagueoflegends.com/cdn/"+version+"/data/en_US/item.json", nil)
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("Data Dragon answered %d", res.StatusCode)
	}
	return ParseItems(io.LimitReader(res.Body, 8<<20))
}

func ParseItems(r io.Reader) (ItemDB, error) {
	var raw struct {
		Data map[string]struct {
			Name string   `json:"name"`
			From []string `json:"from"`
			Gold struct {
				Total int `json:"total"`
			} `json:"gold"`
		} `json:"data"`
	}
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return nil, err
	}
	db := ItemDB{}
	for k, v := range raw.Data {
		var id int
		if _, err := fmt.Sscan(k, &id); err != nil {
			continue
		}
		it := Item{Name: v.Name, Cost: v.Gold.Total}
		for _, f := range v.From {
			var c int
			if _, err := fmt.Sscan(f, &c); err == nil {
				it.From = append(it.From, c)
			}
		}
		db[id] = it
	}
	return db, nil
}

// BuyOrder is the order the card's build is bought in: start items (only in the first two minutes), the first core
// item, the boots, then the other core items.
func BuyOrder(start, core, boots []int, gameTime float64) []int {
	var out []int
	if gameTime < 120 {
		out = append(out, start...)
	}
	if len(core) > 0 {
		out = append(out, core[0])
	}
	out = append(out, boots...)
	if len(core) > 1 {
		out = append(out, core[1:]...)
	}
	return out
}

// Buy is what the card highlights: the next item in the build you don't have, what it still costs (the parts you
// own count), whether you can afford it, and else the most expensive part of it you can afford.
type Buy struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Cost   int    `json:"cost"`
	Ready  bool   `json:"ready"`
	PartID int    `json:"partId,omitempty"`
	Part   string `json:"part,omitempty"`
	PartC  int    `json:"partCost,omitempty"`
}

// NextBuy finds it. owned is your inventory (item ids, repeats allowed); ok is false when the build is all bought
// or nothing is known.
func NextBuy(order, owned []int, gold float64, db ItemDB) (Buy, bool) {
	have := map[int]int{}
	for _, id := range owned {
		have[id]++
	}
	for _, id := range order {
		it, known := db[id]
		if !known {
			continue
		}
		if have[id] > 0 {
			have[id]-- // bought (two of the same item in a build count twice)
			continue
		}
		left := map[int]int{}
		for k, v := range have {
			left[k] = v
		}
		cost := remaining(id, db, left, 0)
		b := Buy{ID: id, Name: it.Name, Cost: cost, Ready: gold >= float64(cost)}
		if !b.Ready {
			// the most expensive part still to buy that you can afford now
			var parts []int
			missing(id, db, copyMap(have), &parts, 0)
			pcs := map[int]int{}
			for _, p := range parts {
				pcs[p] = remaining(p, db, copyMap(have), 0)
			}
			sort.SliceStable(parts, func(i, j int) bool { return pcs[parts[i]] > pcs[parts[j]] })
			for _, p := range parts {
				if pc := pcs[p]; pc > 0 && gold >= float64(pc) {
					b.PartID, b.Part, b.PartC = p, db[p].Name, pc
					break
				}
			}
		}
		return b, true
	}
	return Buy{}, false
}

// remaining: what an item still costs when the components you own (in have, used up as they count) go into it.
func remaining(id int, db ItemDB, have map[int]int, depth int) int {
	it := db[id]
	if depth > 0 && have[id] > 0 {
		have[id]--
		return 0
	}
	if depth > 6 {
		return it.Cost
	}
	cost := it.Cost
	for _, c := range it.From {
		cost -= db[c].Cost - remaining(c, db, have, depth+1)
	}
	if cost < 0 {
		cost = 0
	}
	return cost
}

// missing lists the components of id (any depth) you don't own yet.
func missing(id int, db ItemDB, have map[int]int, out *[]int, depth int) {
	if depth > 6 {
		return
	}
	for _, c := range db[id].From {
		if have[c] > 0 {
			have[c]--
			continue
		}
		*out = append(*out, c)
		missing(c, db, have, out, depth+1)
	}
}

func copyMap(m map[int]int) map[int]int {
	out := map[int]int{}
	for k, v := range m {
		out[k] = v
	}
	return out
}
