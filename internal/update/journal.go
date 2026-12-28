package update

import (
	"encoding/json"
	"path/filepath"
	"time"

	"farms/internal/components"
)

// Phase is how far a switch has come. It is written before the step it names, so a power cut never leaves a riddle.
type Phase string

// Phases of a switch.
const (
	Ready    Phase = "ready"    // tried on a copy, nothing is changed
	Backup   Phase = "backup"   // the copy of the database is being made
	Trial    Phase = "trial"    // the new version works on that copy
	Save     Phase = "save"     // the old program is being put aside
	Close    Phase = "close"    // everything lies ready, the window has to close
	Swap     Phase = "swap"     // files are being replaced
	Verify   Phase = "verify"   // the new version runs and does no work yet
	Rollback Phase = "rollback" // the old pair is being put back
	Done     Phase = "done"
	Returned Phase = "returned" // the old pair works again
	Refused  Phase = "refused"  // stopped before the first change
)

// Active means the farm is in the hands of the switch.
func (p Phase) Active() bool {
	return p.touched() || p == Backup || p == Trial || p == Save || p == Close
}

// touched means the program or the database may already be the new one.
func (p Phase) touched() bool { return p == Swap || p == Verify || p == Rollback }

// Kinds of a switch.
const (
	KindUpdate = "update" // a new version from a kit
	KindBack   = "back"   // the version before the last update

	kindRehearsal = "rehearsal" // the journal of a copy: its core never gets work
)

// Journal is the plan of a switch and the story of the last one.
type Journal struct {
	Kind     string              `json:"kind"`
	From     string              `json:"from"`
	To       string              `json:"to"`
	Phase    Phase               `json:"phase"`
	Reason   string              `json:"reason,omitempty"`
	Program  string              `json:"program,omitempty"` // the folder of the installed program
	Shell    string              `json:"shell,omitempty"`   // the window to start again, "" without one
	Files    []components.Placed `json:"files,omitempty"`   // the new program in updates/next
	Kept     []components.Placed `json:"kept,omitempty"`    // the old program in updates/previous
	Parts    []string            `json:"parts,omitempty"`   // components to install after the switch
	Changes  []string            `json:"changes,omitempty"`
	Backup   string              `json:"backup,omitempty"` // the name of the copy made before the switch
	Started  time.Time           `json:"started_at,omitzero"`
	Finished time.Time           `json:"finished_at,omitzero"`
}

// Folder keeps everything about updates inside of the farm.
const Folder = "updates"

func at(root string, parts ...string) string {
	return filepath.Join(append([]string{root, Folder}, parts...)...)
}

func journalFile(root string) string { return at(root, "journal.json") }

// ReadJournal returns the last switch. A farm that was never updated has an empty one.
func ReadJournal(root string) Journal {
	var j Journal
	_ = readJSON(journalFile(root), &j)
	return j
}

func (j Journal) write(root string) error {
	raw, err := json.MarshalIndent(j, "", " ")
	if err != nil {
		return err
	}
	return components.WriteAtomic(journalFile(root), raw)
}

// Held means a core that starts now must show the farm and do no work: its version may still be taken back.
func Held(root string) bool { return ReadJournal(root).Phase == Verify }

// Adopt accepts a version whose switch has died while it already served the farm. A rehearsal has no switch at all.
func Adopt(root string) {
	free, err := (&Switch{Root: root}).lock()
	if err != nil {
		return
	}
	defer free()
	if j := ReadJournal(root); j.Phase == Verify && j.Kind != kindRehearsal {
		j.Phase, j.Finished = Done, time.Now().UTC()
		_ = j.write(root)
	}
}

// Helper is the copy of the working core that carries out the switch while the program itself is replaced.
func Helper(root string) string { return at(root, "helper", CoreExe) }
