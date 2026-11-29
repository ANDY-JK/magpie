package gui

import (
	"encoding/json"
	"net/http"
	"strconv"

	assetstore "github.com/yetone/magpie/internal/assets"
)

// assetsRoutes serves the Assets page: the user's ledger of the servers,
// keys and credits they own (internal/assets). It is a ledger only, and
// this file keeps it that way: no route reaches a vendor, probes an
// address, wakes a machine or schedules a check, and nothing here calls
// the library, whose change rewrites the agents' files.
func assetsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/assets", func(rw http.ResponseWriter, r *http.Request) {
		// a file that doesn't parse is still an answer: the page says the
		// ledger is unknown, rather than showing none
		v, err := assetstore.Read()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/assets/save", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Old   string           `json:"old"`
			Asset assetstore.Asset `json:"asset"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(rw, "bad body", http.StatusBadRequest)
			return
		}
		v, err := assetstore.Save(in.Old, in.Asset)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/assets/archive", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID      string `json:"id"`
			Restore bool   `json:"restore"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(rw, "bad body", http.StatusBadRequest)
			return
		}
		v, err := assetstore.Archive(in.ID, in.Restore)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, v)
	})
	mux.HandleFunc("POST /api/assets/delete", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID      string `json:"id"`
			Confirm bool   `json:"confirm"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(rw, "bad body", http.StatusBadRequest)
			return
		}
		// without confirm this only says what still names the asset; the
		// vendor's account and the snapshot file are never touched
		res, err := assetstore.Delete(in.ID, in.Confirm)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, res)
	})
	mux.HandleFunc("POST /api/assets/snapshot", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID        string `json:"id"`
			All       bool   `json:"all"`
			Day       string `json:"day"`
			Balance   string `json:"balance"`
			ExpiresAt string `json:"expiresAt"`
			Health    string `json:"health"`
			Note      string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(rw, "bad body", http.StatusBadRequest)
			return
		}
		n, err := assetstore.RecordSnapshot(in.ID, in.All, assetstore.SnapshotInput{
			Day:       in.Day,
			Balance:   in.Balance,
			ExpiresAt: in.ExpiresAt,
			Health:    in.Health,
			Note:      in.Note,
		})
		if err != nil {
			fail(rw, err)
			return
		}
		// each asset's health is the latest snapshot's: the page takes it
		// with the ledger it already shows
		v, err := assetstore.Read()
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			assetstore.View
			Recorded int `json:"recorded"`
		}{v, n})
	})
	mux.HandleFunc("GET /api/assets/snapshots", func(rw http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if id == "" {
			http.Error(rw, "no id", http.StatusBadRequest)
			return
		}
		days, _ := strconv.Atoi(r.URL.Query().Get("days"))
		list, err := assetstore.Snapshots(id, days)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, struct {
			Snapshots []assetstore.Snapshot `json:"snapshots"`
		}{list})
	})
}
