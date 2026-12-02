package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A pick that existed when saved may disappear later. All three Codex
// side turns must explain which setting to change, without contacting a
// vendor or silently spending another model's allowance.
func TestCodexSidePickNoLongerServed(t *testing.T) {
	for _, kind := range []string{"thread_title", "thread_description", "composer_predictions"} {
		for _, path := range []string{"/v1/responses", CodexPath + "/responses"} {
			t.Run(kind+path, func(t *testing.T) {
				f := &fake{t: t, reply: predictionReply("Local test completed")}
				setup(t, provider.Chat, f)
				st := settings.Load()
				st.CodexTitles, st.CodexDescriptions, st.CodexPredictions = "fake/m1", "fake/m1", "fake/m1"
				if err := settings.Save(st); err != nil {
					t.Fatal(err)
				}
				p, err := provider.Find("fake")
				if err != nil {
					t.Fatal(err)
				}
				p.Models = []string{"m2"}
				p.Delisted = []string{"m1"}
				if err := provider.Save(*p); err != nil {
					t.Fatal(err)
				}
				s := New()
				call := func() *httptest.ResponseRecorder {
					rec := httptest.NewRecorder()
					req := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"fake/m2","stream":true,"input":"Give a short response"}`))
					req.Header.Set("x-codex-turn-metadata", `{"thread_source":"`+kind+`"}`)
					req.Header.Set("Authorization", "Bearer magpie")
					s.Handler().ServeHTTP(rec, req)
					return rec
				}
				for attempt := 0; attempt < 2; attempt++ {
					rec := call()
					if rec.Code != 400 || !strings.Contains(rec.Body.String(), "fake/m1") || !strings.Contains(rec.Body.String(), "Choose another model") || !strings.Contains(rec.Body.String(), "Agents page") || f.calls != 0 {
						t.Fatalf("stale %s: status %d, vendor calls %d, body %s", kind, rec.Code, f.calls, rec.Body.String())
					}
				}
				records := usage.Load(time.Time{})
				if len(records) != 2 {
					t.Fatalf("usage records: %d", len(records))
				}
				for _, r := range records {
					if r.Status != 400 || !r.IsRejected() || r.Kind != kind || !strings.Contains(r.Error, "fake/m1") {
						t.Errorf("missing-pick usage: %+v", r)
					}
				}
				for _, r := range s.trace.routes {
					if r.Status != 400 || !strings.Contains(r.Error, "fake/m1") {
						t.Errorf("missing-pick route: %+v", r)
					}
				}
				saved := settings.Load()
				if saved.CodexTitles != "fake/m1" || saved.CodexDescriptions != "fake/m1" || saved.CodexPredictions != "fake/m1" {
					t.Fatal("missing pick changed saved settings")
				}
				saved.CodexTitles, saved.CodexDescriptions, saved.CodexPredictions = "fake/m2", "fake/m2", "fake/m2"
				if err := settings.Save(saved); err != nil {
					t.Fatal(err)
				}
				rec := call()
				if rec.Code != 200 || f.calls != 1 {
					t.Fatalf("replacement: %d, calls %d: %s", rec.Code, f.calls, rec.Body.String())
				}
			})
		}
	}
}

// A served routing group is a valid saved pick; an explicitly disabled
// model keeps the gateway's existing 403 rather than the missing-pick 400.
func TestCodexSidePickGroupAndDisabled(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "group", true: "disabled"}[disabled], func(t *testing.T) {
			f := &fake{t: t, reply: predictionReply("Local test completed")}
			setup(t, provider.Chat, f)
			pick := "group/side"
			if disabled {
				pick = "fake/m1"
				if err := provider.SetDisabledModels([]string{pick}); err != nil {
					t.Fatal(err)
				}
			} else if err := provider.SaveGroup(provider.Group{ID: "side", Name: "Side", Members: []string{"fake/m1"}}); err != nil {
				t.Fatal(err)
			}
			st := settings.Load()
			st.CodexTitles = pick
			if err := settings.Save(st); err != nil {
				t.Fatal(err)
			}
			rec := codexTitleRequest(t, New(), "thread_title")
			if disabled {
				if rec.Code != 403 || f.calls != 0 || !strings.Contains(rec.Body.String(), "disabled") {
					t.Fatalf("disabled: %d calls %d: %s", rec.Code, f.calls, rec.Body.String())
				}
			} else if rec.Code != 200 || f.calls != 1 {
				t.Fatalf("group: %d calls %d: %s", rec.Code, f.calls, rec.Body.String())
			}
		})
	}
}
