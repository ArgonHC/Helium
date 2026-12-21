package penandpaper

import (
	"errors"
	"strings"
	"testing"

	"github.com/ArgonHC/Helium/server/internal/apperr"
)

// seq returns a source that yields the given values in turn.
func seq(values ...int) Source {
	i := 0
	return func(n int) int {
		v := values[i%len(values)]
		i++
		if v > n {
			panic("test source value above sides")
		}
		return v
	}
}

func TestParseDice(t *testing.T) {
	cases := map[string]string{
		"20":           "1d20",
		"d20":          "1d20",
		"1d20+5":       "1d20+5",
		"2d6 + 3":      "2d6+3",
		"4d6dl1":       "4d6dl1",
		"4d6kh3":       "4d6kh3",
		"2D20K":        "2d20kh1",
		"adv+5":        "2d20kh1+5",
		"dis-1":        "2d20kl1-1",
		"d%":           "1d100",
		"3d6!":         "3d6!",
		"2d6ro<2":      "2d6ro<2",
		"1d20r1":       "1d20r1",
		"-1d4":         "-1d4",
		"1d8+1d6+2-1":  "1d8+1d6+2-1",
		"6x4d6dl1":     "4d6dl1",
		"6x 4d6dl1":    "4d6dl1",
		"10d10kl2 + 4": "10d10kl2+4",
	}
	for in, want := range cases {
		e, err := ParseDice(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got := e.String(); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	e, _ := ParseDice("6x4d6dl1")
	if e.Repeat != 6 || e.Dice() != 24 {
		t.Errorf("repeat %d dice %d", e.Repeat, e.Dice())
	}
	bad := map[string]string{
		"":          "dice_syntax",
		"hello":     "dice_syntax",
		"1d20 5":    "dice_syntax",
		"1d":        "dice_syntax",
		"1":         "dice_limit",
		"1d1":       "dice_limit",
		"101d6":     "dice_limit",
		"1d1001":    "dice_limit",
		"11x1d6":    "dice_limit",
		"3x100d6":   "dice_limit",
		"4d6kh5":    "dice_syntax",
		"4d6dl4":    "dice_syntax",
		"4d6!kh3":   "dice_syntax",
		"1d6r6":     "dice_syntax",
		"1d20q":     "dice_syntax",
		"1d20++1":   "dice_syntax",
		"1d6kh1kh1": "dice_syntax",
		"99999999":  "dice_limit",
	}
	for in, code := range bad {
		_, err := ParseDice(in)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != code {
			t.Errorf("%q: error %v, want %s", in, err, code)
		}
	}
}

func TestRoll(t *testing.T) {
	e, _ := ParseDice("4d6dl1+2")
	r := e.Roll(seq(3, 1, 6, 4))[0]
	if r.Total != 15 || r.Terms[0].Value != 13 || !r.Terms[0].Dice[1].Dropped {
		t.Fatalf("4d6dl1+2: %+v", r)
	}
	e, _ = ParseDice("adv+5")
	r = e.Roll(seq(7, 18))[0]
	if r.Total != 23 || r.Natural == nil || *r.Natural != 18 || !r.Terms[0].Dice[0].Dropped {
		t.Fatalf("adv: %+v", r)
	}
	e, _ = ParseDice("dis")
	r = e.Roll(seq(20, 1))[0]
	if r.Total != 1 || *r.Natural != 1 {
		t.Fatalf("dis: %+v", r)
	}
	// Exploding: 6 explodes into 6 into 2.
	e, _ = ParseDice("1d6!")
	r = e.Roll(seq(6, 6, 2))[0]
	if r.Total != 14 || len(r.Terms[0].Dice) != 3 || !r.Terms[0].Dice[0].Exploded || r.Terms[0].Dice[2].Exploded {
		t.Fatalf("explode: %+v", r)
	}
	// Reroll once: the second 1 stays.
	e, _ = ParseDice("1d20ro1")
	r = e.Roll(seq(1, 1))[0]
	if r.Total != 1 || len(r.Terms[0].Dice) != 2 || !r.Terms[0].Dice[0].Rerolled {
		t.Fatalf("reroll once: %+v", r)
	}
	// Reroll up to 2 until the die shows more.
	e, _ = ParseDice("1d6r<2")
	r = e.Roll(seq(1, 2, 5))[0]
	if r.Total != 5 || len(r.Terms[0].Dice) != 3 {
		t.Fatalf("reroll: %+v", r)
	}
	// Subtraction and two d20 terms: the first d20 counts as natural.
	e, _ = ParseDice("1d20-1d20")
	r = e.Roll(seq(12, 5))[0]
	if r.Total != 7 || *r.Natural != 12 {
		t.Fatalf("minus: %+v", r)
	}
	// Repeats.
	e, _ = ParseDice("3x2d6")
	rs := e.Roll(seq(1, 2, 3, 4, 5, 6))
	if len(rs) != 3 || rs[0].Total != 3 || rs[2].Total != 11 {
		t.Fatalf("repeat: %+v", rs)
	}
	// Explosions stop at the limit.
	e, _ = ParseDice("1d2!")
	r = e.Roll(seq(2))[0]
	if len(r.Terms[0].Dice) != maxRerollsTotal+1 {
		t.Fatalf("explosion limit: %d dice", len(r.Terms[0].Dice))
	}
	// Real randomness stays in range.
	e, _ = ParseDice("100d20")
	for _, d := range e.Roll(CryptoSource)[0].Terms[0].Dice {
		if d.Value < 1 || d.Value > 20 {
			t.Fatalf("die out of range: %d", d.Value)
		}
	}
}

func TestSplitCommand(t *testing.T) {
	cases := []struct{ in, notation, label string }{
		{"20", "1d20", ""},
		{"1d20+5 Stealth", "1d20+5", "Stealth"},
		{"1d20 + 5 to hit", "1d20+5", "to hit"},
		{"8d6 # Fireball", "8d6", "Fireball"},
		{"1d20#init", "1d20", "init"},
		{"1d20 5", "1d20", "5"},
		{"6x 4d6dl1 stats", "4d6dl1", "stats"},
	}
	for _, c := range cases {
		e, label, err := SplitCommand(c.in)
		if err != nil || e.String() != c.notation || label != c.label {
			t.Errorf("%q = %q %q %v, want %q %q", c.in, e.String(), label, err, c.notation, c.label)
		}
	}
	if _, _, err := SplitCommand("Stealth please"); err == nil {
		t.Error("words without dice accepted")
	}
}

func TestSheet(t *testing.T) {
	if Modifier(10) != 0 || Modifier(11) != 0 || Modifier(9) != -1 || Modifier(8) != -1 || Modifier(7) != -2 || Modifier(20) != 5 || Modifier(1) != -5 {
		t.Fatal("ability modifiers")
	}
	if Proficiency(1) != 2 || Proficiency(4) != 2 || Proficiency(5) != 3 || Proficiency(17) != 6 {
		t.Fatal("proficiency bonus")
	}
	s := DefaultSheet()
	s.Level = 5
	s.Abilities["dex"] = 16
	s.Abilities["wis"] = 13
	s.Saves = []string{"dex", "dex"}
	s.Skills = map[string]int{"stealth": 2, "perception": 1, "arcana": 0}
	s.InitiativeBonus = 1
	s.HP = 50
	s.Attacks = []Attack{{Name: "Shortbow", Bonus: 6, Damage: "1d6 + 3"}}
	s.Resources = []Resource{{Name: "Ki", Current: 9, Max: 5}}
	s.Conditions = []string{"prone", "blinded"}
	v, err := s.Validate()
	if err != nil {
		t.Fatal(err)
	}
	if v.HP != v.HPMax || v.Resources[0].Current != 5 || len(v.Saves) != 1 || len(v.Skills) != 2 {
		t.Fatalf("normalised sheet: %+v", v)
	}
	if v.Conditions[0] != "blinded" || v.Attacks[0].Damage != "1d6+3" || len(v.Attacks[0].ID) != 8 {
		t.Fatalf("normalised lists: %+v %+v", v.Conditions, v.Attacks)
	}
	if v.SkillModifier("stealth") != 9 || v.SkillModifier("perception") != 4 || v.SaveModifier("dex") != 6 || v.SaveModifier("str") != 0 || v.InitiativeModifier() != 4 {
		t.Fatal("check modifiers")
	}
	cr, err := v.Resolve(Check{Key: "skill:stealth", Mode: "adv"})
	if err != nil || cr.Roll.String() != "2d20kh1+9" {
		t.Fatalf("stealth with advantage: %v %v", cr.Roll.String(), err)
	}
	cr, err = v.Resolve(Check{Key: "attack:" + v.Attacks[0].ID})
	if err != nil || cr.Roll.String() != "1d20+6" || cr.Damage == nil || cr.Damage.DoubledDice().String() != "2d6+3" {
		t.Fatalf("attack: %+v %v", cr, err)
	}
	if _, err := v.Resolve(Check{Key: "skill:cooking"}); err == nil {
		t.Fatal("unknown skill resolved")
	}
	for _, bad := range []func(*Sheet){
		func(s *Sheet) { s.Level = 21 },
		func(s *Sheet) { s.Abilities["str"] = 31 },
		func(s *Sheet) { s.Abilities["luck"] = 10 },
		func(s *Sheet) { s.Saves = []string{"luck"} },
		func(s *Sheet) { s.Skills = map[string]int{"cooking": 1} },
		func(s *Sheet) { s.Conditions = []string{"sleepy"} },
		func(s *Sheet) { s.Attacks = []Attack{{Name: "Sword", Damage: "lots"}} },
		func(s *Sheet) { s.Color = "red" },
		func(s *Sheet) { s.Species = strings.Repeat("x", 41) },
		func(s *Sheet) { s.HPMax = 0 },
	} {
		s := DefaultSheet()
		bad(&s)
		if _, err := s.Validate(); err == nil {
			t.Errorf("invalid sheet accepted: %+v", s)
		}
	}
}

func TestTable(t *testing.T) {
	ini := func(v int) *int { return &v }
	tab := &Table{Figures: []Figure{
		{ID: "a", Name: "Goblin", InitBonus: 2, Initiative: ini(12)},
		{ID: "b", Name: "Orc", InitBonus: 0},
		{ID: "c", Name: "Wolf", InitBonus: 3, Initiative: ini(12)},
		{ID: "d", Name: "Bat", Initiative: ini(18)},
	}}
	bonus := func(f *Figure) int { return f.InitBonus }
	var order []string
	for _, f := range tab.Order(bonus) {
		order = append(order, f.ID)
	}
	if strings.Join(order, "") != "dcab" {
		t.Fatalf("order %v", order)
	}
	tab.Combat = &Combat{Round: 1}
	tab.Advance(1, bonus)
	if tab.Combat.Turn != "d" {
		t.Fatalf("first turn %q", tab.Combat.Turn)
	}
	tab.Advance(1, bonus)
	tab.Advance(1, bonus)
	tab.Advance(1, bonus) // b has no initiative and is skipped
	if tab.Combat.Turn != "d" || tab.Combat.Round != 2 {
		t.Fatalf("after a round: %+v", tab.Combat)
	}
	tab.Advance(-1, bonus)
	if tab.Combat.Turn != "a" || tab.Combat.Round != 1 {
		t.Fatalf("back: %+v", tab.Combat)
	}
	tab.Remove("a", bonus)
	if tab.Combat.Turn != "d" || tab.Combat.Round != 2 || len(tab.Figures) != 3 {
		t.Fatalf("remove current: %+v", tab.Combat)
	}
	if got := tab.NumberedNames("Goblin", 3); strings.Join(got, ",") != "Goblin 1,Goblin 2,Goblin 3" {
		t.Fatalf("names %v", got)
	}
	tab.Figures = append(tab.Figures, Figure{ID: "e", Name: "Goblin 4"})
	if got := tab.NumberedNames("Goblin", 2); strings.Join(got, ",") != "Goblin 5,Goblin 6" {
		t.Fatalf("names %v", got)
	}
	if Health(10, 10) != "unhurt" || Health(6, 10) != "injured" || Health(5, 10) != "bloodied" || Health(0, 10) != "down" {
		t.Fatal("health")
	}
	if hp, temp := ApplyHP(10, 5, 12, -8); hp != 7 || temp != 0 {
		t.Fatalf("damage %d %d", hp, temp)
	}
	if hp, temp := ApplyHP(3, 2, 12, 20); hp != 12 || temp != 2 {
		t.Fatalf("heal %d %d", hp, temp)
	}
	if hp, _ := ApplyHP(3, 0, 12, -20); hp != 0 {
		t.Fatalf("overkill %d", hp)
	}
	heal := 5
	dying := Sheet{HP: 0, HPMax: 12, DeathSaves: DeathSaves{Successes: 1, Failures: 2}}
	VitalsInput{HPDelta: &heal}.apply(&dying)
	if dying.HP != 5 || dying.DeathSaves != (DeathSaves{}) {
		t.Fatalf("healing a dying character: %+v", dying)
	}
	m := Map{Width: 1000, Height: 700, Grid: 70, OffsetX: 10}
	if m.Cols() != 15 || m.Rows() != 10 {
		t.Fatalf("map %dx%d", m.Cols(), m.Rows())
	}
}

func TestRollText(t *testing.T) {
	nat := 20
	d := RollData{Type: "roll", Notation: "1d20+5", Character: &CharacterRef{Name: "Thorin_*"}, Kind: "skill", Name: "sleight_of_hand",
		Mode: "adv", Results: []Result{{Total: 25, Natural: &nat}}}
	want := "🎲 Thorin\\_\\*, Sleight of Hand: `1d20+5` with advantage → **25** (natural 20)"
	if got := d.Text(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	d = RollData{Type: "roll", Notation: "1d20+6", Kind: "attack", Name: "Shortbow", Results: []Result{{Total: 26, Natural: &nat}},
		Damage: []Result{{Notation: "2d6+3", Total: 11}}, Crit: true}
	want = "⚔️ Shortbow: attack `1d20+6` → **26** (natural 20), critical hit, damage `2d6+3` → **11**"
	if got := d.Text(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	d = RollData{Type: "roll", Notation: "6x4d6dl1", Label: "Stats", Results: []Result{{Total: 12}, {Total: 15}}}
	if got := d.Text(); got != "🎲 Stats: `6x4d6dl1` → **12**, **15**" {
		t.Fatalf("got %q", got)
	}
}
