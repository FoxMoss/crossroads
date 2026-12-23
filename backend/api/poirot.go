package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"

	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/lapse"
	"github.com/scherepi/crossroads-backend/respond"
)

// adminSendAllLapsesToPoirot is POST /admin/poirot/lapses: asks Lapse for
// every project's timelapses (the public ones on its Hackatime projects and
// every linked one) and sends their playback URLs to Poirot for processing.
func (a *API) adminSendAllLapsesToPoirot(w http.ResponseWriter, r *http.Request) {
	if a.Lapse == nil {
		respond.Error(w, http.StatusServiceUnavailable, "Lapse isn't set up on this server.")
		return
	}
	ctx := r.Context()

	tracked, err := a.Queries.ListTrackedProjects(ctx)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	linked, err := a.Queries.ListAllProjectTimelapses(ctx)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}

	var (
		mu       sync.Mutex
		byID     = map[string]string{} // timelapse ID -> playback URL
		failures int
		firstErr error
	)
	collect := func(t lapse.Timelapse) {
		if t.PlaybackURL == "" {
			return
		}
		mu.Lock()
		byID[t.ID] = t.PlaybackURL
		mu.Unlock()
	}
	fail := func(err error) {
		if errors.Is(err, context.Canceled) {
			return
		}
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		failures++
		mu.Unlock()
	}

	// Ask Lapse for each timelapse a few at a time, so one admin click doesn't
	// open hundreds of connections at once.
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	ask := func(fn func()) {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			fn()
		})
	}

	// Linked timelapses include unlisted ones Lapse won't list by project.
	for _, l := range linked {
		ask(func() {
			t, err := a.Lapse.Get(ctx, l.LapseID)
			if errors.Is(err, lapse.ErrNotFound) {
				return
			}
			if err != nil {
				fail(err)
				return
			}
			collect(t)
		})
	}

	// Public timelapses on every project's linked Hackatime projects. Look
	// each person's Hackatime account number up once, however many projects
	// they have.
	type userIDCache struct {
		once sync.Once
		id   string
	}
	var (
		idsMu sync.Mutex
		ids   = map[string]*userIDCache{}
	)
	hackatimeUserID := func(slackID string) string {
		idsMu.Lock()
		c := ids[slackID]
		if c == nil {
			c = &userIDCache{}
			ids[slackID] = c
		}
		idsMu.Unlock()
		c.once.Do(func() {
			slack := slackID
			c.id = a.hackatimeUserID(ctx, db.User{SlackID: &slack})
		})
		return c.id
	}
	type projectKey struct{ slackID, hackatimeProject string }
	seen := map[projectKey]bool{}
	for _, project := range tracked {
		for _, hackatimeProject := range project.HackatimeProjects {
			key := projectKey{project.SlackID, hackatimeProject}
			if seen[key] {
				continue
			}
			seen[key] = true
			ask(func() {
				id := hackatimeUserID(project.SlackID)
				if id == "" {
					return
				}
				found, err := a.Lapse.ForProject(ctx, id, hackatimeProject)
				if err != nil {
					fail(err)
					return
				}
				for _, t := range found {
					collect(t)
				}
			})
		}
	}
	wg.Wait()

	if firstErr != nil {
		log.Printf("asking Lapse for all lapses: %d failed: %v", failures, firstErr)
	}
	idsList := make([]string, 0, len(byID))
	for id := range byID {
		idsList = append(idsList, id)
	}
	slices.Sort(idsList)
	urls := make([]string, 0, len(idsList))
	for _, id := range idsList {
		urls = append(urls, byID[id])
	}
	if len(urls) == 0 {
		if failures > 0 {
			respond.Error(w, http.StatusBadGateway, "Couldn't ask Lapse about the timelapses. Try again in a minute.")
			return
		}
		respond.JSON(w, http.StatusOK, struct {
			Lapses int `json:"lapses"`
			Failed int `json:"failed"`
		}{0, 0})
		return
	}
	if err := a.Lapse.SendLapsesForProcessing(ctx, lapse.LapseList{TimelapsesPlaybackURL: urls}); err != nil {
		log.Printf("sending all lapses to poirot: %v", err)
		respond.Error(w, http.StatusBadGateway, "Couldn't send the lapses to Poirot. Try again in a minute.")
		return
	}
	respond.JSON(w, http.StatusOK, struct {
		Lapses int `json:"lapses"`
		Failed int `json:"failed"`
	}{len(urls), failures})
}
