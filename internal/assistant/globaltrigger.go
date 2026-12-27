package assistant

import (
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"
)

// GlobalOwner stands where a trigger names its assistant, for one that
// belongs to none. ValidID refuses it, so no assistant ever carries it and
// whoever takes it for the id of one finds nobody.
const GlobalOwner = "global"

// Global reports whether this trigger belongs to no assistant: its reactions
// run as itself in a directory of its own, and their answers land in its
// history.
func (s Trigger) Global() bool { return s.Owner == GlobalOwner }

// word is what a refusal calls the trigger.
func (s Trigger) word() string {
	if s.Global() {
		return "global trigger"
	}
	return "trigger"
}

// actor is the id a reaction runs under, whose workspace it works in: the
// trigger's own where it is global, else its assistant's.
func (s Trigger) actor() string {
	if s.Global() {
		return s.ID
	}
	return s.Owner
}

// hears reports whether an event of that owner reaches this trigger. An
// assistant's hears its own and everybody's, a global one hears all.
func (s Trigger) hears(owner string) bool {
	return owner == "" || owner == s.Owner || s.Global()
}

// Label is what a trigger is called where one line names it.
func (s Trigger) Label() string {
	if s.Name != "" {
		return s.Name
	}
	return EventLabel(s.Source, s.Kind)
}

// ReactingFor is what the reaction that runs right now answers, empty while
// none does.
func (s Trigger) ReactingFor() string {
	if s.Turn == nil {
		return ""
	}
	return eventsHeadline(s.Turn.Events)
}

// answeredFor opens the note of a trigger whose last reaction left an answer.
const answeredFor = "Answered for "

// Answered reports whether the trigger's note says that its last reaction
// left an answer.
func (s Trigger) Answered() bool { return strings.HasPrefix(s.Note, answeredFor) }

// triggerOwner is the owner of the trigger a reaction belongs to, the store
// its trigger stands in.
func (r RunRecord) triggerOwner() string {
	if r.Global {
		return GlobalOwner
	}
	return r.Instance
}

// ModelCLI is the model of a global trigger that runs on its coder's own
// default. It is a pick like every other, so a default the cockpit holds never
// reaches a trigger that stands.
const ModelCLI = "cli"

// pick is what the trigger names of its own, as a turn is started with it.
func (s Trigger) pick() ModelPick {
	if s.Global() && s.Model == ModelCLI {
		return ModelPick{Effort: s.Effort}
	}
	return ModelPick{Model: s.Model, Effort: s.Effort}
}

// storedModel is a resolved model as a global trigger stores it.
func storedModel(model string) string {
	if model == "" {
		return ModelCLI
	}
	return model
}

// triggerCoder is the coder of that id, or the refusal that names the ones
// there are.
func (s *Service) triggerCoder(id string) (CoderInfo, error) {
	coders := s.coders.Available()
	if len(coders) == 0 {
		return CoderInfo{}, errors.New("No installed coder can run a global trigger right now.")
	}
	ids := make([]string, 0, len(coders))
	for _, co := range coders {
		if co.ID == id {
			return co, nil
		}
		ids = append(ids, co.ID)
	}
	return CoderInfo{}, fmt.Errorf("No coder %q can run a global trigger here. The coders are %s.", truncateRunes(oneLine(id), 40), strings.Join(ids, ", "))
}

// reactingAs is who a reaction of the trigger runs for: its assistant, or the
// trigger itself with nothing picked beside what stands on it.
func (s *Service) reactingAs(trigger Trigger) (Summary, error) {
	if !trigger.Global() {
		c, err := s.Get(trigger.Owner)
		return c.Summary, err
	}
	_, err := s.triggerCoder(trigger.CoderID)
	return Summary{ID: trigger.ID, Title: trigger.Label(), CoderID: trigger.CoderID}, err
}

// GlobalPick is what the triggers of a new assistant on that coder would run
// on right now, which the form of a global trigger starts on. A coder that is
// not there answers the first one. The effort is what comes with that model.
func (s *Service) GlobalPick(coderID string) (coder string, pick ModelPick) {
	coders := s.coders.Available()
	if len(coders) == 0 {
		return "", ModelPick{}
	}
	co := coders[0]
	if i := slices.IndexFunc(coders, func(c CoderInfo) bool { return c.ID == coderID }); i >= 0 {
		co = coders[i]
	}
	as, defaults := newSummary("", "", co, time.Time{}), co.ModelDefaults()
	return co.ID, ModelPick{
		Model:  storedModel(DefaultModelFor(RunReaction, as, defaults)),
		Effort: DefaultEffortFor(RunReaction, as, defaults),
	}
}

