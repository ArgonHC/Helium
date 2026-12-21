package penandpaper

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Limits of a table.
const (
	MaxFigures    = 50
	MaxAddAtOnce  = 10
	MaxFigureSize = 4
	MaxMapCells   = 500
	MinGrid       = 10
	MaxGrid       = 400
	DefaultGrid   = 70
)

// Position is a square of the battle map (column and row from the top
// left, counted from 0).
type Position struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Figure is someone at a table: a player character (linked to a character
// sheet, which holds name, hit points, armor class and conditions) or a
// figure of the game master (NPCs and monsters).
type Figure struct {
	ID          string  `json:"id"`
	CharacterID *string `json:"character_id,omitempty"`
	// Figures without a character:
	Name       string   `json:"name,omitempty"`
	HP         int      `json:"hp,omitempty"`
	HPMax      int      `json:"hp_max,omitempty"`
	HPTemp     int      `json:"hp_temp,omitempty"`
	AC         int      `json:"ac,omitempty"`
	InitBonus  int      `json:"init_bonus,omitempty"`
	Conditions []string `json:"conditions,omitempty"`
	Color      string   `json:"color,omitempty"`
	// All figures:
	// Hidden figures are seen only by game masters.
	Hidden     bool      `json:"hidden,omitempty"`
	Initiative *int      `json:"initiative,omitempty"`
	Pos        *Position `json:"pos,omitempty"`
	// Size in squares (1 medium, 2 large, 3 huge, 4 gargantuan).
	Size int `json:"size,omitempty"`
}

// Combat is a running fight: the round and whose turn it is.
type Combat struct {
	Round int    `json:"round"`
	Turn  string `json:"turn"`
}

// Map is the battle map of a table.
type Map struct {
	FileID string `json:"file_id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Grid is the size of a square in image pixels; the offset moves the
	// grid onto the squares printed on the image.
	Grid     int  `json:"grid"`
	OffsetX  int  `json:"offset_x"`
	OffsetY  int  `json:"offset_y"`
	ShowGrid bool `json:"show_grid"`
}

// Table is the state of a channel's table.
type Table struct {
	Figures []Figure `json:"figures"`
	Combat  *Combat  `json:"combat"`
	Map     *Map     `json:"map"`
}

func (t *Table) empty() bool { return len(t.Figures) == 0 && t.Combat == nil && t.Map == nil }

func (t *Table) figure(id string) *Figure {
	for i := range t.Figures {
		if t.Figures[i].ID == id {
			return &t.Figures[i]
		}
	}
	return nil
}

// Cols and Rows are the squares of the map.
func (m *Map) Cols() int {
	return min(max((m.Width-m.OffsetX+m.Grid-1)/m.Grid, 1), MaxMapCells)
}

func (m *Map) Rows() int {
	return min(max((m.Height-m.OffsetY+m.Grid-1)/m.Grid, 1), MaxMapCells)
}

// initiativeOf resolves the initiative bonus of a figure.
type bonusFunc func(f *Figure) int

// Order returns the figures in initiative order: highest initiative
// first, ties by initiative bonus, figures without initiative last in the
// order they were added.
func (t *Table) Order(bonus bonusFunc) []*Figure {
	out := make([]*Figure, len(t.Figures))
	for i := range t.Figures {
		out[i] = &t.Figures[i]
	}
	slices.SortStableFunc(out, func(a, b *Figure) int {
		switch {
		case a.Initiative == nil && b.Initiative == nil:
			return 0
		case a.Initiative == nil:
			return 1
		case b.Initiative == nil:
			return -1
		}
		if c := cmp.Compare(*b.Initiative, *a.Initiative); c != 0 {
			return c
		}
		return cmp.Compare(bonus(b), bonus(a))
	})
	return out
}

// turnOrder lists the ids of the figures that take turns (initiative set).
func (t *Table) turnOrder(bonus bonusFunc) []string {
	var ids []string
	for _, f := range t.Order(bonus) {
		if f.Initiative != nil {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

// Advance moves the turn forward (step 1) or back (step -1); passing the
// end of the order starts the next round.
func (t *Table) Advance(step int, bonus bonusFunc) {
	if t.Combat == nil {
		return
	}
	ids := t.turnOrder(bonus)
	if len(ids) == 0 {
		t.Combat.Turn = ""
		return
	}
	i := slices.Index(ids, t.Combat.Turn)
	if i < 0 {
		t.Combat.Turn = ids[0]
		return
	}
	i += step
	switch {
	case i >= len(ids):
		i = 0
		t.Combat.Round++
	case i < 0:
		if t.Combat.Round <= 1 {
			return
		}
		i = len(ids) - 1
		t.Combat.Round--
	}
	t.Combat.Turn = ids[i]
}

// Remove takes a figure off the table; when it was its turn, the next
// figure's turn begins.
func (t *Table) Remove(id string, bonus bonusFunc) {
	if t.Combat != nil && t.Combat.Turn == id {
		ids := t.turnOrder(bonus)
		next := ""
		if i := slices.Index(ids, id); i >= 0 && len(ids) > 1 {
			next = ids[(i+1)%len(ids)]
			if i == len(ids)-1 {
				t.Combat.Round++
			}
		}
		t.Combat.Turn = next
	}
	t.Figures = slices.DeleteFunc(t.Figures, func(f Figure) bool { return f.ID == id })
}

// NumberedNames returns names for count new figures: the name itself for
// one figure, else "Goblin 1", "Goblin 2", ... after numbers in use.
func (t *Table) NumberedNames(name string, count int) []string {
	if count <= 1 {
		return []string{name}
	}
	used := 0
	for _, f := range t.Figures {
		if rest, ok := strings.CutPrefix(f.Name, name+" "); ok {
			if n, err := strconv.Atoi(rest); err == nil && n > used {
				used = n
			}
		}
	}
	out := make([]string, count)
	for i := range out {
		out[i] = name + " " + strconv.Itoa(used+i+1)
	}
	return out
}

// Health describes hit points without numbers: "unhurt", "injured",
// "bloodied" (at most half) or "down" (0).
func Health(hp, maxHP int) string {
	switch {
	case hp <= 0:
		return "down"
	case hp*2 <= maxHP:
		return "bloodied"
	case hp < maxHP:
		return "injured"
	}
	return "unhurt"
}

// ApplyHP changes hit points by delta: damage uses up temporary hit points
// first, healing stops at the maximum.
func ApplyHP(hp, temp, maxHP, delta int) (int, int) {
	if delta < 0 {
		dmg := -delta
		used := min(temp, dmg)
		temp -= used
		hp = max(hp-(dmg-used), 0)
		return hp, temp
	}
	return min(hp+delta, maxHP), temp
}
