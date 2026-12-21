package penandpaper

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ArgonHC/Helium/server/internal/apperr"
)

// Abilities of D&D 5e, in sheet order.
var Abilities = []string{"str", "dex", "con", "int", "wis", "cha"}

// Skills maps every D&D 5e skill to its ability.
var Skills = map[string]string{
	"acrobatics": "dex", "animal_handling": "wis", "arcana": "int", "athletics": "str",
	"deception": "cha", "history": "int", "insight": "wis", "intimidation": "cha",
	"investigation": "int", "medicine": "wis", "nature": "int", "perception": "wis",
	"performance": "cha", "persuasion": "cha", "religion": "int", "sleight_of_hand": "dex",
	"stealth": "dex", "survival": "wis",
}

// Conditions a character or figure can have (D&D 5e plus concentration).
var Conditions = []string{
	"blinded", "charmed", "deafened", "exhaustion", "frightened", "grappled", "incapacitated",
	"invisible", "paralyzed", "petrified", "poisoned", "prone", "restrained", "stunned",
	"unconscious", "concentrating",
}

// Limits of a character sheet.
const (
	MaxNameRunes    = 40
	MaxShortRunes   = 40
	MaxNotesRunes   = 4000
	MaxAttacks      = 12
	MaxResources    = 12
	MaxResourceName = 32
	MaxHP           = 999
	MaxAC           = 40
)

// Attack is a weapon or spell attack of a character.
type Attack struct {
	ID string `json:"id"`
	// Name of the weapon or spell.
	Name string `json:"name"`
	// Bonus is the attack bonus (to hit).
	Bonus int `json:"bonus"`
	// Damage is dice notation ("1d8+3"); empty for attacks without damage.
	Damage string `json:"damage"`
	// Note holds the damage type or a short remark ("slashing").
	Note string `json:"note"`
}

// Resource is a limited use (spell slots, ki points, rages, ...).
type Resource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Current int    `json:"current"`
	Max     int    `json:"max"`
}

// DeathSaves counts the death saving throws of a dying character.
type DeathSaves struct {
	Successes int `json:"successes"`
	Failures  int `json:"failures"`
}

// Sheet is a D&D 5e character sheet.
type Sheet struct {
	Species    string         `json:"species"`
	Class      string         `json:"class"`
	Level      int            `json:"level"`
	Background string         `json:"background"`
	Alignment  string         `json:"alignment"`
	Abilities  map[string]int `json:"abilities"`
	// Saves lists the abilities with saving throw proficiency.
	Saves []string `json:"saves"`
	// Skills maps skills to 1 (proficient) or 2 (expertise).
	Skills          map[string]int `json:"skills"`
	ArmorClass      int            `json:"ac"`
	Speed           string         `json:"speed"`
	HPMax           int            `json:"hp_max"`
	HP              int            `json:"hp"`
	HPTemp          int            `json:"hp_temp"`
	HitDice         string         `json:"hit_dice"`
	InitiativeBonus int            `json:"initiative_bonus"`
	Inspiration     bool           `json:"inspiration"`
	DeathSaves      DeathSaves     `json:"death_saves"`
	Conditions      []string       `json:"conditions"`
	Attacks         []Attack       `json:"attacks"`
	Resources       []Resource     `json:"resources"`
	Notes           string         `json:"notes"`
	// Color is the colour of the character's token (#rrggbb).
	Color string `json:"color"`
}

// DefaultSheet is the sheet of a new character.
func DefaultSheet() Sheet {
	ab := map[string]int{}
	for _, a := range Abilities {
		ab[a] = 10
	}
	return Sheet{Level: 1, Abilities: ab, Saves: []string{}, Skills: map[string]int{}, ArmorClass: 10,
		HPMax: 10, HP: 10, Conditions: []string{}, Attacks: []Attack{}, Resources: []Resource{}, Color: "#8b5cf6"}
}

var (
	colorPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	idPattern    = regexp.MustCompile(`^[0-9a-f]{8}$`)
)

// newID returns a short random id for attacks, resources and figures.
func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// cleanText trims a text and checks its length; control characters are
// not allowed (newlines only where multiline is set).
func cleanText(s string, maxRunes int, multiline bool, field, msg string) (string, error) {
	s = strings.TrimSpace(strings.ToValidUTF8(s, "�"))
	if multiline {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	bad := strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t'))
	})
	if bad >= 0 || utf8.RuneCountInString(s) > maxRunes {
		return "", apperr.Invalid(field, msg)
	}
	return s, nil
}

// CleanName checks a character or figure name.
func CleanName(name string) (string, error) {
	n, err := cleanText(name, MaxNameRunes, false, "name", "Names have 1 to 40 characters.")
	if err == nil && n == "" {
		err = apperr.Invalid("name", "Names have 1 to 40 characters.")
	}
	return n, err
}

