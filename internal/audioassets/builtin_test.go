package audioassets

import (
	"bytes"
	"testing"
	"time"
)

// The generated sound is a file like any other: nothing plays before the owner confirms it, and the switch
// for transitions still decides.
func TestBuiltinSoundWaitsForTheOwner(t *testing.T) {
	root := t.TempDir()
	name, err := AddBuiltin(root)
	if err != nil || name != BuiltinSound {
		t.Fatal(name, err)
	}
	if !bytes.Equal(whoosh(), whoosh()) || len(whoosh()) != 48044 {
		t.Fatal("the sound must always be the same half a second")
	}
	if uses, _ := Choose(root, "v", []string{"music", "sfx"}); len(uses) != 0 {
		t.Fatal("an unconfirmed sound is used", uses)
	}
	if err := SaveGrant(root, "sfx", name, Grant{License: "own"}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if uses, _ := Choose(root, "v", []string{"sfx"}); len(uses) != 1 || uses[0].Kind != "sfx" {
		t.Fatal(uses)
	}
	if uses, _ := Choose(root, "v", []string{"music"}); len(uses) != 0 {
		t.Fatal("transitions are switched off", uses)
	}
	if again, err := AddBuiltin(root); err != nil || again != name || len(Grants(root, "sfx")) != 1 {
		t.Fatal("adding it twice must keep the confirmation", again, err)
	}
}
