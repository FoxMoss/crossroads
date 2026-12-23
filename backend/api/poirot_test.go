package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/devlapse"
	"github.com/scherepi/crossroads-backend/lapse"
)

func TestAdminSendsAllLapsesToPoirot(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	lapseServer := httptest.NewServer(devlapse.New().Routes())
	t.Cleanup(lapseServer.Close)

	type payload struct {
		Timelapses []string `json:"timelapses"`
	}
	got := make(chan payload, 1)
	poirot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/processLapses" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("poirot got %s %s with Content-Type %q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		var p payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Errorf("poirot body: %v", err)
		}
		got <- p
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(poirot.Close)
	e.api.Lapse = lapse.New(lapse.Config{BaseURL: lapseServer.URL, PoirotURL: poirot.URL, PoirotSecret: ""})

	admin := e.newAdmin(t)
	user := e.newUser(t, "UALL")
	e.hackatime.set("UALL", "ht-one", 3600)
	// Two public timelapses per Hackatime project, plus linked ones: one on a
	// project with Hackatime links and one on a project without any.
	p := e.createProject(t, user, projectNamed("everything", "ht-one", "ht-two"))
	e.mustCall(t, user, http.StatusOK, "POST", "/api/projects/"+itoa(p.ID)+"/timelapses",
		map[string]any{"link": "UALL_desk1"}, nil)
	onlyLinked := e.createProject(t, user, projectNamed("only-linked"))
	e.mustCall(t, user, http.StatusOK, "POST", "/api/projects/"+itoa(onlyLinked.ID)+"/timelapses",
		map[string]any{"link": "UALL_desk2"}, nil)

	e.mustCall(t, user, http.StatusForbidden, "POST", "/api/admin/poirot/lapses", nil, nil)

	var res struct {
		Lapses int `json:"lapses"`
		Failed int `json:"failed"`
	}
	e.mustCall(t, admin, http.StatusOK, "POST", "/api/admin/poirot/lapses", nil, &res)
	if res.Lapses != 6 || res.Failed != 0 {
		t.Errorf("sent %d lapses with %d failures, want 6 and 0", res.Lapses, res.Failed)
	}
	select {
	case p := <-got:
		if len(p.Timelapses) != 6 {
			t.Errorf("poirot got %d timelapses, want 6: %v", len(p.Timelapses), p.Timelapses)
		}
		for _, u := range p.Timelapses {
			if u == "" {
				t.Error("poirot got an empty playback URL")
			}
		}
	case <-time.After(3 * time.Second):
		t.Fatal("poirot wasn't sent the lapses")
	}

	e.api.Lapse = nil
	e.mustCall(t, admin, http.StatusServiceUnavailable, "POST", "/api/admin/poirot/lapses", nil, nil)
}
