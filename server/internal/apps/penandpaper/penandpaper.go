// Package penandpaper implements the Pen & Paper app for tabletop role
// playing games such as Dungeons & Dragons 5e: dice rolls in the chat
// (rolled by the server, so nobody can fake a result), secret rolls for the
// game master, character sheets, and a table per text channel with the
// figures of a scene, an initiative tracker and a battle map.
package penandpaper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ArgonHC/Helium/server/internal/apperr"
	"github.com/ArgonHC/Helium/server/internal/apps"
	"github.com/ArgonHC/Helium/server/internal/channels"
	"github.com/ArgonHC/Helium/server/internal/chat"
	"github.com/ArgonHC/Helium/server/internal/files"
	"github.com/ArgonHC/Helium/server/internal/ratelimit"
	"github.com/ArgonHC/Helium/server/internal/rbac"
	"github.com/ArgonHC/Helium/server/internal/store"
)

// ID is the app id.
const ID = "pen-and-paper"

// PermGM is the game master permission: run tables (figures of everyone,
// combat, battle map), see all secret rolls and edit every character.
const PermGM = "gm"

// Limits.
const (
	MinCharacters     = 1
	MaxCharacters     = 20
	defaultCharacters = 5
	MaxLabelRunes     = 60
	MaxMapBytes       = 25 << 20
	// SecretRollsKept is the number of secret rolls kept per channel.
	SecretRollsKept = 100
	secretRollsPage = 50
)

// Event types.
const (
	EventCharacters = "pnp.characters"
	EventTable      = "pnp.table"
	EventSecretRoll = "pnp.secret_roll"
)

// Errors returned to clients.
var (
	ErrCharacterLimit = apperr.Conflict("pnp_character_limit", "You have the maximum number of characters.")
	ErrNotText        = apperr.BadRequest("pnp_not_text_channel", "Tables exist in text channels only.")
	ErrSharedChannel  = apperr.BadRequest("pnp_shared_channel", "Tables are not available in channels shared by another server.")
	ErrFigureLimit    = apperr.Conflict("pnp_figure_limit", "A table has at most 50 figures.")
	ErrAlreadySeated  = apperr.Conflict("pnp_character_seated", "This character is at the table already.")
	ErrSecretOff      = apperr.Forbidden("pnp_secret_rolls_off", "Secret rolls are reserved for game masters on this server.")
	ErrSecretDM       = apperr.BadRequest("pnp_secret_dm", "Secret rolls are made in text channels.")
	ErrNoCombat       = apperr.Conflict("pnp_no_combat", "No combat is running at this table.")
	ErrNoMap          = apperr.Conflict("pnp_no_map", "This table has no battle map.")
	ErrMapImage       = apperr.Invalid("file", "Upload a JPEG, PNG, GIF or WebP image as the battle map.")
	ErrUnknownFigure  = apperr.NotFound("pnp_figure_unknown", "This figure is not at the table.")
	ErrUnknownChar    = apperr.NotFound("pnp_character_unknown", "This character does not exist.")
)

// Settings of the app.
type Settings struct {
	// MaxCharacters is the number of characters a member may create.
	MaxCharacters int `json:"max_characters"`
	// SecretRolls lets players roll secretly to the game masters; game
	// masters always can.
	SecretRolls bool `json:"secret_rolls"`
	// RevealNPCs shows players the hit points and armor class of figures
	// without a character; otherwise they see a health state.
	RevealNPCs bool `json:"reveal_npcs"`
}

// Defaults are the settings of a fresh installation.
func Defaults() Settings {
	return Settings{MaxCharacters: defaultCharacters, SecretRolls: true}
}

// Publisher is the part of the realtime hub the app needs.
type Publisher interface {
	PublishAll(typ string, data any)
	PublishUsers(userIDs []string, typ string, data any)
	PublishChannelVariants(channelID, typ string, pick func(channels.Subject) int, variants ...any)
}

// Service is the Pen & Paper app.
type Service struct {
	Store    *store.Store
	Apps     *apps.Manager
	Channels *channels.Service
	Chat     *chat.Service
	Files    *files.Service
	Limiter  *ratelimit.Limiter
	Log      *slog.Logger
	// Publisher is set once the realtime hub exists.
	Publisher Publisher
	// Source rolls dice (CryptoSource unless a test sets it).
	Source Source

	mu         sync.Mutex
	characters map[string]*Character
	tables     map[string]*Table
}

var _ apps.App = (*Service)(nil)

// Definition implements apps.App.
func (s *Service) Definition() apps.Definition {
	return apps.Definition{ID: ID, Version: "1.0.0", Permissions: []apps.Permission{
		{Key: PermGM, Seed: rbac.ManageMessages},
	}}
}

// DefaultSettings implements apps.App.
func (s *Service) DefaultSettings() json.RawMessage {
	b, _ := json.Marshal(Defaults())
	return b
}

// ValidateSettings implements apps.App.
func (s *Service) ValidateSettings(_ context.Context, _, next json.RawMessage) (json.RawMessage, error) {
	set := Defaults()
	if err := apps.Decode(next, &set); err != nil {
		return nil, err
	}
	if set.MaxCharacters < MinCharacters || set.MaxCharacters > MaxCharacters {
		return nil, apperr.Invalid("settings.max_characters", "Choose 1 to 20 characters per member.")
	}
	return json.Marshal(set)
}

func parse(raw json.RawMessage) Settings {
	set := Defaults()
	_ = json.Unmarshal(raw, &set)
	return set
}

// AdminSettings implements apps.App.
func (s *Service) AdminSettings(raw json.RawMessage) any { return parse(raw) }

// PublicSettings implements apps.App.
func (s *Service) PublicSettings(raw json.RawMessage) any { return parse(raw) }