// CleanConditions keeps known conditions once, in the order of Conditions.
func CleanConditions(list []string) ([]string, error) {
	out := []string{}
	for _, c := range Conditions {
		if slices.Contains(list, c) {
			out = append(out, c)
		}
	}
	for _, c := range list {
		if !slices.Contains(Conditions, c) {
			return nil, apperr.Invalid("conditions", "Unknown condition.")
		}
	}
	return out, nil
}

// Validate checks and normalises a sheet.
func (s Sheet) Validate() (Sheet, error) {
	var err error
	short := func(v *string, field string) {
		if err != nil {
			return
		}
		*v, err = cleanText(*v, MaxShortRunes, false, field, "Use at most 40 characters.")
	}
	short(&s.Species, "sheet.species")
	short(&s.Class, "sheet.class")
	short(&s.Background, "sheet.background")
	short(&s.Alignment, "sheet.alignment")
	short(&s.Speed, "sheet.speed")
	short(&s.HitDice, "sheet.hit_dice")
	if err != nil {
		return s, err
	}
	if s.Notes, err = cleanText(s.Notes, MaxNotesRunes, true, "sheet.notes", "Notes have at most 4000 characters."); err != nil {
		return s, err
	}
	if s.Level < 1 || s.Level > 20 {
		return s, apperr.Invalid("sheet.level", "The level is between 1 and 20.")
	}
	ab := map[string]int{}
	for _, a := range Abilities {
		v, ok := s.Abilities[a]
		if !ok {
			v = 10
		}
		if v < 1 || v > 30 {
			return s, apperr.Invalid("sheet.abilities", "Ability scores are between 1 and 30.")
		}
		ab[a] = v
	}
	for k := range s.Abilities {
		if !slices.Contains(Abilities, k) {
			return s, apperr.Invalid("sheet.abilities", "Unknown ability.")
		}
	}
	s.Abilities = ab
	saves := []string{}
	for _, a := range Abilities {
		if slices.Contains(s.Saves, a) {
			saves = append(saves, a)
		}
	}
	if len(saves) != len(slices.Compact(slices.Sorted(slices.Values(s.Saves)))) {
		return s, apperr.Invalid("sheet.saves", "Unknown saving throw.")
	}
	s.Saves = saves
	skills := map[string]int{}
	for k, v := range s.Skills {
		if _, ok := Skills[k]; !ok {
			return s, apperr.Invalid("sheet.skills", "Unknown skill.")
		}
		if v < 0 || v > 2 {
			return s, apperr.Invalid("sheet.skills", "Skills are untrained, proficient or expertise.")
		}
		if v > 0 {
			skills[k] = v
		}
	}
	s.Skills = skills
	if s.ArmorClass < 0 || s.ArmorClass > MaxAC {
		return s, apperr.Invalid("sheet.ac", "Armor class is between 0 and 40.")
	}
	if s.HPMax < 1 || s.HPMax > MaxHP {
		return s, apperr.Invalid("sheet.hp_max", "Maximum hit points are between 1 and 999.")
	}
	s.HP = min(max(s.HP, 0), s.HPMax)
	if s.HPTemp < 0 || s.HPTemp > MaxHP {
		return s, apperr.Invalid("sheet.hp_temp", "Temporary hit points are between 0 and 999.")
	}
	if s.InitiativeBonus < -10 || s.InitiativeBonus > 20 {
		return s, apperr.Invalid("sheet.initiative_bonus", "The initiative bonus is between -10 and 20.")
	}
	if s.DeathSaves.Successes < 0 || s.DeathSaves.Successes > 3 || s.DeathSaves.Failures < 0 || s.DeathSaves.Failures > 3 {
		return s, apperr.Invalid("sheet.death_saves", "Death saves count from 0 to 3.")
	}
	if s.Conditions, err = CleanConditions(s.Conditions); err != nil {
		return s, err
	}
	if len(s.Attacks) > MaxAttacks {
		return s, apperr.Invalid("sheet.attacks", "A character has at most 12 attacks.")
	}
	seen := map[string]bool{}
	for i := range s.Attacks {
		at := &s.Attacks[i]
		if !idPattern.MatchString(at.ID) || seen[at.ID] {
			at.ID = newID()
		}
		seen[at.ID] = true
		if at.Name, err = cleanText(at.Name, MaxShortRunes, false, "sheet.attacks", "Attack names have 1 to 40 characters."); err != nil || at.Name == "" {
			return s, apperr.Invalid("sheet.attacks", "Attack names have 1 to 40 characters.")
		}
		if at.Note, err = cleanText(at.Note, MaxShortRunes, false, "sheet.attacks", "Attack notes have at most 40 characters."); err != nil {
			return s, err
		}
		if at.Bonus < -20 || at.Bonus > 30 {
			return s, apperr.Invalid("sheet.attacks", "Attack bonuses are between -20 and 30.")
		}
		at.Damage = strings.TrimSpace(at.Damage)
		if at.Damage != "" {
			e, perr := ParseDice(at.Damage)
			if perr != nil || e.Repeat != 1 || !e.HasDice() {
				return s, apperr.Invalid("sheet.attacks", "Write damage as dice, e.g. 1d8+3.")
			}
			at.Damage = e.String()
		}
	}
	if len(s.Resources) > MaxResources {
		return s, apperr.Invalid("sheet.resources", "A character has at most 12 resources.")
	}
	for i := range s.Resources {
		r := &s.Resources[i]
		if !idPattern.MatchString(r.ID) || seen[r.ID] {
			r.ID = newID()
		}
		seen[r.ID] = true
		if r.Name, err = cleanText(r.Name, MaxResourceName, false, "sheet.resources", "Resource names have 1 to 32 characters."); err != nil || r.Name == "" {
			return s, apperr.Invalid("sheet.resources", "Resource names have 1 to 32 characters.")
		}
		if r.Max < 0 || r.Max > 999 {
			return s, apperr.Invalid("sheet.resources", "Resources have at most 999 uses.")
		}
		r.Current = min(max(r.Current, 0), r.Max)
	}
	s.Color = strings.ToLower(strings.TrimSpace(s.Color))
	if !colorPattern.MatchString(s.Color) {
		return s, apperr.Invalid("sheet.color", "Colours are written as #rrggbb.")
	}
	return s, nil
}

