package calls

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pblumer/yapuno/internal/familydashboard"
)

// fakeFamilies: guardian-a may approve contacts for child-a (tenant-a) and
// only manage devices of child-d; guardian-b answers for child-b (tenant-b).
type fakeFamilies struct{}

func (fakeFamilies) Cards(guardianID, tenantID string) []familydashboard.ChildCard {
	switch {
	case guardianID == "guardian-a" && tenantID == "tenant-a":
		return []familydashboard.ChildCard{
			{ID: "child-a", DisplayName: "Alex", Permissions: familydashboard.Permissions{ApproveContacts: true}},
			{ID: "child-d", DisplayName: "Dana"},
		}
	case guardianID == "guardian-b" && tenantID == "tenant-b":
		return []familydashboard.ChildCard{{ID: "child-b", DisplayName: "Bea", Permissions: familydashboard.Permissions{ApproveContacts: true}}}
	}
	return nil
}

func openTest(t *testing.T, path string) *Settings {
	t.Helper()
	s, err := OpenSettings(path, fakeFamilies{}, zurich(t))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSettingsDefaultsAllowCallsWithQuietTime(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "calls.json"))
	got := s.Child("tenant-a", "child-a")
	if !got.Enabled || got.Quiet != DefaultQuiet {
		t.Fatalf("defaults: %+v", got)
	}
	loc := zurich(t)
	if !s.Callable("tenant-a", "child-a", at(loc, 1, 12, 0)) || s.Callable("tenant-a", "child-a", at(loc, 1, 21, 0)) {
		t.Fatal("callable follows the default quiet time")
	}
	if s.Callable("", "child-a", at(loc, 1, 12, 0)) || s.Callable("tenant-a", "", at(loc, 1, 12, 0)) {
		t.Fatal("empty identifiers are callable")
	}
}

func TestSettingsChangedOnlyByAGuardianWithContactAuthority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.json")
	s := openTest(t, path)
	for _, c := range []struct{ guardian, tenant, child string }{
		{"guardian-a", "tenant-a", "child-d"}, // devices only
		{"guardian-b", "tenant-b", "child-a"}, // other family
		{"guardian-a", "tenant-b", "child-b"}, // forged tenant
		{"", "tenant-a", "child-a"},
	} {
		if err := s.SetEnabled(c.guardian, c.tenant, c.child, false); !errors.Is(err, ErrForbidden) {
			t.Errorf("%+v switched calls: %v", c, err)
		}
		if err := s.SetQuiet(c.guardian, c.tenant, c.child, QuietTime{Off: true}); !errors.Is(err, ErrForbidden) {
			t.Errorf("%+v changed quiet time: %v", c, err)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused change wrote the file")
	}
	if err := s.SetEnabled("guardian-a", "tenant-a", "child-a", false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetQuiet("guardian-a", "tenant-a", "child-a", QuietTime{Start: 19 * 60, End: 7*60 + 30}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetQuiet("guardian-a", "tenant-a", "child-a", QuietTime{Start: 19*60 + 5, End: 7 * 60}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid window: %v", err)
	}
	if got := s.Child("tenant-a", "child-a"); got.Enabled || got.Quiet != (QuietTime{Start: 19 * 60, End: 7*60 + 30}) {
		t.Fatalf("after changes: %+v", got)
	}
	if s.Callable("tenant-a", "child-a", at(zurich(t), 1, 12, 0)) {
		t.Fatal("switched-off child callable")
	}
	if got := s.Child("tenant-b", "child-b"); !got.Enabled || got.Quiet != DefaultQuiet {
		t.Fatal("another child changed")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("file: %v %v", info, err)
	}
	// Survives a restart.
	again := openTest(t, path)
	if got := again.Child("tenant-a", "child-a"); got.Enabled || got.Quiet.Start != 19*60 {
		t.Fatalf("reloaded: %+v", got)
	}
	// Back to defaults removes the row.
	if err := again.SetEnabled("guardian-a", "tenant-a", "child-a", true); err != nil {
		t.Fatal(err)
	}
	if err := again.SetQuiet("guardian-a", "tenant-a", "child-a", DefaultQuiet); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "child-a") {
		t.Fatalf("default stored: %s", raw)
	}
}

func TestQuietTimeOffAndOnAgain(t *testing.T) {
	s := openTest(t, filepath.Join(t.TempDir(), "calls.json"))
	if err := s.SetQuiet("guardian-a", "tenant-a", "child-a", QuietTime{Off: true}); err != nil {
		t.Fatal(err)
	}
	if !s.Callable("tenant-a", "child-a", at(zurich(t), 1, 23, 0)) {
		t.Fatal("no quiet time, still quiet")
	}
}

func TestSettingsFileFailsClosed(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		body string
		mode os.FileMode
	}{
		"world readable": {`{"children":[]}`, 0644},
		"unknown field":  {`{"children":[],"x":1}`, 0600},
		"bad window":     {`{"children":[{"tenant_id":"t","child_id":"c","quiet":{"start":10,"end":60}}]}`, 0600},
		"duplicate":      {`{"children":[{"tenant_id":"t","child_id":"c","calls_off":true},{"tenant_id":"t","child_id":"c","calls_off":true}]}`, 0600},
		"empty ids":      {`{"children":[{"tenant_id":"","child_id":"c","calls_off":true}]}`, 0600},
		"empty row":      {`{"children":[{"tenant_id":"t","child_id":"c"}]}`, 0600},
		"not json":       {`{`, 0600},
	} {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".json")
		if err := os.WriteFile(path, []byte(c.body), c.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, c.mode); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenSettings(path, fakeFamilies{}, zurich(t)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(filepath.Join(dir, "not-json.json"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSettings(link, fakeFamilies{}, zurich(t)); err == nil {
		t.Error("symbolic link accepted")
	}
	if _, err := OpenSettings(filepath.Join(dir, "x.json"), nil, zurich(t)); err == nil {
		t.Error("no families accepted")
	}
	if _, err := OpenSettings(filepath.Join(dir, "x.json"), fakeFamilies{}, nil); err == nil {
		t.Error("no time zone accepted")
	}
}

func TestPurgeChildAndTenant(t *testing.T) {
	path := filepath.Join(t.TempDir(), "calls.json")
	s := openTest(t, path)
	_ = s.SetEnabled("guardian-a", "tenant-a", "child-a", false)
	_ = s.SetEnabled("guardian-b", "tenant-b", "child-b", false)
	if err := s.PurgeChild("tenant-a", "child-a"); err != nil || !s.Child("tenant-a", "child-a").Enabled {
		t.Fatalf("purge child: %v", err)
	}
	if s.Child("tenant-b", "child-b").Enabled {
		t.Fatal("other family purged")
	}
	if err := s.PurgeTenant("tenant-b"); err != nil || !s.Child("tenant-b", "child-b").Enabled {
		t.Fatalf("purge tenant: %v", err)
	}
	if s.PurgeChild("", "x") == nil || s.PurgeTenant("") == nil {
		t.Fatal("empty purge accepted")
	}
	_ = time.Now
}
