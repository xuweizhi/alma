package herdr

import "testing"

// A terminal is the same one wherever it is listed: its core and its address
// there. The cases are the phones' (AgentModels.swift, AgentModels.kt).
func TestPaneMeshKey(t *testing.T) {
	s := ParseSnapshot(map[string]any{"panes": []any{
		map[string]any{"workspace_id": "w1", "tab_id": "b1", "pane_id": "hc:t4", "terminal_id": "t4", "machine_id": "M1"},
		map[string]any{"workspace_id": "w1", "tab_id": "b1", "pane_id": "hc:studio/t4", "terminal_id": "studio/t4", "machine_id": "M1"},
		map[string]any{"workspace_id": "w1", "tab_id": "b1", "pane_id": "hc:box/t4", "terminal_id": "box/t4", "machine_id": "M2"},
		map[string]any{"workspace_id": "w1", "tab_id": "b1", "pane_id": "hc:studio/den/t4", "terminal_id": "studio/den/t4", "machine_id": "M3"},
		map[string]any{"workspace_id": "w1", "tab_id": "b1", "pane_id": "hc:t9", "terminal_id": "t9"},
		map[string]any{"workspace_id": "w1", "tab_id": "b1", "pane_id": "w1:p2", "machine_id": "M1"},
	}})
	for i, want := range []struct {
		k       MeshKey
		own, ok bool
	}{
		{MeshKey{"M1", "t4"}, true, true},
		{MeshKey{"M1", "t4"}, false, true},
		{MeshKey{"M2", "t4"}, false, true},
		{MeshKey{"M3", "den/t4"}, false, true},
		{},
		{},
	} {
		if k, own, ok := s.Panes[i].MeshKey(); k != want.k || own != want.own || ok != want.ok {
			t.Errorf("%s: %v own %v ok %v, want %+v", s.Panes[i].ID, k, own, ok, want)
		}
	}
}