// CallerPick is the coder and the model a global trigger takes over from who
// makes it: those of a reacting global trigger, or an assistant's coder with
// the model its triggers run on right now. A coder that by starts takes over
// the coder alone. Both are empty for anybody else.
func (r *Reactor) CallerPick(by string) (coder, model string) {
	if trigger, ok := r.Global(by); ok {
		return trigger.CoderID, trigger.Model
	}
	c, err := r.service.Get(by)
	if err != nil {
		return "", ""
	}
	co, _ := r.service.coder(c.CoderID)
	return c.CoderID, storedModel(DefaultModelFor(RunReaction, c.Summary, co.ModelDefaults()))
}

// pickGlobal completes the coder and the model of a global trigger's spec from
// the ones it runs on where the spec names none, and refuses a spec that would
// leave it without either.
func (s *Service) pickGlobal(spec *TriggerSpec, coder, model string) error {
	if !spec.CoderSet {
		spec.CoderID, spec.CoderSet = coder, true
	}
	spec.CoderID = strings.TrimSpace(spec.CoderID)
	if spec.CoderID == "" {
		return errors.New("A global trigger needs a coder.")
	}
	if spec.CoderID != coder {
		if _, err := s.triggerCoder(spec.CoderID); err != nil {
			return err
		}
	}
	if !spec.ModelSet {
		if coder != "" && spec.CoderID != coder {
			return fmt.Errorf("Another coder needs --model with it, model-list %s names the models it takes.", spec.CoderID)
		}
		spec.Model, spec.ModelSet = model, true
	}
	if strings.TrimSpace(spec.Model) == "" {
		return errors.New("A global trigger needs a model, " + ModelCLI + " is the CLI's own default.")
	}
	return nil
}

// StoreGlobalPicks writes a coder and a model onto the global triggers of a
// build that stored them only where somebody picked them, to what they ran on
// until now. newCoder names the coder a new assistant runs on. It runs once
// at the start, before anything fires. TODO(v2.0.0)
func (r *Reactor) StoreGlobalPicks(newCoder func([]CoderInfo) string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	coders := r.service.coders.Available()
	if len(coders) == 0 {
		return
	}
	for _, trigger := range r.ListGlobal() {
		if trigger.CoderID != "" && trigger.Model != "" {
			continue
		}
		id := trigger.CoderID
		if id == "" {
			id = newCoder(coders)
		}
		coder, pick := r.service.GlobalPick(id)
		if trigger.CoderID != "" && coder != trigger.CoderID {
			continue
		}
		r.triggers.Of(GlobalOwner).Update(trigger.ID, func(s *Trigger) bool {
			s.CoderID = coder
			if s.Model == "" {
				s.Model = pick.Model
				if s.Effort == "" {
					s.Effort = pick.Effort
				}
			}
			return true
		})
	}
}

// OnTriggerAnswer registers who rings for an entry of a global trigger's
// history. It hears the id of the entry too and tells by it whether it rang
// before. Runs outside every lock of this package.
func (s *Service) OnTriggerAnswer(fn func(trigger, answer string)) { s.onTriggerAnswer = fn }

// ListGlobal returns the global triggers in the user's order.
func (r *Reactor) ListGlobal() []Trigger { return r.triggers.Of(GlobalOwner).List() }

// ReorderGlobal puts the global triggers in the order of ids, see reordered.
func (r *Reactor) ReorderGlobal(ids []string) { r.triggers.Of(GlobalOwner).Reorder(ids) }

// Global is one global trigger by id, standing or spent. It is the one answer
// to whether an id names a global trigger: an assistant's trigger is none.
func (r *Reactor) Global(id string) (Trigger, bool) { return r.triggers.Of(GlobalOwner).Get(id) }

// History returns the answers and notes a global trigger keeps, the oldest
// first.
func (r *Reactor) History(id string) []Message { return r.history.list(id) }

