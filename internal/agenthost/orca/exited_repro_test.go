package orca_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/iantanwx/loop/internal/agenthost"
	"github.com/iantanwx/loop/internal/agenthost/orca"
)

// orca 1.4.310 lists a terminal that has exited, with no incarnation and no
// PTY. An exited row holds no session, so the list stays complete.
func TestInventorySkipsAnExitedRowWithNoIncarnation(t *testing.T) {
	var env map[string]any
	b, _ := os.ReadFile(filepath.Join("testdata", "terminal_list.json"))
	_ = json.Unmarshal(b, &env)
	res := env["result"].(map[string]any)
	res["terminals"] = append(res["terminals"].([]any), map[string]any{
		"handle": "term_00000020-0000-4000-8000-000000000020", "ptyId": nil, "incarnationId": nil,
		"verdict": "exited", "connected": false, "orphaned": false,
		"worktreePath": "/home/operator/orca/workspaces/example/old-run", "executionHostId": "local",
	})
	res["totalCount"] = 3
	out, _ := json.Marshal(env)

	w := newWorld(t)
	w.sim.override["terminal list"] = func([]string) (orca.Output, error) { return orca.Output{Stdout: out}, nil }
	inv, err := w.host.Inventory(context.Background())
	if err != nil || !inv.Complete || inv.Why != "" || len(inv.Rows) != 2 {
		t.Fatalf("Inventory = complete %v, why %q, %d rows, err %v; want complete, 2 rows", inv.Complete, inv.Why, len(inv.Rows), err)
	}
	gone := agenthost.Session{ID: agenthost.RunID{Host: "orca:local", Terminal: "term_gone", Incarnation: "inc_gone"}, Epoch: inv.Epoch}
	if got := inv.Lookup(gone); got != agenthost.Absent {
		t.Fatalf("Lookup of an unlisted session = %s, want %s", got, agenthost.Absent)
	}
}
