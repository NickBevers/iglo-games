package library

type Category struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

var order = []Category{
	{"platform", "Platform", 0}, {"action", "Action", 0}, {"adventure", "Adventure", 0},
	{"roleplaying", "Role playing", 0}, {"shooting", "Shooting", 0}, {"fighting", "Fighting", 0},
	{"racing", "Racing", 0}, {"sports", "Sports", 0}, {"puzzle", "Puzzle and board", 0},
	{"strategy", "Strategy and simulation", 0}, {"other", "Other games", 0}, {"japan", "Japan only", 0}, {"extras", "Extras", 0},
}
var neighbour = map[string]string{
	"platform": "action", "adventure": "action", "shooting": "action", "fighting": "action",
	"roleplaying": "adventure", "racing": "sports",
}

func known(id string) bool {
	for _, c := range order {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (l *Library) Valid(system, category string) bool {
	if system == "" {
		return category == ""
	}
	return l.Categories[system] != nil && (category == "" || category == "all" || known(category))
}

func categories(games []*Game) []Category {
	const minimum = 7
	counts := map[string]int{}
	for _, g := range games {
		counts[g.Category]++
	}
	large := 0
	for id, n := range counts {
		if id != "other" && id != "japan" && id != "extras" && n >= minimum {
			large++
		}
	}
	merged := map[string]int{}
	for _, g := range games {
		id := g.Category
		if id != "extras" && id != "japan" {
			if large < 2 {
				id = "other"
			} else if counts[id] < minimum {
				id = neighbour[id]
				if counts[id] < minimum {
					id = "other"
				}
			}
		}
		g.Category = id
		merged[id]++
	}
	out := []Category{{"all", "All games", len(games) - merged["extras"]}}
	for _, c := range order {
		c.Count = merged[c.ID]
		if c.Count == 0 {
			continue
		}
		if c.ID == "japan" || c.ID == "extras" {
			if c.Count < minimum {
				continue
			}
		} else if large < 2 {
			continue
		}
		out = append(out, c)
	}
	return out
}
