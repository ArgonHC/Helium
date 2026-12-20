package penandpaper

import (
	"crypto/rand"
	"math/big"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/ArgonHC/Helium/server/internal/apperr"
)

// Dice notation understood by the roller (case and spaces are ignored):
//
//	expression := [repeat "x"] term {("+" | "-") term}
//	term       := dice | number | "adv" | "dis"
//	dice       := [count] "d" (sides | "%") {modifier}
//	modifier   := "!"                               explode on the highest face
//	            | ("kh" | "kl" | "dh" | "dl" | "k") [n]  keep or drop dice
//	            | ("r" | "ro") ["<"] n              reroll n (or up to n), "ro" once
//
// A lone number N means 1dN ("/roll 20"). "adv" and "dis" are 2d20kh1 and
// 2d20kl1. "6x4d6dl1" rolls 4d6dl1 six times.

// Limits of a roll.
const (
	MaxRepeat       = 10
	MaxTerms        = 20
	MaxDicePerTerm  = 100
	MaxDiceTotal    = 200
	MaxSides        = 1000
	MaxConstant     = 10000
	MaxNotationLen  = 100
	maxRerollsTotal = 100
)

// Errors of the dice notation.
var (
	ErrDiceSyntax = &apperr.Error{Status: 422, Code: "dice_syntax",
		Message: "This is not a valid dice roll. Examples: 20, 2d6+3, 4d6dl1, adv+5, 6x4d6kh3."}
	ErrDiceLimit = &apperr.Error{Status: 422, Code: "dice_limit",
		Message: "A roll has at most 100 dice per term, 200 dice, 20 terms, 2 to 1000 sides and 10 repeats."}
)

var (
	spaceAroundOp    = regexp.MustCompile(`\s*([+-])\s*`)
	spaceAfterRepeat = regexp.MustCompile(`^(\d+x)\s+`)
)

func syntaxError(detail string) error {
	return &apperr.Error{Status: ErrDiceSyntax.Status, Code: ErrDiceSyntax.Code, Message: ErrDiceSyntax.Message + " " + detail}
}

// term is one parsed term of an expression.
type term struct {
	sign     int
	constant int // number terms (sides == 0)
	count    int
	sides    int
	explode  bool
	keep     string // "kh", "kl", "dh", "dl" or ""
	keepN    int
	reroll   string // "r", "ro" or ""
	rerollLE bool   // "<": reroll values up to rerollN
	rerollN  int
}

// Expression is a parsed dice expression.
type Expression struct {
	Repeat int
	terms  []term
}

func (t term) notation() string {
	if t.sides == 0 {
		return strconv.Itoa(t.constant)
	}
	var b strings.Builder
	b.WriteString(strconv.Itoa(t.count))
	b.WriteString("d")
	b.WriteString(strconv.Itoa(t.sides))
	if t.explode {
		b.WriteString("!")
	}
	if t.reroll != "" {
		b.WriteString(t.reroll)
		if t.rerollLE {
			b.WriteString("<")
		}
		b.WriteString(strconv.Itoa(t.rerollN))
	}
	if t.keep != "" {
		b.WriteString(t.keep)
		b.WriteString(strconv.Itoa(t.keepN))
	}
	return b.String()
}

// String returns the normalised notation without the repeat.
func (e Expression) String() string {
	var b strings.Builder
	for i, t := range e.terms {
		switch {
		case t.sign < 0:
			b.WriteString("-")
		case i > 0:
			b.WriteString("+")
		}
		b.WriteString(t.notation())
	}
	return b.String()
}

// Dice returns the number of dice rolled (without rerolls and explosions).
func (e Expression) Dice() int {
	n := 0
	for _, t := range e.terms {
		n += t.count
	}
	return n * max(e.Repeat, 1)
}

// HasDice reports whether the expression rolls at least one die.
func (e Expression) HasDice() bool {
	return slices.ContainsFunc(e.terms, func(t term) bool { return t.sides > 0 })
}

// Plus appends the terms of another expression (situational bonuses).
func (e Expression) Plus(o Expression) Expression {
	e.terms = append(slices.Clone(e.terms), o.terms...)
	return e
}

// WithConstant appends a number (a modifier; 0 adds nothing).
func (e Expression) WithConstant(n int) Expression {
	if n == 0 {
		return e
	}
	sign := 1
	if n < 0 {
		sign, n = -1, -n
	}
	e.terms = append(slices.Clone(e.terms), term{sign: sign, constant: n})
	return e
}

