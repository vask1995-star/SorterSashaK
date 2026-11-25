package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

const obsoleteAct = "Русское_КП-34_скв.34-02_Секция 155.6мм АКТ о наличии оборудования.pdf"

func TestDeleteRuleDryRunKeepsFile(t *testing.T) {
	d := NewDispatcher(loadRulesForTest(t))
	incoming := t.TempDir()
	src := writeFileForTest(t, incoming, obsoleteAct, "obsolete act")

	res := d.ProcessFile(src, incoming, true)
	if res.Status != statusDryRun {
		t.Fatalf("status = %q, want %q", res.Status, statusDryRun)
	}
	if !strings.Contains(res.Message, "[УДАЛЕНИЕ ПО ПРАВИЛУ] "+obsoleteAct) {
		t.Errorf("message = %q, want delete notice", res.Message)
	}
	if res.TargetPath != "" {
		t.Errorf("target = %q, want empty", res.TargetPath)
	}
	if !pathExists(src) {
		t.Errorf("dry run must keep %q", src)
	}
}

func TestDeleteRuleLiveRemovesFile(t *testing.T) {
	d := NewDispatcher(loadRulesForTest(t))
	incoming := t.TempDir()
	src := writeFileForTest(t, incoming, obsoleteAct, "obsolete act")

	res := d.ProcessFile(src, incoming, false)
	if res.Status != statusDeleted {
		t.Fatalf("status = %q, want %q (%s)", res.Status, statusDeleted, res.Message)
	}
	if !strings.Contains(res.Message, "[УДАЛЁН ПО ПРАВИЛУ] "+obsoleteAct) {
		t.Errorf("message = %q, want deletion notice", res.Message)
	}
	if pathExists(src) {
		t.Errorf("%q must be removed", src)
	}
	if pathExists(filepath.Join(incoming, "_UNRESOLVED")) {
		t.Errorf("deleted file must not create an unresolved tree")
	}
}
