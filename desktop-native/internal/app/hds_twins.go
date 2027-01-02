package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// hdsTwins is where else the computers followed list the chat of pane on
// host: the same terminal, reached through a computer connected to its own
// (herdr/mesh.go).
func (a *App) hdsTwins(host, pane string) []herdr.MeshPane {
	hss := a.palAgentHosts()
	if len(hss) < 2 || pane == "" {
		return nil
	}
	hosts := make([]herdr.MeshHost, len(hss))
	for i := range hss {
		hosts[i] = herdr.MeshHost{ID: hss[i].Host.ID, State: &hss[i].State}
	}
	return herdr.MeshTwins(hosts, host, pane)
}