// DoubledDice returns the expression with twice as many dice in every dice
// term (critical hit damage in D&D 5e).
func (e Expression) DoubledDice() Expression {
	out := Expression{Repeat: e.Repeat, terms: slices.Clone(e.terms)}
	for i := range out.terms {
		t := &out.terms[i]
		if t.sides == 0 {
			continue
		}
		t.count = min(t.count*2, MaxDicePerTerm)
		if t.keep != "" {
			// Keep and drop counts scale with the dice.
			t.keepN = min(t.keepN*2, t.count)
		}
	}
	return out
}

// d20 is the expression for a d20 check with advantage ("adv"),
// disadvantage ("dis") or neither.
func d20(mode string) Expression {
	switch mode {
	case "adv":
		return Expression{Repeat: 1, terms: []term{{sign: 1, count: 2, sides: 20, keep: "kh", keepN: 1}}}
	case "dis":
		return Expression{Repeat: 1, terms: []term{{sign: 1, count: 2, sides: 20, keep: "kl", keepN: 1}}}
	}
	return Expression{Repeat: 1, terms: []term{{sign: 1, count: 1, sides: 20}}}
}

// ParseDice parses dice notation.
func ParseDice(input string) (Expression, error) {
	// Spaces are allowed around + and - and after a repeat ("6x 4d6");
	// anywhere else they end the notation ("1d20 5" is not "1d205").
	s := strings.ToLower(strings.TrimSpace(input))
	s = spaceAroundOp.ReplaceAllString(s, "$1")
	s = spaceAfterRepeat.ReplaceAllString(s, "$1")
	if strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return Expression{}, syntaxError("Join terms with + or -.")
	}
	if s == "" {
		return Expression{}, ErrDiceSyntax
	}
	if len(s) > MaxNotationLen {
		return Expression{}, ErrDiceLimit
	}
	p := &parser{s: s}
	e := Expression{Repeat: 1}
	// Repeat prefix: digits followed by "x".
	if n, ok := p.peekRepeat(); ok {
		if n < 1 || n > MaxRepeat {
			return Expression{}, ErrDiceLimit
		}
		e.Repeat = n
	}
	for {
		sign := 1
		if len(e.terms) > 0 {
			switch p.next() {
			case '+':
			case '-':
				sign = -1
			default:
				return Expression{}, syntaxError("Join terms with + or -.")
			}
		} else if p.peek() == '-' {
			p.pos++
			sign = -1
		} else if p.peek() == '+' {
			p.pos++
		}
		t, err := p.term()
		if err != nil {
			return Expression{}, err
		}
		t.sign = sign
		e.terms = append(e.terms, t)
		if len(e.terms) > MaxTerms {
			return Expression{}, ErrDiceLimit
		}
		if p.done() {
			break
		}
	}
	// A lone number means one die with that many sides.
	if len(e.terms) == 1 && e.terms[0].sides == 0 && e.terms[0].sign > 0 {
		n := e.terms[0].constant
		if n < 2 || n > MaxSides {
			return Expression{}, ErrDiceLimit
		}
		e.terms[0] = term{sign: 1, count: 1, sides: n}
	}
	total := 0
	for _, t := range e.terms {
		total += t.count
	}
	if total*e.Repeat > MaxDiceTotal {
		return Expression{}, ErrDiceLimit
	}
	return e, nil
}

type parser struct {
	s   string
	pos int
}

func (p *parser) done() bool { return p.pos >= len(p.s) }

func (p *parser) peek() byte {
	if p.done() {
		return 0
	}
	return p.s[p.pos]
}

func (p *parser) next() byte {
	c := p.peek()
	if c != 0 {
		p.pos++
	}
	return c
}

func (p *parser) has(prefix string) bool { return strings.HasPrefix(p.s[p.pos:], prefix) }

// number reads digits; ok is false without any.
func (p *parser) number() (int, bool, error) {
	start := p.pos
	for !p.done() && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == start {
		return 0, false, nil
	}
	if p.pos-start > 6 {
		return 0, true, ErrDiceLimit
	}
	n, _ := strconv.Atoi(p.s[start:p.pos])
	return n, true, nil
}

func (p *parser) peekRepeat() (int, bool) {
	i := p.pos
	for i < len(p.s) && p.s[i] >= '0' && p.s[i] <= '9' {
		i++
	}
	if i == p.pos || i >= len(p.s) || p.s[i] != 'x' || i-p.pos > 4 {
		return 0, false
	}
	n, _ := strconv.Atoi(p.s[p.pos:i])
	p.pos = i + 1
	return n, true
}

