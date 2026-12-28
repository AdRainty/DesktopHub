package app

import (
	"desktophub/internal/config"
	"desktophub/internal/keepalive"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/storage"
	"encoding/json"
	"time"
)

func (a *API) ShutdownHistory() ([]platform.ShutdownEntry, error) {
	return platform.RecentShutdownRequests()
}

// This is deliberately narrower than a settings export or a raw hub.log.
func (h *Hub) exportPower() ([]byte, error) {
	h.mu.Lock()
	h.powerMu.Lock()
	report := struct {
		Generated string
		DryRun    bool
		Power     config.Power
		Status    string
		Stats     keepalive.Stats
		Events    []storage.Entry
	}{Generated: time.Now().Format(time.RFC3339), DryRun: h.dry, Power: h.cfg.Power, Status: h.power.Status, Stats: h.power.Stats}
	h.powerMu.Unlock()
	h.mu.Unlock()
	rows, err := h.db.PowerHistory()
	if err != nil {
		return nil, err
	}
	report.Events = rows
	return json.MarshalIndent(report, "", "  ")
}