// Purge implements apps.App: characters, tables, secret rolls and map
// images are deleted; dice roll messages stay in the chat.
func (s *Service) Purge(ctx context.Context, tx *store.Store) error {
	if err := tx.PurgePnP(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	s.characters, s.tables = map[string]*Character{}, map[string]*Table{}
	s.mu.Unlock()
	return nil
}

// Changed implements apps.App: tables are sent again, since the settings
// decide what players see.
func (s *Service) Changed(ctx context.Context) {
	if err := s.Load(ctx); err != nil {
		s.Log.Error("load pen & paper data", "error", err)
		return
	}
	if !s.Apps.Enabled(ID) {
		return
	}
	s.mu.Lock()
	ids := make([]string, 0, len(s.tables))
	for id := range s.tables {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.publishTable(id)
	}
}

// Load reads characters and tables into memory.
func (s *Service) Load(ctx context.Context) error {
	chars, err := s.Store.ListPnPCharacters(ctx)
	if err != nil {
		return err
	}
	tables, err := s.Store.ListPnPTables(ctx)
	if err != nil {
		return err
	}
	cm := make(map[string]*Character, len(chars))
	for _, c := range chars {
		cm[c.ID] = characterFrom(c)
	}
	tm := make(map[string]*Table, len(tables))
	for _, t := range tables {
		var tab Table
		if err := json.Unmarshal(t.State, &tab); err != nil {
			s.Log.Warn("ignoring unreadable pen & paper table", "channel", t.ChannelID, "error", err)
			continue
		}
		tm[t.ChannelID] = &tab
	}
	s.mu.Lock()
	s.characters, s.tables = cm, tm
	s.mu.Unlock()
	return nil
}

// settings returns the settings while the app is enabled.
func (s *Service) settings() (Settings, error) {
	raw, err := s.Apps.Settings(ID)
	if err != nil {
		return Settings{}, err
	}
	return parse(raw), nil
}

func (s *Service) gm(sub channels.Subject) bool { return s.Apps.Allowed(ID, PermGM, sub) }

func (s *Service) roll(e Expression) []Result {
	src := s.Source
	if src == nil {
		src = CryptoSource
	}
	return e.Roll(src)
}

// ---------------------------------------------------------------------------
// Characters
// ---------------------------------------------------------------------------

// Character is a member's character sheet.
type Character struct {
	ID        string    `json:"id"`
	OwnerID   string    `json:"owner_id"`
	Name      string    `json:"name"`
	Sheet     Sheet     `json:"sheet"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func characterFrom(c store.PnPCharacter) *Character {
	sheet := DefaultSheet()
	_ = json.Unmarshal(c.Sheet, &sheet)
	return &Character{ID: c.ID, OwnerID: c.OwnerID, Name: c.Name, Sheet: sheet, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

// Characters returns all characters of the server (every member may read
// them), oldest first.
func (s *Service) Characters(ctx context.Context) ([]Character, error) {
	if _, err := s.settings(); err != nil {
		return nil, err
	}
	list, err := s.Store.ListPnPCharacters(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Character, 0, len(list))
	for _, c := range list {
		out = append(out, *characterFrom(c))
	}
	return out, nil
}

// CharacterInput is a new or changed character.
type CharacterInput struct {
	Name  string `json:"name"`
	Sheet Sheet  `json:"sheet"`
}

func (in CharacterInput) clean() (string, json.RawMessage, Sheet, error) {
	name, err := CleanName(in.Name)
	if err != nil {
		return "", nil, Sheet{}, err
	}
	sheet, err := in.Sheet.Validate()
	if err != nil {
		return "", nil, Sheet{}, err
	}
	raw, err := json.Marshal(sheet)
	return name, raw, sheet, err
}

func (s *Service) canUse(sub channels.Subject) error {
	if sub.TimedOut() {
		return chat.ErrTimedOut
	}
	return nil
}

// CreateCharacter adds a character of the actor.
func (s *Service) CreateCharacter(ctx context.Context, actor channels.Subject, in CharacterInput) (*Character, error) {
	set, err := s.settings()
	if err != nil {
		return nil, err
	}
	if err := s.canUse(actor); err != nil {
		return nil, err
	}
	name, raw, _, err := in.clean()
	if err != nil {
		return nil, err
	}
	c, err := s.Store.CreatePnPCharacter(ctx, actor.UserID, name, raw, set.MaxCharacters)
	if errors.Is(err, store.ErrCharacterLimit) {
		return nil, ErrCharacterLimit
	}
	if err != nil {
		return nil, err
	}
	return s.characterChanged(c), nil
}

// character loads a character the actor may change (owner or game master).
func (s *Service) editable(ctx context.Context, actor channels.Subject, id string) (*store.PnPCharacter, error) {
	if _, err := s.settings(); err != nil {
		return nil, err
	}
	if err := s.canUse(actor); err != nil {
		return nil, err
	}
	c, err := s.Store.GetPnPCharacter(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnknownChar
	}
	if err != nil {
		return nil, err
	}
	if c.OwnerID != actor.UserID && !s.gm(actor) {
		return nil, apperr.ErrForbidden
	}
	return c, nil
}

// UpdateCharacter replaces the name and sheet of a character.
func (s *Service) UpdateCharacter(ctx context.Context, actor channels.Subject, id string, in CharacterInput) (*Character, error) {
	if _, err := s.editable(ctx, actor, id); err != nil {
		return nil, err
	}
	name, raw, _, err := in.clean()
	if err != nil {
		return nil, err
	}
	c, err := s.Store.UpdatePnPCharacter(ctx, id, name, raw)
	if err != nil {
		return nil, err
	}
	return s.characterChanged(c), nil
}

// VitalsInput changes the values of a character that change during play.
type VitalsInput struct {
	HP         *int           `json:"hp"`
	HPTemp     *int           `json:"hp_temp"`
	HPDelta    *int           `json:"hp_delta"`
	Conditions *[]string      `json:"conditions"`
	Resources  map[string]int `json:"resources"`
	DeathSaves *DeathSaves    `json:"death_saves"`
	// Inspiration toggles heroic inspiration.
	Inspiration *bool `json:"inspiration"`
}

func (v VitalsInput) apply(sheet *Sheet) {
	wasDown := sheet.HP <= 0
	if v.HP != nil {
		sheet.HP = *v.HP
	}
	if v.HPTemp != nil {
		sheet.HPTemp = *v.HPTemp
	}
	if v.HPDelta != nil {
		sheet.HP, sheet.HPTemp = ApplyHP(sheet.HP, sheet.HPTemp, sheet.HPMax, *v.HPDelta)
	}
	if v.Conditions != nil {
		sheet.Conditions = *v.Conditions
	}
	for id, cur := range v.Resources {
		for i := range sheet.Resources {
			if sheet.Resources[i].ID == id {
				sheet.Resources[i].Current = cur
			}
		}
	}
	if v.DeathSaves != nil {
		sheet.DeathSaves = *v.DeathSaves
	} else if wasDown && sheet.HP > 0 {
		// Regaining hit points ends dying: the death saves start over.
		sheet.DeathSaves = DeathSaves{}
	}
	if v.Inspiration != nil {
		sheet.Inspiration = *v.Inspiration
	}
}

// UpdateVitals changes hit points, conditions, resources, death saves or
// inspiration of a character (owner or game master).
func (s *Service) UpdateVitals(ctx context.Context, actor channels.Subject, id string, in VitalsInput) (*Character, error) {
	sc, err := s.editable(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	return s.updateVitals(ctx, sc, in)
}

func (s *Service) updateVitals(ctx context.Context, sc *store.PnPCharacter, in VitalsInput) (*Character, error) {
	c := characterFrom(*sc)
	sheet := c.Sheet
	in.apply(&sheet)
	sheet, err := sheet.Validate()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(sheet)
	if err != nil {
		return nil, err
	}
	updated, err := s.Store.UpdatePnPCharacter(ctx, sc.ID, sc.Name, raw)
	if err != nil {
		return nil, err
	}
	return s.characterChanged(updated), nil
}

// DeleteCharacter removes a character; it leaves every table.
func (s *Service) DeleteCharacter(ctx context.Context, actor channels.Subject, id string) (*Character, error) {
	sc, err := s.editable(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := s.Store.DeletePnPCharacter(ctx, id); err != nil {
		return nil, err
	}
	gone := characterFrom(*sc)
	s.mu.Lock()
	delete(s.characters, id)
	var changed []string
	for ch, t := range s.tables {
		for _, f := range t.Figures {
			if f.CharacterID != nil && *f.CharacterID == id {
				t.Remove(f.ID, s.bonusLocked)
				if err := s.saveLocked(ctx, ch, t); err != nil {
					s.Log.Error("save pen & paper table", "channel", ch, "error", err)
				}
				changed = append(changed, ch)
				break
			}
		}
	}
	s.mu.Unlock()
	if s.Publisher != nil {
		s.Publisher.PublishAll(EventCharacters, map[string]any{"deleted": id})
	}
	for _, ch := range changed {
		s.publishTable(ch)
	}
	return gone, nil
}

// characterChanged updates the cache and tells clients; tables with the
// character are sent again.
func (s *Service) characterChanged(sc *store.PnPCharacter) *Character {
	c := characterFrom(*sc)
	s.mu.Lock()
	s.characters[c.ID] = c
	var seated []string
	for ch, t := range s.tables {
		for _, f := range t.Figures {
			if f.CharacterID != nil && *f.CharacterID == c.ID {
				seated = append(seated, ch)
				break
			}
		}
	}
	s.mu.Unlock()
	if s.Publisher != nil {
		s.Publisher.PublishAll(EventCharacters, map[string]any{"character": c})
	}
	for _, ch := range seated {
		s.publishTable(ch)
	}
	return c
}

// ---------------------------------------------------------------------------
// Rolls
// ---------------------------------------------------------------------------

// RollInput is a dice roll.
type RollInput struct {
	Target store.Target
	// Input is dice notation followed by an optional label ("/roll"
	// input); Check rolls from a character sheet instead.
	Input       string
	Check       string
	CharacterID string
	// Mode is "adv", "dis" or "" for checks.
	Mode string
	// Extra is added to a check ("+1d4" for bless).
	Extra string
	// Label overrides the label of the input.
	Label     string
	Secret    bool
	ReplyToID *string
}

// CharacterRef names the character a roll was made for.
type CharacterRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RollData is the app data of a dice roll message (and of secret rolls).
type RollData struct {
	Type      string        `json:"type"`
	Notation  string        `json:"notation"`
	Label     string        `json:"label,omitempty"`
	Character *CharacterRef `json:"character,omitempty"`
	// Kind is "check", "save", "skill", "initiative", "death" or "attack"
	// for rolls from a sheet; Name is the ability, skill or attack.
	Kind    string   `json:"kind,omitempty"`
	Name    string   `json:"name,omitempty"`
	Mode    string   `json:"mode,omitempty"`
	Results []Result `json:"results"`
	// Damage of an attack; Crit marks a natural 20 (dice doubled).
	Damage []Result `json:"damage,omitempty"`
	Crit   bool     `json:"crit,omitempty"`
	Secret bool     `json:"secret,omitempty"`
}

// SecretRoll is a roll seen by the member and the game masters only.
type SecretRoll struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channel_id"`
	UserID    string    `json:"user_id"`
	Roll      RollData  `json:"roll"`
	CreatedAt time.Time `json:"created_at"`
}

// Roll rolls dice. Public rolls become a chat message of the actor;
// secret rolls are sent to the actor and the game masters.
func (s *Service) Roll(ctx context.Context, actor chat.Actor, in RollInput) (*chat.View, *SecretRoll, error) {
	set, err := s.settings()
	if err != nil {
		return nil, nil, err
	}
	if err := s.canUse(actor.Subject); err != nil {
		return nil, nil, err
	}
	data, err := s.buildRoll(ctx, actor.Subject, in)
	if err != nil {
		return nil, nil, err
	}
	if in.Secret {
		if in.Target.ChannelID == "" {
			return nil, nil, ErrSecretDM
		}
		if !set.SecretRolls && !s.gm(actor.Subject) {
			return nil, nil, ErrSecretOff
		}
		sr, err := s.secretRoll(ctx, actor, in.Target.ChannelID, data)
		return nil, sr, err
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, nil, err
	}
	v, err := s.Chat.Send(ctx, actor, chat.SendInput{Target: in.Target, Content: data.Text(), ReplyToID: in.ReplyToID,
		App: &chat.AppData{ID: ID, Data: raw}})
	return v, nil, err
}

func cleanLabel(label string) (string, error) {
	return cleanText(label, MaxLabelRunes, false, "label", "Labels have at most 60 characters.")
}

// buildRoll parses and rolls the input.
func (s *Service) buildRoll(ctx context.Context, actor channels.Subject, in RollInput) (RollData, error) {
	data := RollData{Type: "roll", Secret: in.Secret}
	label, err := cleanLabel(in.Label)
	if err != nil {
		return data, err
	}
	if in.Check == "" {
		expr, inputLabel, err := SplitCommand(in.Input)
		if err != nil {
			return data, err
		}
		if label == "" {
			if label, err = cleanLabel(inputLabel); err != nil {
				return data, err
			}
		}
		data.Notation, data.Label = expr.String(), label
		if expr.Repeat > 1 {
			data.Notation = strconv.Itoa(expr.Repeat) + "x" + data.Notation
		}
		data.Results = s.roll(expr)
		return data, nil
	}
	if in.Mode != "" && in.Mode != "adv" && in.Mode != "dis" {
		return data, apperr.Invalid("mode", "Roll normally, with advantage or with disadvantage.")
	}
	c, err := s.Store.GetPnPCharacter(ctx, in.CharacterID)
	if errors.Is(err, store.ErrNotFound) {
		return data, ErrUnknownChar
	}
	if err != nil {
		return data, err
	}
	if c.OwnerID != actor.UserID && !s.gm(actor) {
		return data, apperr.ErrForbidden
	}
	ch := characterFrom(*c)
	cr, err := ch.Sheet.Resolve(Check{Key: in.Check, Mode: in.Mode})
	if err != nil {
		return data, err
	}
	expr := cr.Roll
	if extra := strings.TrimSpace(in.Extra); extra != "" {
		e, err := ParseDice(extra)
		if err != nil {
			return data, err
		}
		if e.Repeat != 1 {
			return data, ErrDiceSyntax
		}
		expr = expr.Plus(e)
		if expr.Dice() > MaxDiceTotal || len(expr.terms) > MaxTerms {
			return data, ErrDiceLimit
		}
	}
	data.Character = &CharacterRef{ID: ch.ID, Name: ch.Name}
	data.Kind, data.Name, data.Mode, data.Label = cr.Kind, cr.Name, in.Mode, label
	data.Notation = expr.String()
	data.Results = s.roll(expr)
	if cr.Damage != nil {
		dmg := *cr.Damage
		if n := data.Results[0].Natural; n != nil && *n == 20 {
			data.Crit = true
			dmg = dmg.DoubledDice()
		}
		data.Damage = s.roll(dmg)
	}
	return data, nil
}

func (s *Service) secretRoll(ctx context.Context, actor chat.Actor, channelID string, data RollData) (*SecretRoll, error) {
	c, ok := s.Channels.Get(channelID)
	if !ok || !s.Channels.CanView(actor.Subject, channelID) {
		return nil, apperr.ErrNotFound
	}
	if c.Kind != store.ChannelText {
		return nil, ErrNotText
	}
	if !s.Channels.Permissions(actor.Subject, channelID).Has(rbac.SendMessages) {
		return nil, apperr.ErrForbidden
	}
	if s.Limiter != nil {
		if ok, retry, err := s.Limiter.Allow(ctx, "msg:"+actor.UserID, ratelimit.MessageSend); err == nil && !ok {
			return nil, apperr.RateLimited(retry)
		}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	stored, err := s.Store.AddPnPSecretRoll(ctx, channelID, actor.UserID, raw, SecretRollsKept)
	if err != nil {
		return nil, err
	}
	sr := secretFrom(*stored)
	if s.Publisher != nil {
		s.Publisher.PublishChannelVariants(channelID, EventSecretRoll, func(sub channels.Subject) int {
			if sub.UserID == actor.UserID || s.gm(sub) {
				return 0
			}
			return -1
		}, map[string]any{"roll": sr})
	}
	return &sr, nil
}

func secretFrom(r store.PnPSecretRoll) SecretRoll {
	sr := SecretRoll{ID: r.ID, ChannelID: r.ChannelID, UserID: r.UserID, CreatedAt: r.CreatedAt}
	_ = json.Unmarshal(r.Roll, &sr.Roll)
	return sr
}

// SecretRolls returns the newest secret rolls of a channel: game masters
// see all, others their own.
func (s *Service) SecretRolls(ctx context.Context, actor channels.Subject, channelID string) ([]SecretRoll, error) {
	if _, err := s.tableChannel(actor, channelID); err != nil {
		return nil, err
	}
	user := actor.UserID
	if s.gm(actor) {
		user = ""
	}
	list, err := s.Store.ListPnPSecretRolls(ctx, channelID, user, secretRollsPage)
	if err != nil {
		return nil, err
	}
	out := make([]SecretRoll, 0, len(list))
	for _, r := range list {
		out = append(out, secretFrom(r))
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Tables
// ---------------------------------------------------------------------------

// tableChannel checks that a member may see the table of a channel.
func (s *Service) tableChannel(actor channels.Subject, channelID string) (Settings, error) {
	set, err := s.settings()
	if err != nil {
		return set, err
	}
	c, ok := s.Channels.Get(channelID)
	if !ok || !s.Channels.CanView(actor, channelID) {
		return set, apperr.ErrNotFound
	}
	if c.Kind != store.ChannelText {
		return set, ErrNotText
	}
	if _, _, linked := s.Channels.Linked(channelID); linked {
		return set, ErrSharedChannel
	}
	return set, nil
}

// tableLimit limits changes of tables per member.
var tableLimit = ratelimit.Limit{Rate: 60, Period: 10 * time.Second, Burst: 30}

// player checks that a member may take part at a table: they see the
// channel, may write in it and are not timed out.
func (s *Service) player(ctx context.Context, actor channels.Subject, channelID string) (Settings, error) {
	set, err := s.tableChannel(actor, channelID)
	if err != nil {
		return set, err
	}
	if err := s.canUse(actor); err != nil {
		return set, err
	}
	if !s.Channels.Permissions(actor, channelID).Has(rbac.SendMessages) {
		return set, apperr.ErrForbidden
	}
	if s.Limiter != nil {
		if ok, retry, err := s.Limiter.Allow(ctx, "pnp:"+actor.UserID, tableLimit); err == nil && !ok {
			return set, apperr.RateLimited(retry)
		}
	}
	return set, nil
}

// bonusLocked is the initiative bonus of a figure (s.mu held).
func (s *Service) bonusLocked(f *Figure) int {
	if f.CharacterID != nil {
		if c := s.characters[*f.CharacterID]; c != nil {
			return c.Sheet.InitiativeModifier()
		}
		return 0
	}
	return f.InitBonus
}

// ownerLocked returns the member controlling a figure ("" for figures of
// the game master).
func (s *Service) ownerLocked(f *Figure) string {
	if f.CharacterID != nil {
		if c := s.characters[*f.CharacterID]; c != nil {
			return c.OwnerID
		}
	}
	return ""
}

func (s *Service) saveLocked(ctx context.Context, channelID string, t *Table) error {
	if t.empty() {
		delete(s.tables, channelID)
		return s.Store.DeletePnPTable(ctx, channelID)
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	var file *string
	if t.Map != nil {
		file = &t.Map.FileID
	}
	return s.Store.SavePnPTable(ctx, store.PnPTable{ChannelID: channelID, State: raw, MapFileID: file})
}

// mutate changes the table of a channel under the lock, stores it and
// sends it to everyone who sees the channel.
func (s *Service) mutate(ctx context.Context, channelID string, fn func(t *Table) error) error {
	s.mu.Lock()
	cur := s.tables[channelID]
	var t Table
	if cur != nil {
		// Work on a copy, so a failed change leaves the table as it was.
		raw, _ := json.Marshal(cur)
		_ = json.Unmarshal(raw, &t)
	}
	if err := fn(&t); err != nil {
		s.mu.Unlock()
		return err
	}
	if err := s.saveLocked(ctx, channelID, &t); err != nil {
		s.mu.Unlock()
		return err
	}
	if !t.empty() {
		s.tables[channelID] = &t
	}
	s.mu.Unlock()
	s.publishTable(channelID)
	return nil
}

// FigureView is a figure as a member sees it.
type FigureView struct {
	ID          string  `json:"id"`
	CharacterID *string `json:"character_id"`
	// OwnerID is the member playing the character (null for figures of
	// the game master).
	OwnerID *string `json:"owner_id"`
	Name    string  `json:"name"`
	// HP, HPMax, HPTemp and AC are null when hidden from the viewer.
	HP     *int `json:"hp"`
	HPMax  *int `json:"hp_max"`
	HPTemp *int `json:"hp_temp"`
	AC     *int `json:"ac"`
	// Health is "unhurt", "injured", "bloodied" or "down".
	Health     string    `json:"health"`
	InitBonus  int       `json:"init_bonus"`
	Initiative *int      `json:"initiative"`
	Conditions []string  `json:"conditions"`
	Color      string    `json:"color"`
	Hidden     bool      `json:"hidden"`
	Pos        *Position `json:"pos"`
	Size       int       `json:"size"`
}

// MapView is the battle map as members see it.
type MapView struct {
	URL      string `json:"url"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Grid     int    `json:"grid"`
	OffsetX  int    `json:"offset_x"`
	OffsetY  int    `json:"offset_y"`
	ShowGrid bool   `json:"show_grid"`
	Cols     int    `json:"cols"`
	Rows     int    `json:"rows"`
}

// TableView is a table as a member sees it: figures in initiative order.
type TableView struct {
	ChannelID string       `json:"channel_id"`
	Figures   []FigureView `json:"figures"`
	Combat    *Combat      `json:"combat"`
	Map       *MapView     `json:"map"`
}

// viewLocked builds the table view for game masters or players (s.mu held).
func (s *Service) viewLocked(channelID string, t *Table, gm bool, set Settings) TableView {
	v := TableView{ChannelID: channelID, Figures: []FigureView{}}
	if t == nil {
		return v
	}
	if t.Combat != nil {
		c := *t.Combat
		v.Combat = &c
	}
	if t.Map != nil {
		m := t.Map
		v.Map = &MapView{URL: s.Files.URL(m.FileID), Width: m.Width, Height: m.Height, Grid: m.Grid,
			OffsetX: m.OffsetX, OffsetY: m.OffsetY, ShowGrid: m.ShowGrid, Cols: m.Cols(), Rows: m.Rows()}
	}
	for _, f := range t.Order(s.bonusLocked) {
		if f.Hidden && !gm {
			continue
		}
		fv := FigureView{ID: f.ID, CharacterID: f.CharacterID, Initiative: f.Initiative, Hidden: f.Hidden,
			Pos: f.Pos, Size: max(f.Size, 1), InitBonus: s.bonusLocked(f)}
		var hp, hpMax, hpTemp, ac int
		reveal := true
		if f.CharacterID != nil {
			c := s.characters[*f.CharacterID]
			if c == nil {
				continue
			}
			owner := c.OwnerID
			fv.OwnerID = &owner
			fv.Name, fv.Color, fv.Conditions = c.Name, c.Sheet.Color, c.Sheet.Conditions
			hp, hpMax, hpTemp, ac = c.Sheet.HP, c.Sheet.HPMax, c.Sheet.HPTemp, c.Sheet.ArmorClass
		} else {
			fv.Name, fv.Color, fv.Conditions = f.Name, f.Color, f.Conditions
			hp, hpMax, hpTemp, ac = f.HP, f.HPMax, f.HPTemp, f.AC
			reveal = gm || set.RevealNPCs
		}
		if fv.Conditions == nil {
			fv.Conditions = []string{}
		}
		fv.Health = Health(hp, hpMax)
		if reveal {
			fv.HP, fv.HPMax, fv.HPTemp, fv.AC = &hp, &hpMax, &hpTemp, &ac
		}
		v.Figures = append(v.Figures, fv)
	}
	if v.Combat != nil && !gm && !slices.ContainsFunc(v.Figures, func(f FigureView) bool { return f.ID == v.Combat.Turn }) {
		// A hidden figure's turn: players see that it is nobody's of theirs.
		v.Combat.Turn = ""
	}
	return v
}

// Table returns the table of a channel as the actor sees it.
func (s *Service) Table(actor channels.Subject, channelID string) (TableView, error) {
	set, err := s.tableChannel(actor, channelID)
	if err != nil {
		return TableView{}, err
	}
	gm := s.gm(actor)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewLocked(channelID, s.tables[channelID], gm, set), nil
}

// publishTable sends a table to everyone who sees its channel.
func (s *Service) publishTable(channelID string) {
	if s.Publisher == nil {
		return
	}
	set, err := s.settings()
	if err != nil {
		return
	}
	s.mu.Lock()
	t := s.tables[channelID]
	gmView := s.viewLocked(channelID, t, true, set)
	playerView := s.viewLocked(channelID, t, false, set)
	s.mu.Unlock()
	s.Publisher.PublishChannelVariants(channelID, EventTable, func(sub channels.Subject) int {
		if s.gm(sub) {
			return 0
		}
		return 1
	}, map[string]any{"table": gmView}, map[string]any{"table": playerView})
}

// FigureInput adds a figure: a character (CharacterID) or a figure of the
// game master.
type FigureInput struct {
	CharacterID string   `json:"character_id"`
	Name        string   `json:"name"`
	HPMax       int      `json:"hp_max"`
	AC          int      `json:"ac"`
	InitBonus   int      `json:"init_bonus"`
	Color       string   `json:"color"`
	Hidden      bool     `json:"hidden"`
	Size        int      `json:"size"`
	Count       int      `json:"count"`
	Conditions  []string `json:"conditions"`
}

func validNPC(name string, hpMax, ac, initBonus int, color string, size int) (string, string, error) {
	name, err := CleanName(name)
	if err != nil {
		return "", "", err
	}
	if hpMax < 1 || hpMax > MaxHP {
		return "", "", apperr.Invalid("hp_max", "Maximum hit points are between 1 and 999.")
	}
	if ac < 0 || ac > MaxAC {
		return "", "", apperr.Invalid("ac", "Armor class is between 0 and 40.")
	}
	if initBonus < -10 || initBonus > 20 {
		return "", "", apperr.Invalid("init_bonus", "The initiative bonus is between -10 and 20.")
	}
	color = strings.ToLower(strings.TrimSpace(color))
	if !colorPattern.MatchString(color) {
		return "", "", apperr.Invalid("color", "Colours are written as #rrggbb.")
	}
	if size < 1 || size > MaxFigureSize {
		return "", "", apperr.Invalid("size", "Figures take 1 to 4 squares.")
	}
	return name, color, nil
}

// AddFigures seats a character (its owner or a game master) or adds
// figures of the game master; it returns the ids of the new figures.
func (s *Service) AddFigures(ctx context.Context, actor channels.Subject, channelID string, in FigureInput) ([]string, error) {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return nil, err
	}
	gm := s.gm(actor)
	var ids []string
	err := s.mutate(ctx, channelID, func(t *Table) error {
		if in.CharacterID != "" {
			c := s.characters[in.CharacterID]
			if c == nil {
				return ErrUnknownChar
			}
			if c.OwnerID != actor.UserID && !gm {
				return apperr.ErrForbidden
			}
			if slices.ContainsFunc(t.Figures, func(f Figure) bool { return f.CharacterID != nil && *f.CharacterID == c.ID }) {
				return ErrAlreadySeated
			}
			if len(t.Figures) >= MaxFigures {
				return ErrFigureLimit
			}
			id := c.ID
			f := Figure{ID: newID(), CharacterID: &id, Size: 1}
			t.Figures = append(t.Figures, f)
			ids = append(ids, f.ID)
			return nil
		}
		if !gm {
			return apperr.ErrForbidden
		}
		count := max(in.Count, 1)
		if count > MaxAddAtOnce {
			return apperr.Invalid("count", "Add at most 10 figures at once.")
		}
		name, color, err := validNPC(in.Name, in.HPMax, in.AC, in.InitBonus, in.Color, max(in.Size, 1))
		if err != nil {
			return err
		}
		conds, err := CleanConditions(in.Conditions)
		if err != nil {
			return err
		}
		if len(t.Figures)+count > MaxFigures {
			return ErrFigureLimit
		}
		for _, n := range t.NumberedNames(name, count) {
			f := Figure{ID: newID(), Name: n, HP: in.HPMax, HPMax: in.HPMax, AC: in.AC, InitBonus: in.InitBonus,
				Color: color, Hidden: in.Hidden, Size: max(in.Size, 1), Conditions: conds}
			t.Figures = append(t.Figures, f)
			ids = append(ids, f.ID)
		}
		return nil
	})
	return ids, err
}

// FigureUpdate changes a figure. Nil fields stay.
type FigureUpdate struct {
	Name            *string   `json:"name"`
	HP              *int      `json:"hp"`
	HPMax           *int      `json:"hp_max"`
	HPTemp          *int      `json:"hp_temp"`
	HPDelta         *int      `json:"hp_delta"`
	AC              *int      `json:"ac"`
	InitBonus       *int      `json:"init_bonus"`
	Color           *string   `json:"color"`
	Conditions      *[]string `json:"conditions"`
	Hidden          *bool     `json:"hidden"`
	Size            *int      `json:"size"`
	Initiative      *int      `json:"initiative"`
	ClearInitiative bool      `json:"clear_initiative"`
	Pos             *Position `json:"pos"`
	OffMap          bool      `json:"off_map"`
}

// UpdateFigure changes a figure. Players change their own characters'
// figures (hit points, conditions, initiative, place on the map); game
// masters change everything. Hit points and conditions of characters are
// stored on the character sheet.
func (s *Service) UpdateFigure(ctx context.Context, actor channels.Subject, channelID, figureID string, in FigureUpdate) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	gm := s.gm(actor)
	var vitals *VitalsInput
	var characterID string
	err := s.mutate(ctx, channelID, func(t *Table) error {
		f := t.figure(figureID)
		if f == nil || (f.Hidden && !gm) {
			return ErrUnknownFigure
		}
		own := f.CharacterID != nil && s.ownerLocked(f) == actor.UserID
		if !gm && !own {
			return apperr.ErrForbidden
		}
		if in.Hidden != nil {
			if !gm {
				return apperr.ErrForbidden
			}
			f.Hidden = *in.Hidden
		}
		if in.Size != nil {
			if *in.Size < 1 || *in.Size > MaxFigureSize {
				return apperr.Invalid("size", "Figures take 1 to 4 squares.")
			}
			f.Size = *in.Size
		}
		if in.ClearInitiative {
			if t.Combat != nil && t.Combat.Turn == f.ID {
				t.Advance(1, s.bonusLocked)
				if t.Combat.Turn == f.ID {
					t.Combat.Turn = ""
				}
			}
			f.Initiative = nil
		} else if in.Initiative != nil {
			if *in.Initiative < -20 || *in.Initiative > 60 {
				return apperr.Invalid("initiative", "Initiative is between -20 and 60.")
			}
			v := *in.Initiative
			f.Initiative = &v
		}
		if in.OffMap {
			f.Pos = nil
		} else if in.Pos != nil {
			if t.Map == nil {
				return ErrNoMap
			}
			if in.Pos.X < 0 || in.Pos.Y < 0 || in.Pos.X >= t.Map.Cols() || in.Pos.Y >= t.Map.Rows() {
				return apperr.Invalid("pos", "This square is not on the map.")
			}
			p := *in.Pos
			f.Pos = &p
		}
		if f.CharacterID != nil {
			if in.Name != nil || in.HPMax != nil || in.AC != nil || in.InitBonus != nil || in.Color != nil {
				return apperr.Invalid("character_id", "Change these values on the character sheet.")
			}
			if in.HP != nil || in.HPTemp != nil || in.HPDelta != nil || in.Conditions != nil {
				vitals = &VitalsInput{HP: in.HP, HPTemp: in.HPTemp, HPDelta: in.HPDelta, Conditions: in.Conditions}
				characterID = *f.CharacterID
			}
			return nil
		}
		name, hpMax, ac, bonus, color := f.Name, f.HPMax, f.AC, f.InitBonus, f.Color
		if in.Name != nil {
			name = *in.Name
		}
		if in.HPMax != nil {
			hpMax = *in.HPMax
		}
		if in.AC != nil {
			ac = *in.AC
		}
		if in.InitBonus != nil {
			bonus = *in.InitBonus
		}
		if in.Color != nil {
			color = *in.Color
		}
		name, color, err := validNPC(name, hpMax, ac, bonus, color, max(f.Size, 1))
		if err != nil {
			return err
		}
		f.Name, f.HPMax, f.AC, f.InitBonus, f.Color = name, hpMax, ac, bonus, color
		if in.HP != nil {
			f.HP = *in.HP
		}
		if in.HPTemp != nil {
			if *in.HPTemp < 0 || *in.HPTemp > MaxHP {
				return apperr.Invalid("hp_temp", "Temporary hit points are between 0 and 999.")
			}
			f.HPTemp = *in.HPTemp
		}
		if in.HPDelta != nil {
			f.HP, f.HPTemp = ApplyHP(f.HP, f.HPTemp, f.HPMax, *in.HPDelta)
		}
		f.HP = min(max(f.HP, 0), f.HPMax)
		if in.Conditions != nil {
			conds, err := CleanConditions(*in.Conditions)
			if err != nil {
				return err
			}
			f.Conditions = conds
		}
		return nil
	})
	if err != nil || vitals == nil {
		return err
	}
	sc, err := s.Store.GetPnPCharacter(ctx, characterID)
	if err != nil {
		return err
	}
	_, err = s.updateVitals(ctx, sc, *vitals)
	return err
}

// RemoveFigure takes a figure off the table (game masters, or the player
// of a character).
func (s *Service) RemoveFigure(ctx context.Context, actor channels.Subject, channelID, figureID string) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	gm := s.gm(actor)
	return s.mutate(ctx, channelID, func(t *Table) error {
		f := t.figure(figureID)
		if f == nil || (f.Hidden && !gm) {
			return ErrUnknownFigure
		}
		if !gm && (f.CharacterID == nil || s.ownerLocked(f) != actor.UserID) {
			return apperr.ErrForbidden
		}
		t.Remove(figureID, s.bonusLocked)
		return nil
	})
}

// rollInitiativeLocked rolls initiative for a figure.
func (s *Service) rollInitiativeLocked(f *Figure) {
	r := s.roll(d20("").WithConstant(s.bonusLocked(f)))
	v := r[0].Total
	f.Initiative = &v
}

// RollInitiative rolls initiative for the given figures, or for all
// figures without initiative that the actor controls when ids is empty.
func (s *Service) RollInitiative(ctx context.Context, actor channels.Subject, channelID string, ids []string) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	gm := s.gm(actor)
	return s.mutate(ctx, channelID, func(t *Table) error {
		for i := range t.Figures {
			f := &t.Figures[i]
			mine := gm || (f.CharacterID != nil && s.ownerLocked(f) == actor.UserID)
			if len(ids) > 0 {
				if !slices.Contains(ids, f.ID) {
					continue
				}
				if !mine || (f.Hidden && !gm) {
					return apperr.ErrForbidden
				}
			} else if !mine || f.Initiative != nil {
				continue
			}
			s.rollInitiativeLocked(f)
		}
		if t.Combat != nil && t.Combat.Turn == "" {
			t.Advance(1, s.bonusLocked)
		}
		return nil
	})
}

// Combat actions.
const (
	CombatStart    = "start"
	CombatNext     = "next"
	CombatPrevious = "previous"
	CombatEnd      = "end"
)

// Combat starts or ends a fight and moves the turns. Starting rolls
// initiative for every figure without one. The player whose figure has
// the turn may end it ("next").
func (s *Service) Combat(ctx context.Context, actor channels.Subject, channelID, action string) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	gm := s.gm(actor)
	return s.mutate(ctx, channelID, func(t *Table) error {
		switch action {
		case CombatStart:
			if !gm {
				return apperr.ErrForbidden
			}
			for i := range t.Figures {
				if t.Figures[i].Initiative == nil {
					s.rollInitiativeLocked(&t.Figures[i])
				}
			}
			t.Combat = &Combat{Round: 1}
			t.Advance(1, s.bonusLocked)
		case CombatNext:
			if t.Combat == nil {
				return ErrNoCombat
			}
			if !gm {
				f := t.figure(t.Combat.Turn)
				if f == nil || f.CharacterID == nil || s.ownerLocked(f) != actor.UserID {
					return apperr.ErrForbidden
				}
			}
			t.Advance(1, s.bonusLocked)
		case CombatPrevious:
			if !gm {
				return apperr.ErrForbidden
			}
			if t.Combat == nil {
				return ErrNoCombat
			}
			t.Advance(-1, s.bonusLocked)
		case CombatEnd:
			if !gm {
				return apperr.ErrForbidden
			}
			if t.Combat == nil {
				return ErrNoCombat
			}
			t.Combat = nil
			for i := range t.Figures {
				t.Figures[i].Initiative = nil
			}
		default:
			return apperr.Invalid("action", "Unknown combat action.")
		}
		return nil
	})
}

// SetMap uploads a battle map image (game masters). Figures keep their
// squares when they are still on the new map.
func (s *Service) SetMap(ctx context.Context, actor channels.Subject, channelID string, body io.Reader) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	if !s.gm(actor) {
		return apperr.ErrForbidden
	}
	data, err := io.ReadAll(io.LimitReader(body, MaxMapBytes+1))
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return files.ErrEmpty
	}
	if len(data) > MaxMapBytes {
		return files.ErrTooLarge
	}
	f, err := s.Files.Upload(ctx, files.UploadInput{UploaderID: &actor.UserID, Purpose: files.PurposePnPMap,
		Name: "map", Body: bytes.NewReader(data), SkipQuota: true, MaxBytes: MaxMapBytes})
	if errors.Is(err, files.ErrBadImage) {
		return ErrMapImage
	}
	if err != nil {
		return err
	}
	if f.Width == nil || f.Height == nil || !strings.HasPrefix(f.MimeType, "image/") {
		_ = s.Store.MarkFileDeleted(ctx, f.ID)
		return ErrMapImage
	}
	err = s.mutate(ctx, channelID, func(t *Table) error {
		m := &Map{FileID: f.ID, Width: *f.Width, Height: *f.Height, Grid: DefaultGrid, ShowGrid: true}
		if t.Map != nil {
			m.Grid, m.OffsetX, m.OffsetY, m.ShowGrid = t.Map.Grid, t.Map.OffsetX, t.Map.OffsetY, t.Map.ShowGrid
		}
		m.OffsetX, m.OffsetY = min(m.OffsetX, m.Grid-1), min(m.OffsetY, m.Grid-1)
		t.Map = m
		for i := range t.Figures {
			if p := t.Figures[i].Pos; p != nil && (p.X >= m.Cols() || p.Y >= m.Rows()) {
				t.Figures[i].Pos = nil
			}
		}
		return nil
	})
	if err != nil {
		_ = s.Store.MarkFileDeleted(ctx, f.ID)
	}
	return err
}

// MapUpdate changes the grid of the battle map.
type MapUpdate struct {
	Grid     *int  `json:"grid"`
	OffsetX  *int  `json:"offset_x"`
	OffsetY  *int  `json:"offset_y"`
	ShowGrid *bool `json:"show_grid"`
}

// UpdateMap changes the grid of the battle map (game masters).
func (s *Service) UpdateMap(ctx context.Context, actor channels.Subject, channelID string, in MapUpdate) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	if !s.gm(actor) {
		return apperr.ErrForbidden
	}
	return s.mutate(ctx, channelID, func(t *Table) error {
		if t.Map == nil {
			return ErrNoMap
		}
		m := *t.Map
		if in.Grid != nil {
			m.Grid = *in.Grid
		}
		if in.OffsetX != nil {
			m.OffsetX = *in.OffsetX
		}
		if in.OffsetY != nil {
			m.OffsetY = *in.OffsetY
		}
		if in.ShowGrid != nil {
			m.ShowGrid = *in.ShowGrid
		}
		if m.Grid < MinGrid || m.Grid > MaxGrid {
			return apperr.Invalid("grid", "Squares are 10 to 400 pixels wide.")
		}
		if m.OffsetX < 0 || m.OffsetY < 0 || m.OffsetX >= m.Grid || m.OffsetY >= m.Grid {
			return apperr.Invalid("offset", "The grid moves by less than one square.")
		}
		t.Map = &m
		for i := range t.Figures {
			if p := t.Figures[i].Pos; p != nil && (p.X >= m.Cols() || p.Y >= m.Rows()) {
				t.Figures[i].Pos = nil
			}
		}
		return nil
	})
}

// RemoveMap removes the battle map; figures leave the map.
func (s *Service) RemoveMap(ctx context.Context, actor channels.Subject, channelID string) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	if !s.gm(actor) {
		return apperr.ErrForbidden
	}
	return s.mutate(ctx, channelID, func(t *Table) error {
		if t.Map == nil {
			return ErrNoMap
		}
		t.Map = nil
		for i := range t.Figures {
			t.Figures[i].Pos = nil
		}
		return nil
	})
}

// ClearTable removes all figures, the combat and the map (game masters).
func (s *Service) ClearTable(ctx context.Context, actor channels.Subject, channelID string) error {
	if _, err := s.player(ctx, actor, channelID); err != nil {
		return err
	}
	if !s.gm(actor) {
		return apperr.ErrForbidden
	}
	return s.mutate(ctx, channelID, func(t *Table) error {
		*t = Table{}
		return nil
	})
}