// ReadHistory is History windowed the way Transcript windows a thread, and how
// many entries the history holds. The word is searched in what the reading
// shows of an entry, never in the trigger's name, which every answer carries.
func (r *Reactor) ReadHistory(id, contains string, entries, budget int) (shown []Message, dropped, total int) {
	kept := r.history.list(id)
	shown, dropped = window(kept, contains, entries, budget, func(m Message) []string {
		return []string{m.Content, m.Error, m.Occasion()}
	})
	return shown, dropped, len(kept)
}

// EnsureWorkdir makes the workspace of a global trigger if it is missing. An
// older version made it only for the first run. The reactor's lock keeps it
// apart from Remove, so it never brings back the directory of a deleted trigger.
func (r *Reactor) EnsureWorkdir(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.Global(id); !ok {
		return errors.New("No global trigger has that id.")
	}
	_, err := r.service.workdirs.TriggerWorkdir(id)
	return err
}

// globalGone reports a global trigger that is deleted for certain, which is
// what its directory goes on.
func (r *Reactor) globalGone(id string) bool { return r.triggers.Of(GlobalOwner).gone(id) }

// keepAnswer writes an answer of a global trigger into its history, the way
// pushReaction writes one into a thread. The reactor's lock keeps it apart
// from Remove, so an answer never brings a deleted trigger's directory back.
func (r *Reactor) keepAnswer(rec RunRecord, text string, state State, errText string) error {
	id := rec.Origin.Trigger
	msg := reactionMessage(rec, text, state, errText, r.service.now().UTC())
	r.mu.Lock()
	if r.globalGone(id) {
		r.mu.Unlock()
		return nil
	}
	_, _, err := r.history.add(id, msg)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	r.service.ringTrigger(id, msg.ID)
	return nil
}

func (s *Service) ringTrigger(id, entry string) {
	if s.onTriggerAnswer != nil {
		s.onTriggerAnswer(id, entry)
	}
}

// keepNote is recordNote for a global trigger: the note lands in its history.
// known is false where no global trigger has that id.
func (r *Reactor) keepNote(id string, msg Message, quiet bool) (standing Message, known bool) {
	r.mu.Lock()
	if _, ok := r.Global(id); !ok {
		r.mu.Unlock()
		return Message{}, false
	}
	standing, fresh, err := r.history.add(id, msg)
	r.mu.Unlock()
	if err != nil {
		log.Printf("assistant: a note of the trigger %s could not be kept: %v", id, err)
		return Message{}, true
	}
	if fresh {
		r.service.changed()
		if !quiet {
			r.service.ringTrigger(id, msg.ID)
		}
	}
	return standing, true
}

// dropGlobal takes away what a deleted global trigger leaves: a reaction that
// runs is killed and waited for, then its directory goes. It takes the
// service's lock, never the reactor's: the end of that reaction needs that
// one.
func (s *Service) dropGlobal(id string) {
	s.mu.Lock()
	var doomed []*activeRun
	for _, a := range s.running {
		if a.rec.Global && a.rec.Instance == id {
			doomed = append(doomed, a)
		}
	}
	s.mu.Unlock()
	for _, a := range doomed {
		s.kill(a)
		<-a.done
	}
	if err := os.RemoveAll(s.store.TriggerDir(id)); err != nil {
		log.Printf("assistant: remove the directory of trigger %s, a later start takes what is left: %v", id, err)
	}
}

// newSummary is the entry of a new assistant on that coder. The defaults of
// the Models tab are creation defaults, copied onto the chat, check and
// trigger model where one is set and left empty otherwise, the coder's start
// default for the chat and Same as chat for the other two, and the effort
// beside each the same way. They are read here once and never at run time.
func newSummary(id, title string, co CoderInfo, now time.Time) Summary {
	defaults := co.ModelDefaults()
	return Summary{
		ID:            id,
		Title:         title,
		CoderID:       co.ID,
		Model:         defaults.Chat,
		CheckModel:    defaults.Check,
		TriggerModel:  defaults.Trigger,
		Effort:        defaults.ChatEffort,
		CheckEffort:   defaults.CheckEffort,
		TriggerEffort: defaults.TriggerEffort,
		CreatedAt:     now,
		LastMessageAt: now,
	}
}
