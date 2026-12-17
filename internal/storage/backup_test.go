package storage_test

import (
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

func TestBackupExportAndRestore(t *testing.T) {
	st, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	liveKey := &storage.DeliveryKey{ID: "k1", Name: "Alice", Token: "secret-alice"}
	if err := st.SaveKey(liveKey); err != nil {
		t.Fatal(err)
	}
	sub := &storage.Subscription{
		ID:              "sub1",
		Name:            "Primary",
		Keys:            []storage.SubKeyRef{{ID: "k1"}},
		Sources:         []string{"https://a.example/sub", "https://b.example/sub"},
		DisabledSources: []string{"https://b.example/sub", "https://gone.example/sub"},
		StrictSources:   true,
		Enabled:         true,
	}
	if err := st.Save(sub); err != nil {
		t.Fatal(err)
	}

	gotSub, err := st.Get("sub1")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotSub.DisabledSources) != 1 || gotSub.DisabledSources[0] != "https://b.example/sub" {
		t.Fatalf("Save did not prune stale DisabledSources: %v", gotSub.DisabledSources)
	}
	if active := storage.ActiveSources(gotSub); len(active) != 1 || active[0] != "https://a.example/sub" {
		t.Fatalf("ActiveSources got %v", active)
	}

	keys, subs := st.ExportSnapshot()
	if len(keys) != 1 || len(subs) != 1 {
		t.Fatalf("export counts: keys=%d subs=%d", len(keys), len(subs))
	}

	// Simulate redacted key token merged back onto existing store: live token is preserved.
	keys[0].Token = ""
	keys[0].Name = "Alice Updated"
	report, err := st.RestoreSnapshot(keys, subs, "merge")
	if err != nil {
		t.Fatalf("merge restore: %v", err)
	}
	if report.PreservedKeys != 1 || report.Keys != 1 || report.Subscriptions != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	kAfter, err := st.GetKey("k1")
	if err != nil || kAfter.Token != "secret-alice" || kAfter.Name != "Alice Updated" {
		t.Fatalf("live token not preserved on merge: %+v err=%v", kAfter, err)
	}

	// Merge rotating a key token without listing untouched subscriptions must
	// still sync the mirrored primary Token on those subscriptions.
	rotatedKey := &storage.DeliveryKey{ID: "k1", Name: "Alice Rotated", Token: "secret-alice-v2"}
	if _, err := st.RestoreSnapshot([]*storage.DeliveryKey{rotatedKey}, nil, "merge"); err != nil {
		t.Fatalf("merge key rotation: %v", err)
	}
	subAfter, err := st.Get("sub1")
	if err != nil {
		t.Fatalf("get sub1 after merge key rotation: %v", err)
	}
	if subAfter.Token != "secret-alice-v2" {
		t.Fatalf("untouched subscription token = %q, want %q", subAfter.Token, "secret-alice-v2")
	}

	// Failed replace must roll back and leave existing data intact.
	badSub := &storage.Subscription{ID: "bad id with spaces", Sources: []string{"ss://a@1.1.1.1:8388"}}
	if _, err := st.RestoreSnapshot(keys, []*storage.Subscription{badSub}, "replace"); err == nil {
		t.Fatal("expected invalid subscription ID error")
	}
	if _, err := st.Get("sub1"); err != nil {
		t.Fatalf("failed restore mutated live store: %v", err)
	}
}