func (p *parser) term() (term, error) {
	switch {
	case p.has("adv"):
		p.pos += 3
		return term{count: 2, sides: 20, keep: "kh", keepN: 1}, nil
	case p.has("dis"):
		p.pos += 3
		return term{count: 2, sides: 20, keep: "kl", keepN: 1}, nil
	}
	n, hasCount, err := p.number()
	if err != nil {
		return term{}, err
	}
	if p.peek() != 'd' {
		if !hasCount {
			return term{}, syntaxError("Expected a number or dice such as 2d6.")
		}
		if n > MaxConstant {
			return term{}, ErrDiceLimit
		}
		return term{constant: n}, nil
	}
	p.pos++ // "d"
	t := term{count: 1}
	if hasCount {
		t.count = n
	}
	if t.count < 1 || t.count > MaxDicePerTerm {
		return term{}, ErrDiceLimit
	}
	if p.peek() == '%' {
		p.pos++
		t.sides = 100
	} else {
		sides, ok, err := p.number()
		if err != nil {
			return term{}, err
		}
		if !ok {
			return term{}, syntaxError("Give the number of sides, e.g. d20.")
		}
		t.sides = sides
	}
	if t.sides < 2 || t.sides > MaxSides {
		return term{}, ErrDiceLimit
	}
	for !p.done() && p.peek() != '+' && p.peek() != '-' {
		if err := p.modifier(&t); err != nil {
			return term{}, err
		}
	}
	if t.explode && t.keep != "" {
		return term{}, syntaxError("Exploding dice cannot be combined with keep or drop.")
	}
	return t, nil
}

func (p *parser) modifier(t *term) error {
	switch {
	case p.peek() == '!':
		p.pos++
		if t.explode {
			return syntaxError("Use ! once per term.")
		}
		t.explode = true
		return nil
	case p.has("kh"), p.has("kl"), p.has("dh"), p.has("dl"), p.peek() == 'k':
		if t.keep != "" {
			return syntaxError("Keep or drop dice once per term.")
		}
		kind := "kh"
		if p.has("kh") || p.has("kl") || p.has("dh") || p.has("dl") {
			kind = p.s[p.pos : p.pos+2]
			p.pos += 2
		} else {
			p.pos++
		}
		n, ok, err := p.number()
		if err != nil {
			return err
		}
		if !ok {
			n = 1
		}
		if n < 1 || n > t.count || (kind[0] == 'd' && n >= t.count) {
			return syntaxError("Keep at most as many dice as you roll, and drop fewer.")
		}
		t.keep, t.keepN = kind, n
		return nil
	case p.peek() == 'r':
		if t.reroll != "" {
			return syntaxError("Reroll dice once per term.")
		}
		p.pos++
		t.reroll = "r"
		if p.peek() == 'o' {
			p.pos++
			t.reroll = "ro"
		}
		if p.peek() == '<' {
			p.pos++
			t.rerollLE = true
		}
		n, ok, err := p.number()
		if err != nil {
			return err
		}
		if !ok || n < 1 || n >= t.sides {
			return syntaxError("Reroll a value between 1 and one less than the sides, e.g. 2d6r<2.")
		}
		t.rerollN = n
		return nil
	}
	return syntaxError("Unknown modifier after the dice.")
}

// ---------------------------------------------------------------------------
// Rolling
// ---------------------------------------------------------------------------

// Die is one rolled die.
type Die struct {
	Value int `json:"value"`
	// Dropped dice do not count (keep and drop).
	Dropped bool `json:"dropped,omitempty"`
	// Rerolled dice were replaced by the die after them.
	Rerolled bool `json:"rerolled,omitempty"`
	// Exploded dice showed the highest face and added the die after them.
	Exploded bool `json:"exploded,omitempty"`
}

// TermResult is a rolled term.
type TermResult struct {
	Sign     int    `json:"sign"`
	Notation string `json:"notation"`
	// Sides is 0 for numbers.
	Sides int   `json:"sides,omitempty"`
	Dice  []Die `json:"dice,omitempty"`
	// Value is the sum of the counted dice, or the number.
	Value int `json:"value"`
}

// Result is a rolled expression.
type Result struct {
	Notation string       `json:"notation"`
	Terms    []TermResult `json:"terms"`
	Total    int          `json:"total"`
	// Natural is the kept die of the first d20 term that keeps one die
	// (critical successes and failures).
	Natural *int `json:"natural,omitempty"`
}

