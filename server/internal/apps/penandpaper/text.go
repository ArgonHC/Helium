package penandpaper

import (
	"strconv"
	"strings"
)

// abilityNames are the English names of the abilities.
var abilityNames = map[string]string{
	"str": "Strength", "dex": "Dexterity", "con": "Constitution",
	"int": "Intelligence", "wis": "Wisdom", "cha": "Charisma",
}

// titleCase turns a key such as "sleight_of_hand" into "Sleight of Hand".
func titleCase(key string) string {
	words := strings.Split(key, "_")
	for i, w := range words {
		if w == "" {
			continue
		}
		if i > 0 && (w == "of" || w == "and") {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// What names the roll in plain English ("Stealth", "Dexterity save").
func (d RollData) What() string {
	switch d.Kind {
	case "check":
		return abilityNames[d.Name] + " check"
	case "save":
		return abilityNames[d.Name] + " save"
	case "skill":
		return titleCase(d.Name)
	case "initiative":
		return "Initiative"
	case "death":
		return "Death save"
	case "attack":
		return d.Name
	}
	return ""
}

// escape keeps user text from being read as Markdown.
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\\`*_~[]<>|#", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func resultText(r Result) string {
	text := "**" + strconv.Itoa(r.Total) + "**"
	if r.Natural != nil && (*r.Natural == 20 || *r.Natural == 1) {
		text += " (natural " + strconv.Itoa(*r.Natural) + ")"
	}
	return text
}

// Text is the plain text form of a roll: shown where the dice card is not
// (search, notifications, other servers), written as Markdown.
func (d RollData) Text() string {
	var b strings.Builder
	if d.Kind == "attack" {
		b.WriteString("⚔️ ")
	} else {
		b.WriteString("🎲 ")
	}
	var parts []string
	if d.Character != nil {
		parts = append(parts, escape(d.Character.Name))
	}
	if w := d.What(); w != "" {
		parts = append(parts, escape(w))
	}
	if d.Label != "" {
		parts = append(parts, escape(d.Label))
	}
	if len(parts) > 0 {
		b.WriteString(strings.Join(parts, ", "))
		b.WriteString(": ")
	}
	if d.Kind == "attack" {
		b.WriteString("attack ")
	}
	b.WriteString("`" + d.Notation + "`")
	switch d.Mode {
	case "adv":
		b.WriteString(" with advantage")
	case "dis":
		b.WriteString(" with disadvantage")
	}
	b.WriteString(" → ")
	totals := make([]string, 0, len(d.Results))
	for _, r := range d.Results {
		totals = append(totals, resultText(r))
	}
	b.WriteString(strings.Join(totals, ", "))
	if len(d.Damage) > 0 {
		if d.Crit {
			b.WriteString(", critical hit")
		}
		b.WriteString(", damage `" + d.Damage[0].Notation + "` → **" + strconv.Itoa(d.Damage[0].Total) + "**")
	}
	return b.String()
}