// Modifier returns the modifier of an ability score.
func Modifier(score int) int {
	// Floor division: 9 → -1, 8 → -1, 7 → -2.
	d := score - 10
	if d < 0 {
		return (d - 1) / 2
	}
	return d / 2
}

// Proficiency returns the proficiency bonus of a level.
func Proficiency(level int) int { return 2 + (max(level, 1)-1)/4 }

// InitiativeModifier is the initiative bonus of the character.
func (s Sheet) InitiativeModifier() int { return Modifier(s.Abilities["dex"]) + s.InitiativeBonus }

// SaveModifier is the saving throw bonus of an ability.
func (s Sheet) SaveModifier(ability string) int {
	m := Modifier(s.Abilities[ability])
	if slices.Contains(s.Saves, ability) {
		m += Proficiency(s.Level)
	}
	return m
}

// SkillModifier is the bonus of a skill check.
func (s Sheet) SkillModifier(skill string) int {
	return Modifier(s.Abilities[Skills[skill]]) + s.Skills[skill]*Proficiency(s.Level)
}

// ErrUnknownCheck is returned for check keys that do not exist.
var ErrUnknownCheck = apperr.Invalid("check", "This check does not exist.")

// Check is a roll made from a character sheet.
type Check struct {
	// Key is "ability:<ability>", "save:<ability>", "skill:<skill>",
	// "initiative", "death" or "attack:<attack id>".
	Key string
	// Mode is "adv", "dis" or "" (d20 rolls).
	Mode string
}

// CheckRoll is what a check rolls.
type CheckRoll struct {
	// Kind is "check", "save", "skill", "initiative", "death" or "attack".
	Kind string
	// Name is the ability, skill or attack name.
	Name  string
	Roll  Expression
	Bonus int
	// Damage is the attack's damage (attacks with damage only).
	Damage *Expression
}

// Resolve turns a check into the expression to roll.
func (s Sheet) Resolve(c Check) (CheckRoll, error) {
	kind, arg, _ := strings.Cut(c.Key, ":")
	base := d20(c.Mode)
	switch kind {
	case "ability":
		if !slices.Contains(Abilities, arg) {
			return CheckRoll{}, ErrUnknownCheck
		}
		m := Modifier(s.Abilities[arg])
		return CheckRoll{Kind: "check", Name: arg, Roll: base.WithConstant(m), Bonus: m}, nil
	case "save":
		if !slices.Contains(Abilities, arg) {
			return CheckRoll{}, ErrUnknownCheck
		}
		m := s.SaveModifier(arg)
		return CheckRoll{Kind: "save", Name: arg, Roll: base.WithConstant(m), Bonus: m}, nil
	case "skill":
		if _, ok := Skills[arg]; !ok {
			return CheckRoll{}, ErrUnknownCheck
		}
		m := s.SkillModifier(arg)
		return CheckRoll{Kind: "skill", Name: arg, Roll: base.WithConstant(m), Bonus: m}, nil
	case "initiative":
		m := s.InitiativeModifier()
		return CheckRoll{Kind: "initiative", Roll: base.WithConstant(m), Bonus: m}, nil
	case "death":
		return CheckRoll{Kind: "death", Roll: base}, nil
	case "attack":
		for _, a := range s.Attacks {
			if a.ID != arg {
				continue
			}
			cr := CheckRoll{Kind: "attack", Name: a.Name, Roll: base.WithConstant(a.Bonus), Bonus: a.Bonus}
			if a.Damage != "" {
				if dmg, err := ParseDice(a.Damage); err == nil {
					cr.Damage = &dmg
				}
			}
			return cr, nil
		}
	}
	return CheckRoll{}, ErrUnknownCheck
}