// Source returns a random number in [1, n].
type Source func(n int) int

// CryptoSource rolls with the operating system's random number generator.
func CryptoSource(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic("penandpaper: random source failed: " + err.Error())
	}
	return int(v.Int64()) + 1
}

// Roll rolls an expression once per repeat.
func (e Expression) Roll(src Source) []Result {
	out := make([]Result, 0, max(e.Repeat, 1))
	for range max(e.Repeat, 1) {
		out = append(out, e.rollOnce(src))
	}
	return out
}

func (e Expression) rollOnce(src Source) Result {
	r := Result{Notation: e.String(), Terms: make([]TermResult, 0, len(e.terms))}
	extra := maxRerollsTotal
	for _, t := range e.terms {
		tr := TermResult{Sign: t.sign, Notation: t.notation(), Sides: t.sides}
		if t.sides == 0 {
			tr.Value = t.constant
		} else {
			tr.Dice = t.roll(src, &extra)
			for _, d := range tr.Dice {
				if !d.Dropped && !d.Rerolled {
					tr.Value += d.Value
				}
			}
			if r.Natural == nil && t.sides == 20 && t.sign > 0 {
				kept := 0
				var last int
				for _, d := range tr.Dice {
					if !d.Dropped && !d.Rerolled {
						kept++
						last = d.Value
					}
				}
				if kept == 1 {
					r.Natural = &last
				}
			}
		}
		r.Total += t.sign * tr.Value
		r.Terms = append(r.Terms, tr)
	}
	return r
}

// roll rolls the dice of a term; extra limits rerolls and explosions over
// the whole expression.
func (t term) roll(src Source, extra *int) []Die {
	dice := make([]Die, 0, t.count)
	needsReroll := func(v int) bool {
		if t.reroll == "" {
			return false
		}
		if t.rerollLE {
			return v <= t.rerollN
		}
		return v == t.rerollN
	}
	for range t.count {
		v := src(t.sides)
		for rerolls := 0; needsReroll(v) && *extra > 0; rerolls++ {
			if t.reroll == "ro" && rerolls == 1 {
				break
			}
			dice = append(dice, Die{Value: v, Rerolled: true})
			*extra--
			v = src(t.sides)
		}
		dice = append(dice, Die{Value: v})
		for t.explode && v == t.sides && *extra > 0 {
			dice[len(dice)-1].Exploded = true
			*extra--
			v = src(t.sides)
			dice = append(dice, Die{Value: v})
		}
	}
	if t.keep != "" {
		// Indexes of the counted dice, lowest value first (stable).
		var idx []int
		for i, d := range dice {
			if !d.Rerolled {
				idx = append(idx, i)
			}
		}
		sort.SliceStable(idx, func(a, b int) bool { return dice[idx[a]].Value < dice[idx[b]].Value })
		var drop []int
		switch t.keep {
		case "kh":
			drop = idx[:len(idx)-t.keepN]
		case "kl":
			drop = idx[t.keepN:]
		case "dh":
			drop = idx[len(idx)-t.keepN:]
		case "dl":
			drop = idx[:t.keepN]
		}
		for _, i := range drop {
			dice[i].Dropped = true
		}
	}
	return dice
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

// SplitCommand splits "/roll" input into dice notation and a label: the
// longest run of leading words that parses as dice is the notation, the
// rest ("Stealth", "# fire damage") is the label.
func SplitCommand(input string) (Expression, string, error) {
	input = strings.TrimSpace(input)
	words := strings.Fields(input)
	if len(words) == 0 {
		return Expression{}, "", ErrDiceSyntax
	}
	var firstErr error
	for k := len(words); k >= 1; k-- {
		expr, err := ParseDice(strings.Join(words[:k], " "))
		if err != nil {
			if k == 1 {
				firstErr = err
			}
			continue
		}
		label := strings.TrimSpace(strings.Join(words[k:], " "))
		label = strings.TrimSpace(strings.TrimLeft(label, "#"))
		return expr, label, nil
	}
	// Labels joined to the notation with "#" ("1d20#stealth").
	if i := strings.IndexByte(words[0], '#'); i > 0 {
		expr, err := ParseDice(words[0][:i])
		if err == nil {
			label := strings.TrimSpace(words[0][i+1:] + " " + strings.Join(words[1:], " "))
			return expr, label, nil
		}
	}
	return Expression{}, "", firstErr
}
