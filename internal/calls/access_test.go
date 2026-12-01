package calls

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/authz"
	"github.com/pblumer/yapuno/internal/contacts"
	"github.com/pblumer/yapuno/internal/devicepairing"
)

type fakeContacts struct {
	grant authz.ContactGrant
}

func (f *fakeContacts) Grant(id string, self contacts.Party) (contacts.Party, authz.ContactGrant, bool) {
	if id != ab {
		return contacts.Party{}, authz.ContactGrant{}, false
	}
	switch self {
	case alex:
		return bea, f.grant, true
	case bea:
		return alex, f.grant, true
	}
	return contacts.Party{}, authz.ContactGrant{}, false
}

type fakeDevices map[string]bool

func (f fakeDevices) ActiveDevice(tenantID, childID, deviceID string) (devicepairing.Device, bool) {
	return devicepairing.Device{}, f[tenantID+"/"+childID+"/"+deviceID]
}

type fakeChildren map[string]bool

func (f fakeChildren) ChildName(tenantID, childID string) (string, bool) {
	return "x", f[tenantID+"/"+childID]
}

func TestAccessChecksContactDeviceProfileAndSettings(t *testing.T) {
	loc := zurich(t)
	settings, err := OpenSettings(filepath.Join(t.TempDir(), "calls.json"), fakeFamilies{}, loc)
	if err != nil {
		t.Fatal(err)
	}
	grant := authz.ContactGrant{First: alex.Participant(), Second: bea.Participant(), FirstApproved: true, SecondApproved: true, Active: true}
	c := &fakeContacts{grant: grant}
	devices := fakeDevices{"tenant-a/child-a/dev-a": true, "tenant-b/child-b/dev-b": true}
	children := fakeChildren{"tenant-a/child-a": true, "tenant-b/child-b": true}
	access, err := NewAccess(c, devices, children, settings)
	if err != nil {
		t.Fatal(err)
	}
	noon := time.Date(2026, 12, 1, 12, 0, 0, 0, loc)
	if d := access.Check(alexP, ab, noon); !d.OK || d.Peer != bea.Participant() || d.QuietIn != 8*time.Hour {
		t.Fatalf("allowed call: %+v", d)
	}
	checks := map[string]func() (undo func()){
		"night":         func() func() { return func() {} },
		"blocked":       func() func() { c.grant.Blocked = true; return func() { c.grant.Blocked = false } },
		"contact ended": func() func() { c.grant.Active = false; return func() { c.grant.Active = true } },
		"device revoked": func() func() {
			devices["tenant-a/child-a/dev-a"] = false
			return func() { devices["tenant-a/child-a/dev-a"] = true }
		},
		"peer removed": func() func() {
			children["tenant-b/child-b"] = false
			return func() { children["tenant-b/child-b"] = true }
		},
		"peer switched off": func() func() {
			_ = settings.SetEnabled("guardian-b", "tenant-b", "child-b", false)
			return func() { _ = settings.SetEnabled("guardian-b", "tenant-b", "child-b", true) }
		},
		"peer quiet earlier": func() func() {
			_ = settings.SetQuiet("guardian-b", "tenant-b", "child-b", QuietTime{Start: 11 * 60, End: 13 * 60})
			return func() { _ = settings.SetQuiet("guardian-b", "tenant-b", "child-b", DefaultQuiet) }
		},
	}
	for name, change := range checks {
		undo := change()
		at := noon
		if name == "night" {
			at = time.Date(2026, 12, 1, 21, 0, 0, 0, loc)
		}
		if d := access.Check(alexP, ab, at); d.OK {
			t.Errorf("%s: allowed", name)
		}
		undo()
	}
	if d := access.Check(cleoP, ab, noon); d.OK {
		t.Fatal("outsider allowed")
	}
	if d := access.Check(Principal{Who: alex.Participant()}, ab, noon); d.OK {
		t.Fatal("no device allowed")
	}
	// A guardian is never a party of a contact between children.
	guardian := authz.Participant{TenantID: "tenant-a", ID: "guardian-a", Kind: authz.ParticipantAdult}
	if d := access.Check(Principal{Who: guardian, DeviceID: "s"}, ab, noon); d.OK {
		t.Fatal("guardian allowed into the children's contact")
	}
	if d := access.Check(alexP, "unknown", noon); d.OK {
		t.Fatal("unknown scope allowed")
	}
	// The nearer quiet time of the two counts for the warning.
	_ = settings.SetQuiet("guardian-b", "tenant-b", "child-b", QuietTime{Start: 12*60 + 15, End: 13 * 60})
	if d := access.Check(alexP, ab, noon); !d.OK || d.QuietIn != 15*time.Minute {
		t.Fatalf("nearer quiet time: %+v", d)
	}
	if _, err := NewAccess(nil, devices, children, settings); err == nil {
		t.Fatal("missing store accepted")
	}
}
